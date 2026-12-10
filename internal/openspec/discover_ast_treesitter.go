package openspec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/odvcencio/gotreesitter"
	tsjava "github.com/odvcencio/gotreesitter/grammars/java"
	tsjavascript "github.com/odvcencio/gotreesitter/grammars/javascript"
	tskotlin "github.com/odvcencio/gotreesitter/grammars/kotlin"
	tspython "github.com/odvcencio/gotreesitter/grammars/python"
	tsrust "github.com/odvcencio/gotreesitter/grammars/rust"
	tstsx "github.com/odvcencio/gotreesitter/grammars/tsx"
	tstypescript "github.com/odvcencio/gotreesitter/grammars/typescript"
)

// GrammarLicenseInfo describes a registered pure-Go Tree-sitter grammar and its license.
type GrammarLicenseInfo struct {
	Grammar    string
	Language   string
	License    string
	Extensions []string
}

type tsExtractorFunc func(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (pkgName string, syms []SymbolEntry, imports []string)

type tsGrammarEntry struct {
	info    GrammarLicenseInfo
	once    sync.Once
	lang    *gotreesitter.Language
	loadFn  func() *gotreesitter.Language
	extract tsExtractorFunc
}

func (e *tsGrammarEntry) language() *gotreesitter.Language {
	e.once.Do(func() {
		e.lang = e.loadFn()
	})
	return e.lang
}

// Strict MIT-only grammar registry (no copyleft GPL/LGPL/AGPL grammars).
var tsGrammarRegistry = []*tsGrammarEntry{
	{
		info: GrammarLicenseInfo{
			Grammar:    "java",
			Language:   "java",
			License:    "MIT",
			Extensions: []string{".java"},
		},
		loadFn:  tsjava.Language,
		extract: extractJavaAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "typescript",
			Language:   "typescript",
			License:    "MIT",
			Extensions: []string{".ts"},
		},
		loadFn:  tstypescript.Language,
		extract: extractTSJSAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "tsx",
			Language:   "typescript",
			License:    "MIT",
			Extensions: []string{".tsx"},
		},
		loadFn:  tstsx.Language,
		extract: extractTSJSAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "javascript",
			Language:   "javascript",
			License:    "MIT",
			Extensions: []string{".js", ".jsx", ".mjs", ".cjs"},
		},
		loadFn:  tsjavascript.Language,
		extract: extractTSJSAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "python",
			Language:   "python",
			License:    "MIT",
			Extensions: []string{".py"},
		},
		loadFn:  tspython.Language,
		extract: extractPythonAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "kotlin",
			Language:   "kotlin",
			License:    "MIT",
			Extensions: []string{".kt", ".kts"},
		},
		loadFn:  tskotlin.Language,
		extract: extractKotlinAST,
	},
	{
		info: GrammarLicenseInfo{
			Grammar:    "rust",
			Language:   "rust",
			License:    "MIT",
			Extensions: []string{".rs"},
		},
		loadFn:  tsrust.Language,
		extract: extractRustAST,
	},
}

var tsGrammarByExt = func() map[string]*tsGrammarEntry {
	m := make(map[string]*tsGrammarEntry, 12)
	for _, entry := range tsGrammarRegistry {
		for _, ext := range entry.info.Extensions {
			m[ext] = entry
		}
	}
	return m
}()

// SupportedTreeSitterGrammars returns the registered pure-Go Tree-sitter grammars and their licenses.
func SupportedTreeSitterGrammars() []GrammarLicenseInfo {
	out := make([]GrammarLicenseInfo, 0, len(tsGrammarRegistry))
	for _, e := range tsGrammarRegistry {
		cp := e.info
		cp.Extensions = append([]string(nil), e.info.Extensions...)
		out = append(out, cp)
	}
	return out
}

type treeSitterCollector struct {
	parsers map[string]*gotreesitter.Parser
	pkgs    map[string]*pkgSymbolAccumulator
}

func newTreeSitterCollector() *treeSitterCollector {
	return &treeSitterCollector{
		parsers: make(map[string]*gotreesitter.Parser),
		pkgs:    make(map[string]*pkgSymbolAccumulator),
	}
}

