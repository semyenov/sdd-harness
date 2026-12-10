package openspec

import (
	"testing"
)

func TestCheckTestWeakening_DetectsAddedSkip(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestParse(t *testing.T) {
	if got := 1; got != 1 {
		t.Fatalf("unexpected %d", got)
	}
}
`)

	cases := []struct {
		name     string
		skipStmt string
	}{
		{name: "Skip", skipStmt: `t.Skip("flaky")`},
		{name: "Skipf", skipStmt: `t.Skipf("flaky %d", 1)`},
		{name: "SkipNow", skipStmt: `t.SkipNow()`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			after := []byte(`package sample

import "testing"

func TestParse(t *testing.T) {
	` + tc.skipStmt + `
	if got := 1; got != 1 {
		t.Fatalf("unexpected %d", got)
	}
}
`)
			findings := CheckTestWeakening(before, after, "sample_test.go")
			if len(findings) != 1 {
				t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
			}
			f := findings[0]
			if f.Kind != TestWeakeningSkipped {
				t.Fatalf("expected kind %q, got %q", TestWeakeningSkipped, f.Kind)
			}
			if f.TestName != "TestParse" {
				t.Fatalf("expected TestName TestParse, got %q", f.TestName)
			}
			if f.File != "sample_test.go" {
				t.Fatalf("expected File sample_test.go, got %q", f.File)
			}
			if f.Line <= 0 {
				t.Fatalf("expected positive line number, got %d", f.Line)
			}
		})
	}
}

func TestCheckTestWeakening_PreservingExistingSkipProducesNoFinding(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestIntegration(t *testing.T) {
	t.Skip("requires docker")
	t.Errorf("unreachable")
}
`)
	after := []byte(`package sample

import "testing"

func TestIntegration(t *testing.T) {
	t.Skip("requires docker daemon")
	_ = "refactored"
	t.Errorf("still here")
}
`)
	findings := CheckTestWeakening(before, after, "sample_test.go")
	if len(findings) != 0 {
		t.Fatalf("expected no findings, got %+v", findings)
	}
}

func TestCheckTestWeakening_DetectsDeletedTest(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestAlpha(t *testing.T) {
	t.Error("alpha")
}

func TestBeta(t *testing.T) {
	t.Fatal("beta")
}
`)
	after := []byte(`package sample

import "testing"

func TestAlpha(t *testing.T) {
	t.Error("alpha")
}
`)
	findings := CheckTestWeakening(before, after, "sample_test.go")
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
	}
	if findings[0].Kind != TestWeakeningDeleted || findings[0].TestName != "TestBeta" {
		t.Fatalf("unexpected finding: %+v", findings[0])
	}
}

func TestCheckTestWeakening_DetectsSharpAssertionReduction(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestValidate(t *testing.T) {
	t.Fatalf("a")
	t.Errorf("b")
	assert.Equal(t, 1, 1)
	require.NoError(t, nil)
}
`)
	after := []byte(`package sample

import "testing"

func TestValidate(t *testing.T) {
	require.NoError(t, nil)
}
`)
	findings := CheckTestWeakening(before, after, "sample_test.go")
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
	}
	f := findings[0]
	if f.Kind != TestWeakeningAssertionsReduced {
		t.Fatalf("expected kind %q, got %q", TestWeakeningAssertionsReduced, f.Kind)
	}
	if f.TestName != "TestValidate" {
		t.Fatalf("expected TestValidate, got %q", f.TestName)
	}
	if f.BeforeAssertions != 4 || f.AfterAssertions != 1 {
		t.Fatalf("expected 4 -> 1 assertions, got %d -> %d", f.BeforeAssertions, f.AfterAssertions)
	}
}

func TestCheckTestWeakening_DetectsAllAssertionsRemoved(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestSingleCheck(t *testing.T) {
	t.FailNow()
}
`)
	after := []byte(`package sample

import "testing"

func TestSingleCheck(t *testing.T) {
	_ = 42
}
`)
	findings := CheckTestWeakening(before, after, "sample_test.go")
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
	}
	if findings[0].Kind != TestWeakeningAssertionsReduced || findings[0].BeforeAssertions != 1 || findings[0].AfterAssertions != 0 {
		t.Fatalf("unexpected finding: %+v", findings[0])
	}
}

func TestCheckTestWeakening_NonWeakeningRefactoringProducesNoFindings(t *testing.T) {
	before := []byte(`package sample

import "testing"

func TestValidate(t *testing.T) {
	t.Errorf("a")
	t.Errorf("b")
	assert.True(t, true)
	require.NoError(t, nil)
}
`)
	after := []byte(`package sample

import "testing"

func TestValidate(t *testing.T) {
	// Refactored 4 assertions into 3 (not a sharp >=50% drop) and added a new test.
	t.Errorf("ab")
	assert.True(t, true)
	require.NoError(t, nil)
}

func TestExtra(t *testing.T) {
	t.Fatal("new coverage")
}
`)
	findings := CheckTestWeakening(before, after, "sample_test.go")
	if len(findings) != 0 {
		t.Fatalf("expected no findings for non-weakening refactoring, got %+v", findings)
	}
}

func TestCheckTestWeakening_IgnoresNonTestAndNewFiles(t *testing.T) {
	src := []byte(`package sample

import "testing"

func TestSomething(t *testing.T) {
	t.Fatal("fail")
}
`)
	if findings := CheckTestWeakening(src, []byte("package sample\n"), "sample.go"); len(findings) != 0 {
		t.Fatalf("expected non-test file to be ignored, got %+v", findings)
	}
	if findings := CheckTestWeakening(nil, src, "sample_test.go"); len(findings) != 0 {
		t.Fatalf("expected new test file to produce no findings, got %+v", findings)
	}
}
