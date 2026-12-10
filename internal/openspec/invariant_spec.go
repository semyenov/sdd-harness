package openspec

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// SpecInvariant represents an optional `#### Invariant: <title>` block in an OpenSpec markdown file.
type SpecInvariant struct {
	Title       string `json:"title"`
	ForAll      string `json:"for_all,omitempty"`
	Holds       string `json:"holds,omitempty"`
	Description string `json:"description,omitempty"`
	Line        int    `json:"line"`
}

// InvariantCoverageItem records whether a declared SpecInvariant is covered by a Fuzz* or TestProperty* function.
type InvariantCoverageItem struct {
	Invariant   SpecInvariant `json:"invariant"`
	Covered     bool          `json:"covered"`
	MatchedFunc string        `json:"matched_func,omitempty"`
	MatchedFile string        `json:"matched_file,omitempty"`
}

// InvariantCoverageReport summarizes property/fuzz test coverage for declared spec invariants.
type InvariantCoverageReport struct {
	Total       int                     `json:"total"`
	Covered     int                     `json:"covered"`
	Uncovered   int                     `json:"uncovered"`
	Items       []InvariantCoverageItem `json:"items"`
	PropertyFns []string                `json:"property_fns,omitempty"`
	ScanErrors  []string                `json:"scan_errors,omitempty"`
}

// ParseSpecInvariants parses optional `#### Invariant: <title>` blocks from OpenSpec markdown.
// It extracts FORALL / HOLDS clauses as well as free-form property descriptions, ignoring fenced code blocks.
func ParseSpecInvariants(specMarkdown string) []SpecInvariant {
	if strings.TrimSpace(specMarkdown) == "" {
		return nil
	}

	normalized := strings.ReplaceAll(specMarkdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var (
		invariants []SpecInvariant
		current    *SpecInvariant
		forAll     []string
		holds      []string
		desc       []string
		inFence    bool
		fenceChar  byte
	)

	flush := func() {
		if current == nil {
			return
		}
		current.ForAll = strings.Join(forAll, "\n")
		current.Holds = strings.Join(holds, "\n")
		current.Description = strings.Join(desc, "\n")
		invariants = append(invariants, *current)
		current = nil
		forAll = nil
		holds = nil
		desc = nil
	}

	for idx, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)

		// Track fenced code blocks (``` or ~~~).
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
				continue
			}
			if ch == fenceChar {
				inFence = false
				fenceChar = 0
				continue
			}
		}
		if inFence {
			continue
		}

		// Any markdown heading closes the current invariant block.
		if strings.HasPrefix(trimmed, "#") {
			flush()
			if title, ok := parseInvariantHeading(trimmed); ok {
				current = &SpecInvariant{
					Title: title,
					Line:  idx + 1,
				}
			}
			continue
		}

		if current == nil || trimmed == "" {
			continue
		}

		if val, ok := extractClause(trimmed, "FORALL"); ok {
			forAll = append(forAll, val)
			continue
		}
		if val, ok := extractClause(trimmed, "HOLDS"); ok {
			holds = append(holds, val)
			continue
		}

		desc = append(desc, trimmed)
	}

	flush()
	return invariants
}

func parseInvariantHeading(trimmed string) (string, bool) {
	const prefix = "#### "
	if !strings.HasPrefix(trimmed, prefix) {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[len(prefix):])
	lower := strings.ToLower(rest)
	if !strings.HasPrefix(lower, "invariant:") {
		return "", false
	}
	title := strings.TrimSpace(rest[len("invariant:"):])
	if title == "" {
		return "", false
	}
	return title, true
}

func extractClause(trimmed, keyword string) (string, bool) {
	line := trimmed
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
		line = strings.TrimSpace(line[2:])
	}
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, keyword+":") {
		return strings.TrimSpace(line[len(keyword)+1:]), true
	}
	if strings.HasPrefix(upper, keyword+" ") {
		return strings.TrimSpace(line[len(keyword)+1:]), true
	}
	return "", false
}

type discoveredPropertyFn struct {
	Name       string
	File       string
	Doc        string
	NormSuffix string
	Tokens     map[string]struct{}
}

// CheckInvariantTestCoverage scans *_test.go files under testDir using go/ast
// for top-level Fuzz* and TestProperty* functions and checks coverage of declared invariants.
func CheckInvariantTestCoverage(invariants []SpecInvariant, testDir string) InvariantCoverageReport {
	report := InvariantCoverageReport{
		Total: len(invariants),
		Items: make([]InvariantCoverageItem, 0, len(invariants)),
	}

	fns, scanErrs := discoverPropertyTestFuncs(testDir)
	report.ScanErrors = scanErrs

	if len(fns) > 0 {
		names := make([]string, 0, len(fns))
		for _, fn := range fns {
			names = append(names, fn.Name)
		}
		sort.Strings(names)
		report.PropertyFns = names
	}

	for _, inv := range invariants {
		item := InvariantCoverageItem{
			Invariant: inv,
		}
		if matched, ok := matchInvariantToFunc(inv, fns); ok {
			item.Covered = true
			item.MatchedFunc = matched.Name
			item.MatchedFile = matched.File
			report.Covered++
		} else {
			report.Uncovered++
		}
		report.Items = append(report.Items, item)
	}

	return report
}