func (c *treeSitterCollector) collectFile(absPath, relPath, _ string) {
	ext := strings.ToLower(filepath.Ext(relPath))
	entry, ok := tsGrammarByExt[ext]
	if !ok {
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxASTFileBytes {
		return
	}
	src, err := os.ReadFile(absPath)
	if err != nil || len(src) == 0 || len(src) > maxASTFileBytes {
		return
	}

	pkgName, syms, imports := c.parseAndExtract(entry, src)
	if len(syms) == 0 && len(imports) == 0 {
		return
	}

	dir := filepath.ToSlash(filepath.Dir(relPath))
	if pkgName == "" {
		pkgName = filepath.Base(dir)
		if pkgName == "." || pkgName == "/" {
			pkgName = entry.info.Language
		}
	}
	key := dir + "\x00" + entry.info.Language
	acc, exists := c.pkgs[key]
	if !exists {
		acc = &pkgSymbolAccumulator{
			pkgName:  pkgName,
			dir:      dir,
			language: entry.info.Language,
			seen:     make(map[string]SymbolEntry),
			imports:  make(map[string]bool),
		}
		c.pkgs[key] = acc
	}
	for _, s := range syms {
		if s.Name != "" {
			acc.seen[s.Name] = s
		}
	}
	for _, imp := range imports {
		if imp != "" {
			acc.imports[imp] = true
		}
	}
}

func (c *treeSitterCollector) parseAndExtract(entry *tsGrammarEntry, src []byte) (pkgName string, syms []SymbolEntry, imports []string) {
	defer func() {
		if r := recover(); r != nil {
			pkgName, syms, imports = "", nil, nil
		}
	}()
	lang := entry.language()
	if lang == nil {
		return "", nil, nil
	}
	p, ok := c.parsers[entry.info.Grammar]
	if !ok {
		p = gotreesitter.NewParser(lang)
		c.parsers[entry.info.Grammar] = p
	}
	tree, err := p.Parse(src)
	if err != nil || tree == nil {
		return "", nil, nil
	}
	root := tree.RootNode()
	if root == nil || root.HasError() {
		// Still skip completely broken roots; if root has no valid declarations, nothing is extracted.
		if root == nil || root.IsError() {
			return "", nil, nil
		}
	}
	return entry.extract(root, lang, src)
}

func nodeTextTrimmed(n *gotreesitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return strings.TrimSpace(n.Text(src))
}

func unquoteStringLiteral(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') ||
			(s[0] == '\'' && s[len(s)-1] == '\'') ||
			(s[0] == '`' && s[len(s)-1] == '`') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func extractJavaAST(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (string, []SymbolEntry, []string) {
	var pkgName string
	var syms []SymbolEntry
	var imports []string

	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		if ch == nil || ch.IsError() {
			continue
		}
		switch ch.Type(lang) {
		case "package_declaration":
			for j := 0; j < ch.NamedChildCount(); j++ {
				sub := ch.NamedChild(j)
				if sub != nil && (sub.Type(lang) == "scoped_identifier" || sub.Type(lang) == "identifier") {
					pkgName = nodeTextTrimmed(sub, src)
				}
			}
		case "import_declaration":
			txt := nodeTextTrimmed(ch, src)
			txt = strings.TrimPrefix(txt, "import ")
			txt = strings.TrimPrefix(strings.TrimSpace(txt), "static ")
			txt = strings.TrimSuffix(strings.TrimSpace(txt), ";")
			if txt != "" {
				imports = append(imports, strings.TrimSpace(txt))
			}
		case "class_declaration", "interface_declaration", "record_declaration", "enum_declaration":
			if !javaHasPublicModifier(ch, lang, src) {
				continue
			}
			nameNode := ch.ChildByFieldName("name", lang)
			name := nodeTextTrimmed(nameNode, src)
			if name == "" {
				continue
			}
			kind := "class"
			switch ch.Type(lang) {
			case "interface_declaration":
				kind = "interface"
			case "enum_declaration":
				kind = "enum"
			}
			syms = append(syms, SymbolEntry{Name: name, Kind: kind})
		}
	}
	return pkgName, syms, imports
}

func javaHasPublicModifier(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	for i := 0; i < n.NamedChildCount(); i++ {
		ch := n.NamedChild(i)
		if ch != nil && ch.Type(lang) == "modifiers" {
			return strings.Contains(" "+nodeTextTrimmed(ch, src)+" ", " public ") ||
				strings.HasPrefix(nodeTextTrimmed(ch, src), "public ") ||
				nodeTextTrimmed(ch, src) == "public"
		}
	}
	return false
}

func extractTSJSAST(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (string, []SymbolEntry, []string) {
	var syms []SymbolEntry
	var imports []string

	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		if ch == nil || ch.IsError() {
			continue
		}
		switch ch.Type(lang) {
		case "import_statement":
			srcNode := ch.ChildByFieldName("source", lang)
			if imp := unquoteStringLiteral(nodeTextTrimmed(srcNode, src)); imp != "" {
				imports = append(imports, imp)
			}
		case "export_statement":
			decl := ch.ChildByFieldName("declaration", lang)
			if decl == nil {
				for j := 0; j < ch.NamedChildCount(); j++ {
					sub := ch.NamedChild(j)
					if sub != nil && sub.Type(lang) != "decorator" {
						decl = sub
						break
					}
				}
			}
			if decl != nil {
				syms = append(syms, extractTSJSDecl(decl, lang, src)...)
			}
		}
	}
	return "", syms, imports
}

func extractTSJSDecl(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []SymbolEntry {
	switch decl.Type(lang) {
	case "interface_declaration":
		if name := nodeTextTrimmed(decl.ChildByFieldName("name", lang), src); name != "" {
			return []SymbolEntry{{Name: name, Kind: "interface"}}
		}
	case "type_alias_declaration":
		if name := nodeTextTrimmed(decl.ChildByFieldName("name", lang), src); name != "" {
			return []SymbolEntry{{Name: name, Kind: "type"}}
		}
	case "class_declaration", "abstract_class_declaration":
		if name := nodeTextTrimmed(decl.ChildByFieldName("name", lang), src); name != "" {
			return []SymbolEntry{{Name: name, Kind: "class"}}
		}
	case "enum_declaration":
		if name := nodeTextTrimmed(decl.ChildByFieldName("name", lang), src); name != "" {
			return []SymbolEntry{{Name: name, Kind: "enum"}}
		}
	case "function_declaration", "generator_function_declaration":
		if name := nodeTextTrimmed(decl.ChildByFieldName("name", lang), src); name != "" {
			return []SymbolEntry{{Name: name, Kind: "func"}}
		}
	case "lexical_declaration", "variable_declaration":
		var out []SymbolEntry
		for i := 0; i < decl.NamedChildCount(); i++ {
			vd := decl.NamedChild(i)
			if vd == nil || vd.Type(lang) != "variable_declarator" {
				continue
			}
			name := nodeTextTrimmed(vd.ChildByFieldName("name", lang), src)
			val := vd.ChildByFieldName("value", lang)
			if name == "" || val == nil {
				continue
			}
			vt := val.Type(lang)
			if vt == "arrow_function" || vt == "function_expression" || vt == "function" {
				out = append(out, SymbolEntry{Name: name, Kind: "func"})
			}
		}
		return out
	}
	return nil
}

func extractPythonAST(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (string, []SymbolEntry, []string) {
	var syms []SymbolEntry
	var imports []string

	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		if ch == nil || ch.IsError() {
			continue
		}
		if ch.Type(lang) == "decorated_definition" {
			if def := ch.ChildByFieldName("definition", lang); def != nil {
				ch = def
			}
		}
		switch ch.Type(lang) {
		case "class_definition":
			name := nodeTextTrimmed(ch.ChildByFieldName("name", lang), src)
			if name != "" && !strings.HasPrefix(name, "_") {
				syms = append(syms, SymbolEntry{Name: name, Kind: "class"})
			}
		case "function_definition":
			name := nodeTextTrimmed(ch.ChildByFieldName("name", lang), src)
			if name != "" && !strings.HasPrefix(name, "_") {
				syms = append(syms, SymbolEntry{Name: name, Kind: "func"})
			}
		case "import_statement":
			for j := 0; j < ch.NamedChildCount(); j++ {
				sub := ch.NamedChild(j)
				if sub == nil {
					continue
				}
				switch sub.Type(lang) {
				case "dotted_name":
					if imp := nodeTextTrimmed(sub, src); imp != "" {
						imports = append(imports, imp)
					}
				case "aliased_import":
					if nameNode := sub.ChildByFieldName("name", lang); nameNode != nil {
						if imp := nodeTextTrimmed(nameNode, src); imp != "" {
							imports = append(imports, imp)
						}
					}
				}
			}
		case "import_from_statement":
			if mod := ch.ChildByFieldName("module_name", lang); mod != nil {
				if imp := nodeTextTrimmed(mod, src); imp != "" {
					imports = append(imports, imp)
				}
			}
		}
	}
	return "", syms, imports
}

func extractKotlinAST(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (string, []SymbolEntry, []string) {
	var pkgName string
	var syms []SymbolEntry
	var imports []string

	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		if ch == nil || ch.IsError() {
			continue
		}
		switch ch.Type(lang) {
		case "package_header":
			txt := strings.TrimSpace(strings.TrimPrefix(nodeTextTrimmed(ch, src), "package"))
			if txt != "" {
				pkgName = txt
			}
		case "import_list":
			for j := 0; j < ch.NamedChildCount(); j++ {
				ih := ch.NamedChild(j)
				if ih != nil && ih.Type(lang) == "import_header" {
					txt := strings.TrimSpace(strings.TrimPrefix(nodeTextTrimmed(ih, src), "import"))
					if txt != "" {
						imports = append(imports, txt)
					}
				}
			}
		case "import_header":
			txt := strings.TrimSpace(strings.TrimPrefix(nodeTextTrimmed(ch, src), "import"))
			if txt != "" {
				imports = append(imports, txt)
			}
		case "class_declaration":
			if kotlinIsNonPublic(ch, lang, src) {
				continue
			}
			name := firstChildTextByTypes(ch, lang, src, "type_identifier", "simple_identifier")
			if name == "" {
				continue
			}
			kind := "class"
			header := nodeTextTrimmed(ch, src)
			if idx := strings.IndexAny(header, "{("); idx > 0 {
				header = header[:idx]
			}
			if strings.Contains(header, "interface ") {
				kind = "interface"
			} else if strings.Contains(header, "enum ") {
				kind = "enum"
			}
			syms = append(syms, SymbolEntry{Name: name, Kind: kind})
		case "object_declaration":
			if kotlinIsNonPublic(ch, lang, src) {
				continue
			}
			if name := firstChildTextByTypes(ch, lang, src, "type_identifier", "simple_identifier"); name != "" {
				syms = append(syms, SymbolEntry{Name: name, Kind: "class"})
			}
		case "function_declaration":
			if kotlinIsNonPublic(ch, lang, src) {
				continue
			}
			if name := firstChildTextByTypes(ch, lang, src, "simple_identifier"); name != "" {
				syms = append(syms, SymbolEntry{Name: name, Kind: "func"})
			}
		}
	}
	return pkgName, syms, imports
}

func kotlinIsNonPublic(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	for i := 0; i < n.NamedChildCount(); i++ {
		ch := n.NamedChild(i)
		if ch != nil && ch.Type(lang) == "modifiers" {
			txt := nodeTextTrimmed(ch, src)
			if strings.Contains(txt, "private") || strings.Contains(txt, "internal") || strings.Contains(txt, "protected") {
				return true
			}
		}
	}
	return false
}

func firstChildTextByTypes(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, types ...string) string {
	for i := 0; i < n.NamedChildCount(); i++ {
		ch := n.NamedChild(i)
		if ch == nil {
			continue
		}
		t := ch.Type(lang)
		if slices.Contains(types, t) {
			return nodeTextTrimmed(ch, src)
		}
	}
	return ""
}

func extractRustAST(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) (string, []SymbolEntry, []string) {
	var syms []SymbolEntry
	var imports []string

	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		if ch == nil || ch.IsError() {
			continue
		}
		switch ch.Type(lang) {
		case "use_declaration":
			txt := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(nodeTextTrimmed(ch, src), "use "), ";"))
			if txt != "" {
				imports = append(imports, txt)
			}
		case "trait_item", "struct_item", "enum_item", "type_item", "function_item":
			if !rustHasPubVisibility(ch, lang) {
				continue
			}
			name := nodeTextTrimmed(ch.ChildByFieldName("name", lang), src)
			if name == "" {
				continue
			}
			kind := "type"
			switch ch.Type(lang) {
			case "trait_item":
				kind = "trait"
			case "struct_item":
				kind = "struct"
			case "enum_item":
				kind = "enum"
			case "function_item":
				kind = "func"
			}
			syms = append(syms, SymbolEntry{Name: name, Kind: kind})
		}
	}
	return "", syms, imports
}

