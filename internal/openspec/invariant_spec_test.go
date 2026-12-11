package openspec

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSpecInvariants_ForAllAndHolds(t *testing.T) {
	md := `# Example Spec

## ADDED Requirements

### Requirement: Serialization

#### Scenario: Basic round-trip
- GIVEN a valid payload
- WHEN encoded and decoded
- THEN it matches

#### Invariant: Round-trip serialization
- FORALL valid payloads
- HOLDS decode(encode(p)) == p
`

	invs := ParseSpecInvariants(md)
	if len(invs) != 1 {
		t.Fatalf("expected 1 invariant, got %d", len(invs))
	}
	inv := invs[0]
	if inv.Title != "Round-trip serialization" {
		t.Errorf("unexpected title: %q", inv.Title)
	}
	if inv.ForAll != "valid payloads" {
		t.Errorf("unexpected ForAll: %q", inv.ForAll)
	}
	if inv.Holds != "decode(encode(p)) == p" {
		t.Errorf("unexpected Holds: %q", inv.Holds)
	}
	if inv.Line != 12 {
		t.Errorf("expected line 12, got %d", inv.Line)
	}
}

func TestParseSpecInvariants_FreeFormAndFencedCodeIgnored(t *testing.T) {
	md := `# Example Spec

#### Invariant: Monotonic sequence
Every generated sequence ID is strictly greater than the previous ID.

` + "```markdown\n#### Invariant: Fake example\n- FORALL x\n- HOLDS true\n```" + `

### Requirement: Next section
Some text.
`

	invs := ParseSpecInvariants(md)
	if len(invs) != 1 {
		t.Fatalf("expected 1 invariant, got %d: %+v", len(invs), invs)
	}
	if invs[0].Title != "Monotonic sequence" {
		t.Errorf("unexpected title: %q", invs[0].Title)
	}
	if invs[0].Description != "Every generated sequence ID is strictly greater than the previous ID." {
		t.Errorf("unexpected description: %q", invs[0].Description)
	}
}

func TestParseSpecInvariants_Empty(t *testing.T) {
	if got := ParseSpecInvariants(""); len(got) != 0 {
		t.Fatalf("expected 0 invariants for empty input, got %d", len(got))
	}
	if got := ParseSpecInvariants("# Spec\n#### Scenario: Only scenario\n- GIVEN x\n"); len(got) != 0 {
		t.Fatalf("expected 0 invariants when none declared, got %d", len(got))
	}
}

func TestCheckInvariantTestCoverage_CoveredByFuzzAndProperty(t *testing.T) {
	dir := t.TempDir()
	testSrc := `package sample

import "testing"

func FuzzRoundTripSerialization(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte) {})
}

func TestPropertyMonotonicSequence(t *testing.T) {}

// Covers: Doc comment invariant
func TestPropertyCustomName(t *testing.T) {}
`
	if err := os.WriteFile(filepath.Join(dir, "sample_test.go"), []byte(testSrc), 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	invariants := []SpecInvariant{
		{Title: "Round-trip serialization"},
		{Title: "Monotonic sequence"},
		{Title: "Doc comment invariant"},
	}

	report := CheckInvariantTestCoverage(invariants, dir)
	if report.Total != 3 || report.Covered != 3 || report.Uncovered != 0 {
		t.Fatalf("unexpected summary: total=%d covered=%d uncovered=%d", report.Total, report.Covered, report.Uncovered)
	}
	if len(report.ScanErrors) != 0 {
		t.Fatalf("unexpected scan errors: %v", report.ScanErrors)
	}

	if report.Items[0].MatchedFunc != "FuzzRoundTripSerialization" || report.Items[0].MatchedFile != "sample_test.go" {
		t.Errorf("unexpected match for item 0: %+v", report.Items[0])
	}
	if report.Items[1].MatchedFunc != "TestPropertyMonotonicSequence" || report.Items[1].MatchedFile != "sample_test.go" {
		t.Errorf("unexpected match for item 1: %+v", report.Items[1])
	}
	if report.Items[2].MatchedFunc != "TestPropertyCustomName" || report.Items[2].MatchedFile != "sample_test.go" {
		t.Errorf("unexpected match for item 2: %+v", report.Items[2])
	}
}

func TestCheckInvariantTestCoverage_UncoveredWhenOnlyUnitTestExists(t *testing.T) {
	dir := t.TempDir()
	testSrc := `package sample

import "testing"

func TestUnitNormalization(t *testing.T) {}
`
	if err := os.WriteFile(filepath.Join(dir, "norm_test.go"), []byte(testSrc), 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	invariants := []SpecInvariant{
		{Title: "Idempotent normalization"},
	}

	report := CheckInvariantTestCoverage(invariants, dir)
	if report.Total != 1 || report.Covered != 0 || report.Uncovered != 1 {
		t.Fatalf("unexpected summary: total=%d covered=%d uncovered=%d", report.Total, report.Covered, report.Uncovered)
	}
	if report.Items[0].Covered {
		t.Errorf("expected invariant to be uncovered, got %+v", report.Items[0])
	}
}

func TestParseSpecInvariants_IgnoresNestedFourBacktickFences(t *testing.T) {
	md := "\uFEFF```markdown\n" +
		"#### Invariant: Fake BOM fenced invariant\n" +
		"- FORALL z\n" +
		"- HOLDS false\n" +
		"```\n\n" +
		"# Example Spec\n\n" +
		"```code```\n\n" +
		"#### Invariant: Real invariant\n" +
		"- FORALL x\n" +
		"- HOLDS f(x) == f(f(x))\n\n" +
		"````markdown\n" +
		"```markdown\n" +
		"#### Invariant: Fenced invariant\n" +
		"- FORALL y\n" +
		"- HOLDS false\n" +
		"```\n" +
		"````\n"

	invs := ParseSpecInvariants(md)
	if len(invs) != 1 || invs[0].Title != "Real invariant" {
		t.Fatalf("ParseSpecInvariants = %+v, want single 'Real invariant'", invs)
	}
}
