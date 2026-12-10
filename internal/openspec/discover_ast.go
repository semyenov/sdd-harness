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
)

// SymbolEntry describes an exported Go symbol extracted via go/ast.
type SymbolEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // interface | struct | type | func
}

// PackageSymbolIndex summarizes exported Go symbols for a package directory.
type PackageSymbolIndex struct {
	Package string        `json:"package"`
	Dir     string        `json:"dir"`
	Symbols []SymbolEntry `json:"symbols"`
}

type pkgSymbolAccumulator struct {
	pkgName string
	dir     string
	seen    map[string]SymbolEntry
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
			pkgName: pkgName,
			dir:     dir,
			seen:    make(map[string]SymbolEntry),
		}
		c.pkgs[dir] = acc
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
	case "interface":
		return 0
	case "struct":
		return 1
	case "type":
		return 2
	case "func":
		return 3
	default:
		return 4
	}
}

func (c *goASTCollector) build() []PackageSymbolIndex {
	if len(c.pkgs) == 0 {
		return nil
	}
	out := make([]PackageSymbolIndex, 0, len(c.pkgs))
	for _, acc := range c.pkgs {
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
		out = append(out, PackageSymbolIndex{
			Package: acc.pkgName,
			Dir:     acc.dir,
			Symbols: syms,
		})
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Symbols) != len(out[j].Symbols) {
			return len(out[i].Symbols) > len(out[j].Symbols)
		}
		return out[i].Dir < out[j].Dir
	})
	if len(out) > maxASTPackagesInReport {
		out = out[:maxASTPackagesInReport]
	}
	return out
}