func rustHasPubVisibility(n *gotreesitter.Node, lang *gotreesitter.Language) bool {
	for i := 0; i < n.NamedChildCount(); i++ {
		ch := n.NamedChild(i)
		if ch != nil && ch.Type(lang) == "visibility_modifier" {
			return true
		}
	}
	return false
}

// resolveMultilangImport resolves a raw AST import string into zero or more
// repository-relative package directories for C3 boundary checking.
func resolveMultilangImport(lang, srcDir, rawImp, crateRoot string, knownDirs, knownFiles map[string]bool, jvmPkgToDir map[string]string) []string {
	imp := strings.TrimSpace(rawImp)
	if imp == "" {
		return nil
	}
	switch lang {
	case "java", "kotlin":
		return resolveJVMImport(imp, jvmPkgToDir)
	case "typescript", "javascript":
		return resolveTSJSImport(srcDir, imp, knownDirs, knownFiles)
	case "python":
		return resolvePythonImport(srcDir, imp, knownDirs)
	case "rust":
		return resolveRustImport(srcDir, imp, crateRoot, knownDirs)
	default:
		return nil
	}
}

func resolveJVMImport(imp string, jvmPkgToDir map[string]string) []string {
	cleaned := strings.TrimSpace(imp)
	if idx := strings.Index(cleaned, " as "); idx > 0 {
		cleaned = strings.TrimSpace(cleaned[:idx])
	}
	cleaned = strings.TrimSuffix(cleaned, ".*")
	for cleaned != "" {
		if dir, ok := jvmPkgToDir[cleaned]; ok {
			return []string{dir}
		}
		lastDot := strings.LastIndex(cleaned, ".")
		if lastDot <= 0 {
			break
		}
		cleaned = cleaned[:lastDot]
	}
	return nil
}