func discoverPropertyTestFuncs(testDir string) ([]discoveredPropertyFn, []string) {
	if strings.TrimSpace(testDir) == "" {
		return nil, []string{"test directory path is empty"}
	}

	var (
		fns      []discoveredPropertyFn
		scanErrs []string
	)
	fset := token.NewFileSet()

	err := filepath.WalkDir(testDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			scanErrs = append(scanErrs, fmt.Sprintf("%s: %v", path, walkErr))
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" || name == ".worktrees" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			scanErrs = append(scanErrs, fmt.Sprintf("%s: %v", path, parseErr))
			return nil
		}

		relPath, relErr := filepath.Rel(testDir, path)
		if relErr != nil {
			relPath = path
		}
		relPath = filepath.ToSlash(relPath)

		for _, decl := range fileAST.Decls {
			fnDecl, ok := decl.(*ast.FuncDecl)
			if !ok || fnDecl.Recv != nil || fnDecl.Name == nil {
				continue
			}
			fnName := fnDecl.Name.Name
			suffix, isProp := propertyFuncSuffix(fnName)
			if !isProp {
				continue
			}
			docText := ""
			if fnDecl.Doc != nil {
				docText = strings.TrimSpace(fnDecl.Doc.Text())
			}
			fns = append(fns, discoveredPropertyFn{
				Name:       fnName,
				File:       relPath,
				Doc:        docText,
				NormSuffix: normalizeAlnum(suffix),
				Tokens:     tokenizeIdentifier(suffix),
			})
		}
		return nil
	})
	if err != nil {
		scanErrs = append(scanErrs, err.Error())
	}

	sort.Slice(fns, func(i, j int) bool {
		if fns[i].File != fns[j].File {
			return fns[i].File < fns[j].File
		}
		return fns[i].Name < fns[j].Name
	})

	return fns, scanErrs
}

func propertyFuncSuffix(name string) (string, bool) {
	if strings.HasPrefix(name, "Fuzz") && len(name) > len("Fuzz") {
		return name[len("Fuzz"):], true
	}
	if strings.HasPrefix(name, "TestProperty") && len(name) > len("TestProperty") {
		return name[len("TestProperty"):], true
	}
	return "", false
}

func matchInvariantToFunc(inv SpecInvariant, fns []discoveredPropertyFn) (discoveredPropertyFn, bool) {
	if len(fns) == 0 {
		return discoveredPropertyFn{}, false
	}

	normTitle := normalizeAlnum(inv.Title)
	lowerTitle := strings.ToLower(strings.TrimSpace(inv.Title))
	titleTokens := tokenizeText(inv.Title)

	// 1. Exact normalized title match against function suffix.
	if normTitle != "" {
		for _, fn := range fns {
			if fn.NormSuffix == normTitle {
				return fn, true
			}
		}
	}

	// 2. Doc comment explicitly mentions invariant title.
	if lowerTitle != "" {
		for _, fn := range fns {
			if fn.Doc != "" && strings.Contains(strings.ToLower(fn.Doc), lowerTitle) {
				return fn, true
			}
		}
	}

	// 3. Token overlap between invariant title and function suffix.
	if len(titleTokens) > 0 {
		required := (len(titleTokens) + 1) / 2
		if required < 1 {
			required = 1
		}
		bestScore := 0
		var bestFn discoveredPropertyFn
		for _, fn := range fns {
			score := 0
			for tok := range titleTokens {
				if _, ok := fn.Tokens[tok]; ok {
					score++
				}
			}
			if score >= required && score > bestScore {
				bestScore = score
				bestFn = fn
			}
		}
		if bestScore > 0 {
			return bestFn, true
		}
	}

	return discoveredPropertyFn{}, false
}

func normalizeAlnum(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func tokenizeText(s string) map[string]struct{} {
	tokens := make(map[string]struct{})
	var cur []rune
	flush := func() {
		if len(cur) >= 3 {
			tokens[strings.ToLower(string(cur))] = struct{}{}
		}
		cur = cur[:0]
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func tokenizeIdentifier(s string) map[string]struct{} {
	tokens := make(map[string]struct{})
	var cur []rune
	flush := func() {
		if len(cur) >= 3 {
			tokens[strings.ToLower(string(cur))] = struct{}{}
		}
		cur = cur[:0]
	}
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if i > 0 && unicode.IsUpper(r) && len(cur) > 0 {
			prev := runes[i-1]
			if unicode.IsLower(prev) || unicode.IsDigit(prev) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return tokens
}
