package openspec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateTaskRegistryFromSpecs_Deterministic(t *testing.T) {
	changeDir := filepath.Join(t.TempDir(), "my-feature-change")
	capADir := filepath.Join(changeDir, "specs", "alpha")
	capBDir := filepath.Join(changeDir, "specs", "beta")
	if err := os.MkdirAll(capADir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(capBDir, 0o755); err != nil {
		t.Fatal(err)
	}

	specA := `## ADDED Requirements

### Requirement: Alpha flow
The system SHALL support alpha.

#### Scenario: First alpha scenario
- **GIVEN** a precondition
- **WHEN** an action occurs
- **THEN** it succeeds

#### Scenario: First alpha scenario
- **GIVEN** a duplicate title
- **WHEN** parsed
- **THEN** it gets a disambiguated ID
`
	specB := `## ADDED Requirements

### Requirement: Beta flow
The system SHALL support beta.

#### Scenario: Beta happy path!
- **GIVEN** beta input
- **WHEN** processed
- **THEN** beta output is produced
`
	if err := os.WriteFile(filepath.Join(capADir, "spec.md"), []byte(specA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(capBDir, "spec.md"), []byte(specB), 0o644); err != nil {
		t.Fatal(err)
	}

	reg1, err := GenerateTaskRegistryFromSpecs(changeDir)
	if err != nil {
		t.Fatalf("GenerateTaskRegistryFromSpecs first call failed: %v", err)
	}
	reg2, err := GenerateTaskRegistryFromSpecs(changeDir)
	if err != nil {
		t.Fatalf("GenerateTaskRegistryFromSpecs second call failed: %v", err)
	}

	if reg1.ChangeSlug != "my-feature-change" {
		t.Fatalf("ChangeSlug = %q, want %q", reg1.ChangeSlug, "my-feature-change")
	}
	if reg1.SpecSHA256 == "" || reg1.SpecSHA256 != reg2.SpecSHA256 {
		t.Fatalf("SpecSHA256 not deterministic: %q vs %q", reg1.SpecSHA256, reg2.SpecSHA256)
	}
	if len(reg1.Scenarios) != 3 {
		t.Fatalf("len(Scenarios) = %d, want 3", len(reg1.Scenarios))
	}

	wantIDs := []string{
		"alpha/first-alpha-scenario",
		"alpha/first-alpha-scenario-2",
		"beta/beta-happy-path",
	}
	for i, wantID := range wantIDs {
		sc := reg1.Scenarios[i]
		if sc.ID != wantID {
			t.Errorf("Scenarios[%d].ID = %q, want %q", i, sc.ID, wantID)
		}
		if sc.Status != ScenarioStatusPending {
			t.Errorf("Scenarios[%d].Status = %q, want %q", i, sc.Status, ScenarioStatusPending)
		}
	}

	// Verify tasks.json was written on disk and matches.
	raw, err := os.ReadFile(filepath.Join(changeDir, TasksRegistryFileName))
	if err != nil {
		t.Fatalf("read tasks.json: %v", err)
	}
	var onDisk TaskRegistry
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal tasks.json: %v", err)
	}
	if onDisk.SpecSHA256 != reg1.SpecSHA256 || len(onDisk.Scenarios) != 3 {
		t.Fatalf("tasks.json on disk mismatch: %+v", onDisk)
	}
}

func TestGenerateTaskRegistryFromSpecs_NoSpecsError(t *testing.T) {
	changeDir := filepath.Join(t.TempDir(), "empty-change")
	if err := os.MkdirAll(filepath.Join(changeDir, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateTaskRegistryFromSpecs(changeDir); err == nil {
		t.Fatal("expected error when no capability spec.md files exist, got nil")
	}
}

func TestRecordScenarioVerification_UpdatesTasksAndAppendsProgress(t *testing.T) {
	changeDir := filepath.Join(t.TempDir(), "verify-change")
	capDir := filepath.Join(changeDir, "specs", "tasks-registry")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `## ADDED Requirements

### Requirement: Verification tracking
The system SHALL track verifications.

#### Scenario: Track status transition
- **GIVEN** a pending scenario
- **WHEN** verified
- **THEN** status updates
`
	if err := os.WriteFile(filepath.Join(capDir, "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, err := GenerateTaskRegistryFromSpecs(changeDir)
	if err != nil {
		t.Fatalf("GenerateTaskRegistryFromSpecs: %v", err)
	}
	scenarioID := reg.Scenarios[0].ID

	// 1. Failing verification
	if err := RecordScenarioVerification(changeDir, scenarioID, false, "sha256:fail1", "worker-1", "sess-1"); err != nil {
		t.Fatalf("RecordScenarioVerification (fail): %v", err)
	}
	// 2. Passing verification
	if err := RecordScenarioVerification(changeDir, scenarioID, true, "sha256:pass2", "worker-2", "sess-2"); err != nil {
		t.Fatalf("RecordScenarioVerification (pass): %v", err)
	}

	rawTasks, err := os.ReadFile(filepath.Join(changeDir, TasksRegistryFileName))
	if err != nil {
		t.Fatalf("read tasks.json: %v", err)
	}
	var updated TaskRegistry
	if err := json.Unmarshal(rawTasks, &updated); err != nil {
		t.Fatalf("unmarshal tasks.json: %v", err)
	}
	sc := updated.Scenarios[0]
	if sc.Status != ScenarioStatusPassing {
		t.Fatalf("Status = %q, want %q", sc.Status, ScenarioStatusPassing)
	}
	if sc.EvidenceHash != "sha256:pass2" {
		t.Fatalf("EvidenceHash = %q, want %q", sc.EvidenceHash, "sha256:pass2")
	}
	if sc.LastVerifiedAt == "" {
		t.Fatal("LastVerifiedAt is empty")
	}

	rawProgress, err := os.ReadFile(filepath.Join(changeDir, ProgressLogFileName))
	if err != nil {
		t.Fatalf("read progress.jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawProgress)), "\n")
	if len(lines) != 2 {
		t.Fatalf("len(progress lines) = %d, want 2", len(lines))
	}

	var e1, e2 ProgressEntry
	if err := json.Unmarshal([]byte(lines[0]), &e1); err != nil {
		t.Fatalf("unmarshal progress line 1: %v", err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &e2); err != nil {
		t.Fatalf("unmarshal progress line 2: %v", err)
	}

	if e1.FromStatus != ScenarioStatusPending || e1.ToStatus != ScenarioStatusFailing || e1.Actor != "worker-1" || e1.SessionID != "sess-1" {
		t.Fatalf("unexpected first progress entry: %+v", e1)
	}
	if e2.FromStatus != ScenarioStatusFailing || e2.ToStatus != ScenarioStatusPassing || e2.Actor != "worker-2" || e2.SessionID != "sess-2" {
		t.Fatalf("unexpected second progress entry: %+v", e2)
	}
}

func TestRecordScenarioVerification_UnknownScenario(t *testing.T) {
	changeDir := filepath.Join(t.TempDir(), "unknown-change")
	capDir := filepath.Join(changeDir, "specs", "tasks-registry")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `## ADDED Requirements

### Requirement: Only one scenario
The system SHALL exist.

#### Scenario: Known scenario
- **GIVEN** a spec
- **WHEN** loaded
- **THEN** ok
`
	if err := os.WriteFile(filepath.Join(capDir, "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateTaskRegistryFromSpecs(changeDir); err != nil {
		t.Fatalf("GenerateTaskRegistryFromSpecs: %v", err)
	}

	err := RecordScenarioVerification(changeDir, "tasks-registry/does-not-exist", true, "sha256:abc", "actor", "sess")
	if err == nil {
		t.Fatal("expected error for unknown scenarioID, got nil")
	}
	if _, statErr := os.Stat(filepath.Join(changeDir, ProgressLogFileName)); !os.IsNotExist(statErr) {
		t.Fatalf("expected progress.jsonl not to be created on error, statErr=%v", statErr)
	}
}

func TestGenerateTaskRegistryFromSpecs_IgnoresFencedScenarios(t *testing.T) {
	changeDir := filepath.Join(t.TempDir(), "fenced-change")
	capDir := filepath.Join(changeDir, "specs", "openspec-governance")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spec := "\uFEFF```markdown\n" +
		"#### Scenario: Fake BOM fenced scenario\n" +
		"```\n\n" +
		"# Capability: openspec-governance\n\n" +
		"## ADDED Requirements\n\n" +
		"```code```\n\n" +
		"### Requirement: Fence parity\n" +
		"The system SHALL ignore fenced scenarios.\n\n" +
		"#### Scenario: Real scenario\n" +
		"- **GIVEN** a spec\n" +
		"- **WHEN** parsed\n" +
		"- **THEN** only real scenarios are extracted\n\n" +
		"```markdown\n" +
		"#### Scenario: Fake scenario in 3-backtick fence\n" +
		"```\n\n" +
		"~~~markdown\n" +
		"#### Scenario: Fake scenario in tilde fence\n" +
		"~~~\n\n" +
		"````markdown\n" +
		"```markdown\n" +
		"#### Scenario: Fake scenario in nested 4-backtick fence\n" +
		"```\n" +
		"````\n"
	if err := os.WriteFile(filepath.Join(capDir, "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, err := GenerateTaskRegistryFromSpecs(changeDir)
	if err != nil {
		t.Fatalf("GenerateTaskRegistryFromSpecs: %v", err)
	}
	if len(reg.Scenarios) != 1 || reg.Scenarios[0].Title != "Real scenario" {
		t.Fatalf("Scenarios = %+v, want single 'Real scenario'", reg.Scenarios)
	}
}