func resolveTSJSImport(srcDir, imp string, knownDirs, knownFiles map[string]bool) []string {
	if !strings.HasPrefix(imp, ".") {
		// Bare specifier: only match if it directly names a known repo-relative dir.
		clean := filepath.ToSlash(filepath.Clean(imp))
		if knownDirs[clean] {
			return []string{clean}
		}
		return nil
	}
	joined := filepath.ToSlash(filepath.Clean(filepath.Join(srcDir, imp)))
	if knownDirs[joined] {
		return []string{joined}
	}
	// Check if joined is a file path (with or without extension).
	if knownFiles[joined] {
		return []string{filepath.ToSlash(filepath.Dir(joined))}
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
		if knownFiles[joined+ext] {
			return []string{filepath.ToSlash(filepath.Dir(joined + ext))}
		}
	}
	// Fallback: parent directory if it's a known package directory.
	parent := filepath.ToSlash(filepath.Dir(joined))
	if parent != "" && parent != "." && knownDirs[parent] {
		return []string{parent}
	}
	return nil
}

func resolvePythonImport(srcDir, imp string, knownDirs map[string]bool) []string {
	// Relative import: leading dots (e.g. ".utils", "..db", "..db.repo")
	if strings.HasPrefix(imp, ".") {
		dots := 0
		for dots < len(imp) && imp[dots] == '.' {
			dots++
		}
		rest := strings.TrimPrefix(imp[dots:], ".")
		base := srcDir
		for i := 1; i < dots; i++ {
			base = filepath.ToSlash(filepath.Dir(base))
		}
		var cand string
		if rest != "" {
			rel := strings.ReplaceAll(rest, ".", "/")
			if base == "." || base == "" {
				cand = filepath.ToSlash(filepath.Clean(rel))
			} else {
				cand = filepath.ToSlash(filepath.Clean(filepath.Join(base, rel)))
			}
		} else {
			cand = base
		}
		return matchLongestKnownDir(cand, knownDirs)
	}
	// Absolute dotted import (e.g. "app.db.repo" or "src.app.db")
	slashPath := strings.ReplaceAll(imp, ".", "/")
	if dirs := matchLongestKnownDir(slashPath, knownDirs); len(dirs) > 0 {
		return dirs
	}
	// Also check under common "src/" root layout.
	return matchLongestKnownDir("src/"+slashPath, knownDirs)
}

