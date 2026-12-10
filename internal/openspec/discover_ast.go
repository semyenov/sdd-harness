package openspec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxASTPackagesInReport  = 25
	maxASTSymbolsPerPackage = 15
	maxASTImportsPerPackage = 25
	maxASTFileBytes         = 512 * 1024
)

// SymbolEntry describes an exported/public symbol extracted via AST analysis.
type SymbolEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // interface | trait | struct | class | enum | type | func
}

// PackageSymbolIndex summarizes public symbols and imports for a package/module directory.
type PackageSymbolIndex struct {
	Package  string        `json:"package"`
	Dir      string        `json:"dir"`
	Language string        `json:"language,omitempty"`
	Symbols  []SymbolEntry `json:"symbols"`
	Imports  []string      `json:"imports,omitempty"`
}

type pkgSymbolAccumulator struct {
	pkgName  string
	dir      string
	language string
	seen     map[string]SymbolEntry
	imports  map[string]bool
}

type symbolCollector struct {
	goAST *goASTCollector
	ts    *treeSitterCollector
}

func newSymbolCollector() *symbolCollector {
	return &symbolCollector{
		goAST: newGoASTCollector(),
		ts:    newTreeSitterCollector(),
	}
}

func (c *symbolCollector) collectFile(absPath, relPath, lang string) {
	if lang == "go" {
		c.goAST.collectFile(absPath, relPath)
		return
	}
	c.ts.collectFile(absPath, relPath, lang)
}

func (c *symbolCollector) build() []PackageSymbolIndex {
	all := make([]*pkgSymbolAccumulator, 0, len(c.goAST.pkgs)+len(c.ts.pkgs))
	for _, acc := range c.goAST.pkgs {
		all = append(all, acc)
	}
	for _, acc := range c.ts.pkgs {
		all = append(all, acc)
	}
	return buildPackageSymbolIndices(all)
}

func newGoASTCollector() *goASTCollector {
	return &goASTCollector{
		fset: token.NewFileSet(),
		pkgs: make(map[string]*pkgSymbolAccumulator),
	}
}

type goASTCollector struct {
	fset *token.FileSet
	pkgs map[string]*pkgSymbolAccumulator
}

func (c *goASTCollector) collectFile(absPath, relPath string) {
	if !strings.HasSuffix(relPath, ".go") || strings.HasSuffix(relPath, "_test.go") {
		return
	}
	file, err := parser.ParseFile(c.fset, absPath, nil, 0)
	if err != nil || file == nil || file.Name == nil {
		return
	}
	pkgName := strings.TrimSpace(file.Name.Name)
	if pkgName == "" || strings.HasSuffix(pkgName, "_test") {
		return
	}
	dir := filepath.ToSlash(filepath.Dir(relPath))
	acc, ok := c.pkgs[dir]
	if !ok {
		acc = &pkgSymbolAccumulator{
			pkgName:  pkgName,
			dir:      dir,
			language: "go",
			seen:     make(map[string]SymbolEntry),
			imports:  make(map[string]bool),
		}
		c.pkgs[dir] = acc
	}

	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		p := strings.Trim(strings.TrimSpace(imp.Path.Value), `"`)
		if p != "" {
			acc.imports[p] = true
		}
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil || !ast.IsExported(ts.Name.Name) {
					continue
				}
				kind := "type"
				switch ts.Type.(type) {
				case *ast.InterfaceType:
					kind = "interface"
				case *ast.StructType:
					kind = "struct"
				}
				acc.seen[ts.Name.Name] = SymbolEntry{Name: ts.Name.Name, Kind: kind}
			}
		case *ast.FuncDecl:
			if d.Recv != nil || d.Name == nil || !ast.IsExported(d.Name.Name) {
				continue
			}
			acc.seen[d.Name.Name] = SymbolEntry{Name: d.Name.Name, Kind: "func"}
		}
	}
}

func symbolKindPriority(kind string) int {
	switch kind {
	case "interface", "trait":
		return 0
	case "struct", "class":
		return 1
	case "enum", "type":
		return 2
	case "func":
		return 3
	default:
		return 4
	}
}

func buildPackageSymbolIndices(accs []*pkgSymbolAccumulator) []PackageSymbolIndex {
	if len(accs) == 0 {
		return nil
	}
	out := make([]PackageSymbolIndex, 0, len(accs))
	for _, acc := range accs {
		if len(acc.seen) == 0 {
			continue
		}
		syms := make([]SymbolEntry, 0, len(acc.seen))
		for _, s := range acc.seen {
			syms = append(syms, s)
		}
		sort.Slice(syms, func(i, j int) bool {
			pi, pj := symbolKindPriority(syms[i].Kind), symbolKindPriority(syms[j].Kind)
			if pi != pj {
				return pi < pj
			}
			return syms[i].Name < syms[j].Name
		})
		if len(syms) > maxASTSymbolsPerPackage {
			syms = syms[:maxASTSymbolsPerPackage]
		}
		var imps []string
		if len(acc.imports) > 0 {
			imps = make([]string, 0, len(acc.imports))
			for imp := range acc.imports {
				imps = append(imps, imp)
			}
			sort.Strings(imps)
			if len(imps) > maxASTImportsPerPackage {
				imps = imps[:maxASTImportsPerPackage]
			}
		}
		out = append(out, PackageSymbolIndex{
			Package:  acc.pkgName,
			Dir:      acc.dir,
			Language: acc.language,
			Symbols:  syms,
			Imports:  imps,
		})
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Symbols) != len(out[j].Symbols) {
			return len(out[i].Symbols) > len(out[j].Symbols)
		}
		if out[i].Dir != out[j].Dir {
			return out[i].Dir < out[j].Dir
		}
		return out[i].Language < out[j].Language
	})
	if len(out) > maxASTPackagesInReport {
		out = out[:maxASTPackagesInReport]
	}
	return out
}
