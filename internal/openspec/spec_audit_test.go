package openspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditSpecs_ClassificationAndCounts(t *testing.T) {
	root := t.TempDir()

	cfgContent := `schema: spec-driven
canonical_capabilities:
  - openspec-governance
  - ctx-cli-and-home
`
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "openspec-governance"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "fix-legacy-bug"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "empty-cap"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	govSpec := `# Capability: openspec-governance

## Requirements

### Requirement: First requirement
The system SHALL work.

#### Scenario: First scenario
- **GIVEN** a
- **WHEN** b
- **THEN** c

#### Scenario: Second scenario
- **GIVEN** d
- **WHEN** e
- **THEN** f

` + "```markdown\n### Requirement: Fake inside fence\n#### Scenario: Fake scenario inside fence\n```" + `

### Requirement: Second requirement
The system MUST also work.

#### Scenario: Third scenario
- **GIVEN** x
- **WHEN** y
- **THEN** z
`
	if err := os.WriteFile(filepath.Join(root, "openspec", "specs", "openspec-governance", "spec.md"), []byte(govSpec), 0o644); err != nil {
		t.Fatal(err)
	}

	legacySpec := `# Capability: fix-legacy-bug

## Requirements

### Requirement: Legacy fix
The system SHALL fix bug.

#### Scenario: Bug fixed
- **GIVEN** bug
- **WHEN** fixed
- **THEN** ok
`
	if err := os.WriteFile(filepath.Join(root, "openspec", "specs", "fix-legacy-bug", "spec.md"), []byte(legacySpec), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := AuditSpecs(root)
	if err != nil {
		t.Fatalf("AuditSpecs: %v", err)
	}

	if report.CanonicalConfigured != 2 {
		t.Fatalf("expected CanonicalConfigured=2, got %d", report.CanonicalConfigured)
	}
	if report.Summary.Total != 3 || report.Summary.Canonical != 1 || report.Summary.NonCanonical != 2 {
		t.Fatalf("unexpected summary counts: %+v", report.Summary)
	}
	if report.Summary.TotalRequirements != 3 || report.Summary.TotalScenarios != 4 {
		t.Fatalf("unexpected req/scenario totals: %+v", report.Summary)
	}

	byCap := make(map[string]SpecAuditEntry, len(report.Entries))
	for _, e := range report.Entries {
		byCap[e.Capability] = e
	}

	gov := byCap["openspec-governance"]
	if gov.Classification != SpecAuditClassCanonical || !gov.HasSpecFile || gov.Requirements != 2 || gov.Scenarios != 3 {
		t.Fatalf("unexpected openspec-governance entry: %+v", gov)
	}

	legacy := byCap["fix-legacy-bug"]
	if legacy.Classification != SpecAuditClassNonCanonical || !legacy.HasSpecFile || legacy.Requirements != 1 || legacy.Scenarios != 1 {
		t.Fatalf("unexpected fix-legacy-bug entry: %+v", legacy)
	}

	empty := byCap["empty-cap"]
	if empty.Classification != SpecAuditClassNonCanonical || empty.HasSpecFile || empty.Requirements != 0 || empty.Scenarios != 0 {
		t.Fatalf("unexpected empty-cap entry: %+v", empty)
	}

	md := report.FormatMarkdown()
	for _, want := range []string{
		"# OpenSpec Specs Audit",
		"Total capabilities: 3 (canonical: 1, non_canonical: 2)",
		"`openspec-governance`: requirements=2, scenarios=3",
		"`fix-legacy-bug`: requirements=1, scenarios=1",
		"`empty-cap`: requirements=0, scenarios=0 (missing spec.md)",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}
}

func TestAuditSpecs_MissingSpecsDir(t *testing.T) {
	root := t.TempDir()
	report, err := AuditSpecs(root)
	if err != nil {
		t.Fatalf("AuditSpecs on empty dir: %v", err)
	}
	if report.Summary.Total != 0 || len(report.Entries) != 0 {
		t.Fatalf("expected empty report, got %+v", report)
	}
	if !strings.Contains(report.FormatMarkdown(), "No capability directories found") {
		t.Fatalf("expected empty notice in markdown, got:\n%s", report.FormatMarkdown())
	}
}

func TestAuditSpecs_IgnoresNestedFourBacktickFences(t *testing.T) {
	root := t.TempDir()
	capDir := filepath.Join(root, "openspec", "specs", "openspec-governance")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\ncanonical_capabilities:\n  - openspec-governance\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	spec := "\uFEFF```markdown\n" +
		"### Requirement: Fake BOM fenced requirement\n" +
		"#### Scenario: Fake BOM fenced scenario\n" +
		"```\n\n" +
		"# Capability: openspec-governance\n\n" +
		"## Requirements\n\n" +
		"```code```\n\n" +
		"### Requirement: Real requirement\n" +
		"The system SHALL count accurately.\n\n" +
		"#### Scenario: Real scenario\n" +
		"- **GIVEN** nested fences\n" +
		"- **WHEN** audited\n" +
		"- **THEN** inner fake headings are ignored\n\n" +
		"````markdown\n" +
		"```markdown\n" +
		"### Requirement: Fake nested requirement\n" +
		"#### Scenario: Fake nested scenario\n" +
		"```\n" +
		"````\n"
	if err := os.WriteFile(filepath.Join(capDir, "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := AuditSpecs(root)
	if err != nil {
		t.Fatalf("AuditSpecs: %v", err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(report.Entries))
	}
	got := report.Entries[0]
	if got.Requirements != 1 || got.Scenarios != 1 {
		t.Fatalf("got requirements=%d scenarios=%d, want 1 and 1", got.Requirements, got.Scenarios)
	}
}
