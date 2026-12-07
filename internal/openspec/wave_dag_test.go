package openspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMinimalChange(t *testing.T, repoRoot, slug, proposal string) {
	t.Helper()
	changeDir := filepath.Join(repoRoot, "openspec", "changes", slug)
	specDir := filepath.Join(changeDir, "specs", "team-context-hub")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] 1. Task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := "# Capability: team-context-hub\n\n## ADDED Requirements\n\n### Requirement: Demo\nThe system SHALL work.\n\n#### Scenario: Works\n- **GIVEN** input\n- **WHEN** run\n- **THEN** ok\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWaveDAGValidationOverlapsAndCycles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "openspec", "changes", "archive", "2026-12-07-wave-zero"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// wave-a depends on archived wave-zero -> ready; owns internal/api/
	writeMinimalChange(t, root, "wave-a", `---
wave: 1
owned_paths:
  - internal/api/
depends_on:
  - wave-zero
---
# Proposal A
`)
	// wave-b independent of wave-a; owns internal/api/handoffs.go -> overlaps with wave-a!
	writeMinimalChange(t, root, "wave-b", `---
wave: 2
owned_paths: ["internal/api/handoffs.go"]
---
# Proposal B
`)
	// wave-c depends on wave-a -> blocked by wave-a, NOT flagged as parallel overlap even though it touches internal/api/
	writeMinimalChange(t, root, "wave-c", `---
wave: 3
owned_paths:
  - internal/api/server.go
depends_on:
  - wave-a
---
# Proposal C
`)
	// legacy change without frontmatter -> remains fully compatible.
	writeMinimalChange(t, root, "legacy-change", "# Legacy proposal without frontmatter\n")

	if issues := ValidateAllActive(root); len(issues) > 0 {
		t.Fatalf("expected valid DAG without cycles, got issues: %v", issues)
	}
	report, err := AnalyzeActiveWaves(root)
	if err != nil {
		t.Fatalf("AnalyzeActiveWaves: %v", err)
	}
	if len(report.Cycles) != 0 {
		t.Fatalf("expected 0 cycles, got %v", report.Cycles)
	}
	if len(report.PathOverlaps) != 1 {
		t.Fatalf("expected exactly 1 independent path overlap (wave-a <-> wave-b), got %+v", report.PathOverlaps)
	}
	ov := report.PathOverlaps[0]
	if ov.ChangeA != "wave-a" || ov.ChangeB != "wave-b" {
		t.Fatalf("unexpected overlap pair: %+v", ov)
	}
	byName := map[string]WaveNodeReport{}
	for _, n := range report.Waves {
		byName[n.Change] = n
	}
	if !byName["wave-a"].Ready {
		t.Fatalf("wave-a should be Ready (wave-zero is archived): %+v", byName["wave-a"])
	}
	if byName["wave-c"].Ready || len(byName["wave-c"].BlockedBy) != 1 || byName["wave-c"].BlockedBy[0] != "wave-a" {
		t.Fatalf("wave-c should be blocked by wave-a: %+v", byName["wave-c"])
	}

	// Add cyclic pair wave-x <-> wave-y and verify ValidateAllActive rejects it.
	writeMinimalChange(t, root, "wave-x", "---\ndepends_on: [wave-y]\n---\n# X\n")
	writeMinimalChange(t, root, "wave-y", "---\ndepends_on: [wave-x]\n---\n# Y\n")
	issues := ValidateAllActive(root)
	foundCycle := false
	for _, iss := range issues {
		if strings.Contains(iss.Message, "cyclic wave depends_on") {
			foundCycle = true
		}
	}
	if !foundCycle {
		t.Fatalf("expected cyclic wave depends_on error in ValidateAllActive, got %v", issues)
	}

	// Self-dependency and unsafe owned_paths rejected by ValidateChange.
	writeMinimalChange(t, root, "bad-wave", "---\nowned_paths: [\"../etc/passwd\"]\ndepends_on: [bad-wave]\n---\n# Bad\n")
	badIssues := ValidateChange(root, "bad-wave")
	if len(badIssues) < 2 {
		t.Fatalf("expected at least 2 validation issues for bad-wave, got %v", badIssues)
	}

	// Regression checks for glob intersection precision & YAML edge cases.
	if wavePathsOverlap("internal/api/*.go", "internal/api/templates/specs.html") {
		t.Fatalf("false positive: internal/api/*.go must NOT overlap internal/api/templates/specs.html")
	}
	if wavePathsOverlap("internal/api/*.go", "internal/api/foo.sql") {
		t.Fatalf("false positive: internal/api/*.go must NOT overlap internal/api/foo.sql")
	}
	if !wavePathsOverlap("internal/store/handoffs*.go", "internal/store/handoffs_*") {
		t.Fatalf("false negative: internal/store/handoffs*.go MUST overlap internal/store/handoffs_*")
	}
	if !wavePathsOverlap("a/foo*.go", "a/f*bar.go") {
		t.Fatalf("false negative: a/foo*.go MUST overlap a/f*bar.go")
	}
	metaBOM, hasBOM, err := ParseProposalWaveMetadata("\uFEFF---  \nwave: 2 # comment\nowned_paths: # inline comment\n  -\t\"internal/api/\" # trailing\ntags:\n  - ignored-item\n---\n# Title\n")
	if err != nil || !hasBOM || metaBOM.Wave != 2 || len(metaBOM.OwnedPaths) != 1 || metaBOM.OwnedPaths[0] != "internal/api/" {
		t.Fatalf("unexpected BOM/comment frontmatter parse: meta=%+v has=%v err=%v", metaBOM, hasBOM, err)
	}
}

func TestAnalyzeActiveWavesAcrossRootsDetectsCrossWorktreeOverlapsAndArchivedDeps(t *testing.T) {
	mainRoot := t.TempDir()
	wtA := t.TempDir()
	wtB := t.TempDir()

	// Архив в mainRoot удовлетворяет depends_on для волн в связанных worktree.
	if err := os.MkdirAll(filepath.Join(mainRoot, "openspec", "changes", "archive", "2026-12-07-base-wave"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeMinimalChange(t, wtA, "wave-a", "---\nwave: 1\nowned_paths:\n  - internal/api/task_mail.go\ndepends_on:\n  - base-wave\n---\n# Wave A\n")
	writeMinimalChange(t, wtB, "wave-b", "---\nwave: 1\nowned_paths:\n  - internal/api/task_mail.go\n---\n# Wave B\n")

	rep, err := AnalyzeActiveWavesAcrossRoots([]string{mainRoot, wtA, wtB})
	if err != nil {
		t.Fatalf("AnalyzeActiveWavesAcrossRoots: %v", err)
	}
	if len(rep.Waves) != 2 {
		t.Fatalf("expected 2 waves across roots, got %+v", rep.Waves)
	}
	for _, w := range rep.Waves {
		if !w.Ready || len(w.BlockedBy) != 0 || len(w.MissingDependencies) != 0 {
			t.Fatalf("expected wave %s ready (base-wave archived in main), got %+v", w.Change, w)
		}
	}
	if len(rep.PathOverlaps) != 1 || rep.PathOverlaps[0].PathA != "internal/api/task_mail.go" {
		t.Fatalf("expected cross-worktree PathOverlaps on internal/api/task_mail.go, got %+v", rep.PathOverlaps)
	}
}