func resolveRustImport(srcDir, imp, crateRoot string, knownDirs map[string]bool) []string {
	expanded := expandRustUsePaths(imp)
	seen := make(map[string]bool, len(expanded))
	var out []string
	for _, pathStr := range expanded {
		var cand string
		switch {
		case strings.HasPrefix(pathStr, "crate::"):
			rest := strings.ReplaceAll(strings.TrimPrefix(pathStr, "crate::"), "::", "/")
			if crateRoot != "" && crateRoot != "." {
				cand = filepath.ToSlash(filepath.Clean(filepath.Join(crateRoot, rest)))
			} else {
				cand = filepath.ToSlash(filepath.Clean(rest))
			}
		case strings.HasPrefix(pathStr, "super::"):
			base := srcDir
			rem := pathStr
			for strings.HasPrefix(rem, "super::") {
				base = filepath.ToSlash(filepath.Dir(base))
				rem = strings.TrimPrefix(rem, "super::")
			}
			rest := strings.ReplaceAll(rem, "::", "/")
			if base == "." || base == "" {
				cand = filepath.ToSlash(filepath.Clean(rest))
			} else {
				cand = filepath.ToSlash(filepath.Clean(filepath.Join(base, rest)))
			}
		case strings.HasPrefix(pathStr, "self::"):
			rest := strings.ReplaceAll(strings.TrimPrefix(pathStr, "self::"), "::", "/")
			if srcDir == "." || srcDir == "" {
				cand = filepath.ToSlash(filepath.Clean(rest))
			} else {
				cand = filepath.ToSlash(filepath.Clean(filepath.Join(srcDir, rest)))
			}
		default:
			continue
		}
		for _, d := range matchLongestKnownDir(cand, knownDirs) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out
}

func expandRustUsePaths(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	openIdx := strings.Index(s, "{")
	closeIdx := strings.LastIndex(s, "}")
	if openIdx > 0 && closeIdx > openIdx {
		prefix := strings.TrimSpace(s[:openIdx])
		inner := s[openIdx+1 : closeIdx]
		parts := strings.Split(inner, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			p := strings.TrimSpace(part)
			if p == "" || p == "self" {
				p = strings.TrimSuffix(prefix, "::")
			} else {
				if asIdx := strings.Index(p, " as "); asIdx > 0 {
					p = strings.TrimSpace(p[:asIdx])
				}
				p = prefix + p
			}
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	if asIdx := strings.Index(s, " as "); asIdx > 0 {
		s = strings.TrimSpace(s[:asIdx])
	}
	s = strings.TrimSuffix(s, "::*")
	return []string{s}
}

func matchLongestKnownDir(cand string, knownDirs map[string]bool) []string {
	cur := filepath.ToSlash(filepath.Clean(cand))
	for cur != "" && cur != "." && cur != "/" {
		if knownDirs[cur] {
			return []string{cur}
		}
		parent := filepath.ToSlash(filepath.Dir(cur))
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}
