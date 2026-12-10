package openspec

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
)

// TestWeakeningKind classifies a detected test-weakening pattern in a Go test file.
type TestWeakeningKind string

const (
	TestWeakeningSkipped           TestWeakeningKind = "test_skipped"
	TestWeakeningDeleted           TestWeakeningKind = "test_deleted"
	TestWeakeningAssertionsReduced TestWeakeningKind = "assertions_reduced"
)

// TestWeakeningFinding describes a single test-weakening violation detected by AST diff.
type TestWeakeningFinding struct {
	Kind             TestWeakeningKind `json:"kind"`
	File             string            `json:"file"`
	TestName         string            `json:"test_name"`
	Line             int               `json:"line,omitempty"`
	BeforeAssertions int               `json:"before_assertions,omitempty"`
	AfterAssertions  int               `json:"after_assertions,omitempty"`
	Message          string            `json:"message"`
}

type testFuncMetrics struct {
	name          string
	line          int
	skipCount     int
	firstSkipLine int
	assertions    int
}

// CheckTestWeakening compares Go AST of a *_test.go file before and after edits
// and reports newly skipped tests, deleted Test* functions, and sharp assertion reductions.
func CheckTestWeakening(beforeSrc, afterSrc []byte, filePath string) []TestWeakeningFinding {
	if filePath != "" && !strings.HasSuffix(filePath, "_test.go") {
		return nil
	}
	if len(bytes.TrimSpace(beforeSrc)) == 0 {
		return nil
	}

	beforeFuncs, ok := extractTestFuncMetrics(beforeSrc, filePath)
	if !ok || len(beforeFuncs) == 0 {
		return nil
	}

	var afterFuncs map[string]testFuncMetrics
	if len(bytes.TrimSpace(afterSrc)) == 0 {
		afterFuncs = map[string]testFuncMetrics{}
	} else {
		parsed, ok := extractTestFuncMetrics(afterSrc, filePath)
		if !ok {
			return nil
		}
		afterFuncs = parsed
	}

	var findings []TestWeakeningFinding
	for name, before := range beforeFuncs {
		after, exists := afterFuncs[name]
		if !exists {
			findings = append(findings, TestWeakeningFinding{
				Kind:     TestWeakeningDeleted,
				File:     filePath,
				TestName: name,
				Line:     before.line,
				Message:  fmt.Sprintf("test function %s was deleted", name),
			})
			continue
		}

		if after.skipCount > before.skipCount {
			skipLine := after.firstSkipLine
			if skipLine == 0 {
				skipLine = after.line
			}
			findings = append(findings, TestWeakeningFinding{
				Kind:     TestWeakeningSkipped,
				File:     filePath,
				TestName: name,
				Line:     skipLine,
				Message:  fmt.Sprintf("test function %s gained skip call(s) (%d -> %d)", name, before.skipCount, after.skipCount),
			})
		}

		if isSharpAssertionReduction(before.assertions, after.assertions) {
			findings = append(findings, TestWeakeningFinding{
				Kind:             TestWeakeningAssertionsReduced,
				File:             filePath,
				TestName:         name,
				Line:             after.line,
				BeforeAssertions: before.assertions,
				AfterAssertions:  after.assertions,
				Message:          fmt.Sprintf("test function %s assertions sharply reduced (%d -> %d)", name, before.assertions, after.assertions),
			})
		}
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].TestName != findings[j].TestName {
			return findings[i].TestName < findings[j].TestName
		}
		return findings[i].Kind < findings[j].Kind
	})

	return findings
}

func isSharpAssertionReduction(before, after int) bool {
	if before <= 0 || after >= before {
		return false
	}
	if after == 0 {
		return true
	}
	return after*2 <= before
}

func extractTestFuncMetrics(src []byte, filePath string) (map[string]testFuncMetrics, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, src, 0)
	if err != nil {
		return nil, false
	}

	result := make(map[string]testFuncMetrics)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil {
			continue
		}
		if !strings.HasPrefix(fn.Name.Name, "Test") {
			continue
		}

		metrics := testFuncMetrics{
			name: fn.Name.Name,
			line: fset.Position(fn.Pos()).Line,
		}
		if fn.Body != nil {
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel == nil {
					return true
				}

				if isSkipMethod(sel.Sel.Name) {
					metrics.skipCount++
					if metrics.firstSkipLine == 0 {
						metrics.firstSkipLine = fset.Position(call.Pos()).Line
					}
				}
				if isAssertionCall(sel) {
					metrics.assertions++
				}
				return true
			})
		}
		result[fn.Name.Name] = metrics
	}

	return result, true
}

func isSkipMethod(name string) bool {
	switch name {
	case "Skip", "Skipf", "SkipNow":
		return true
	default:
		return false
	}
}

func isAssertionCall(sel *ast.SelectorExpr) bool {
	switch sel.Sel.Name {
	case "Fatal", "Fatalf", "Error", "Errorf", "Fail", "FailNow":
		return true
	}
	if ident, ok := sel.X.(*ast.Ident); ok {
		if ident.Name == "assert" || ident.Name == "require" {
			return true
		}
	}
	return false
}
