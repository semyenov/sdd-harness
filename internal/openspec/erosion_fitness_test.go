package openspec

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeErosionTestFile(t *testing.T, root, relPath, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", relPath, err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", relPath, err)
	}
}

func makeFunctionBody(name string, bodyLines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(x int) int {\n", name)
	for i := 0; i < bodyLines; i++ {
		fmt.Fprintf(&b, "\tx += %d\n", i+1)
	}
	b.WriteString("\treturn x\n}\n")
	return b.String()
}

func TestCheckErosionBudgets_PassWithinBudgets(t *testing.T) {
	dir := t.TempDir()
	writeErosionTestFile(t, dir, "internal/sample/a.go", "package sample\n\n"+makeFunctionBody("SmallA", 10))
	writeErosionTestFile(t, dir, "cmd/app/main.go", "package main\n\nfunc main() {\n\tprintln(\"ok\")\n}\n")

	rep, err := CheckErosionBudgets(dir, ErosionBudgetConfig{})
	if err != nil {
		t.Fatalf("CheckErosionBudgets returned error: %v", err)
	}
	if !rep.Passed {
		t.Fatalf("expected Passed=true, got false; warnings=%v", rep.Warnings)
	}
	if rep.MaxFunctionLOC != DefaultMaxFunctionLOC {
		t.Fatalf("expected default MaxFunctionLOC=%d, got %d", DefaultMaxFunctionLOC, rep.MaxFunctionLOC)
	}
	if rep.MinDuplicateBlockLines != DefaultMinDuplicateBlockLines {
		t.Fatalf("expected default MinDuplicateBlockLines=%d, got %d", DefaultMinDuplicateBlockLines, rep.MinDuplicateBlockLines)
	}
	if rep.MaxCloneRatio != DefaultMaxCloneRatio {
		t.Fatalf("expected default MaxCloneRatio=%v, got %v", DefaultMaxCloneRatio, rep.MaxCloneRatio)
	}
	if len(rep.OversizedFunctions) != 0 {
		t.Fatalf("expected no oversized functions, got %+v", rep.OversizedFunctions)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", rep.Warnings)
	}
}

func TestCheckErosionBudgets_OversizedFunctionFails(t *testing.T) {
	dir := t.TempDir()
	// 125 body lines + header + return + closing brace = 128 lines > 120 default.
	writeErosionTestFile(t, dir, "internal/sample/big.go", "package sample\n\n"+makeFunctionBody("TooLong", 125))

	rep, err := CheckErosionBudgets(dir, ErosionBudgetConfig{})
	if err != nil {
		t.Fatalf("CheckErosionBudgets returned error: %v", err)
	}
	if rep.Passed {
		t.Fatalf("expected Passed=false for oversized function")
	}
	if len(rep.OversizedFunctions) != 1 {
		t.Fatalf("expected 1 oversized function, got %d: %+v", len(rep.OversizedFunctions), rep.OversizedFunctions)
	}
	fn := rep.OversizedFunctions[0]
	if fn.File != "internal/sample/big.go" || fn.Name != "TooLong" || fn.Lines <= DefaultMaxFunctionLOC {
		t.Fatalf("unexpected oversized function entry: %+v", fn)
	}
	if len(rep.Warnings) == 0 || !strings.Contains(rep.Warnings[0], "TooLong") {
		t.Fatalf("expected warning mentioning TooLong, got %v", rep.Warnings)
	}
}

func TestCheckErosionBudgets_ExcludesTestFiles(t *testing.T) {
	dir := t.TempDir()
	writeErosionTestFile(t, dir, "internal/sample/ok.go", "package sample\n\nfunc Ok() int { return 1 }\n")
	writeErosionTestFile(t, dir, "internal/sample/ok_test.go", "package sample\n\n"+makeFunctionBody("HugeTestHelper", 150))

	rep, err := CheckErosionBudgets(dir, ErosionBudgetConfig{})
	if err != nil {
		t.Fatalf("CheckErosionBudgets returned error: %v", err)
	}
	if !rep.Passed {
		t.Fatalf("expected test files to be excluded, got warnings=%v", rep.Warnings)
	}
	if rep.CheckedFiles != 1 {
		t.Fatalf("expected CheckedFiles=1, got %d", rep.CheckedFiles)
	}
	if len(rep.OversizedFunctions) != 0 || len(rep.DuplicateBlocks) != 0 {
		t.Fatalf("expected no findings, got oversized=%+v dups=%+v", rep.OversizedFunctions, rep.DuplicateBlocks)
	}
}

func TestCheckErosionBudgets_DuplicateBlocksExceedCloneRatio(t *testing.T) {
	dir := t.TempDir()
	sharedBlock := `package dup

func Compute(a, b int) int {
	v1 := a + b
	v2 := v1 * 2
	v3 := v2 - a
	v4 := v3 + b
	v5 := v4 * 3
	v6 := v5 - v1
	v7 := v6 + v2
	v8 := v7 - v3
	return v8
}
`
	writeErosionTestFile(t, dir, "internal/dup/one.go", sharedBlock)
	writeErosionTestFile(t, dir, "internal/dup/two.go", strings.Replace(sharedBlock, "Compute", "ComputeCopy", 1))

	rep, err := CheckErosionBudgets(dir, ErosionBudgetConfig{
		MaxFunctionLOC:         120,
		MinDuplicateBlockLines: 8,
		MaxCloneRatio:          0.15,
	})
	if err != nil {
		t.Fatalf("CheckErosionBudgets returned error: %v", err)
	}
	if rep.Passed {
		t.Fatalf("expected Passed=false when clone ratio exceeds budget; ratio=%.4f", rep.CloneRatio)
	}
	if rep.CloneRatio <= 0.15 {
		t.Fatalf("expected CloneRatio > 0.15, got %.4f", rep.CloneRatio)
	}
	if len(rep.DuplicateBlocks) == 0 {
		t.Fatalf("expected DuplicateBlocks to be non-empty")
	}
	foundCloneWarning := false
	for _, w := range rep.Warnings {
		if strings.Contains(w, "clone ratio") {
			foundCloneWarning = true
			break
		}
	}
	if !foundCloneWarning {
		t.Fatalf("expected clone ratio warning, got %v", rep.Warnings)
	}
}

func TestCheckErosionBudgets_Deterministic(t *testing.T) {
	dir := t.TempDir()
	block := `package det

func Work(a int) int {
	x1 := a + 1
	x2 := x1 + 2
	x3 := x2 + 3
	x4 := x3 + 4
	x5 := x4 + 5
	x6 := x5 + 6
	x7 := x6 + 7
	x8 := x7 + 8
	return x8
}
`
	writeErosionTestFile(t, dir, "internal/det/a.go", block)
	writeErosionTestFile(t, dir, "internal/det/b.go", strings.Replace(block, "Work", "WorkB", 1))

	cfg := ErosionBudgetConfig{MaxFunctionLOC: 10, MinDuplicateBlockLines: 8, MaxCloneRatio: 0.15}
	first, err := CheckErosionBudgets(dir, cfg)
	if err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	second, err := CheckErosionBudgets(dir, cfg)
	if err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("expected deterministic output:\nfirst=%+v\nsecond=%+v", first, second)
	}
}
