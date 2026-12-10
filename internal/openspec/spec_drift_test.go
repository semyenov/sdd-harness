package openspec

import (
	"math"
	"reflect"
	"testing"
)

func TestDetectSpecDrift_OrphanChanges(t *testing.T) {
	changed := []string{
		"./internal/openspec/spec_drift.go",
		"cmd/ctx/main.go",
		"internal/openspec/spec_drift_test.go",
		"internal/openspec/spec_drift.go", // duplicate
	}
	existing := []string{"openspec/specs/core/spec.md"}

	report := DetectSpecDrift(changed, existing)

	if report.Status != SpecDriftStatusOrphanChanges {
		t.Fatalf("expected status %q, got %q", SpecDriftStatusOrphanChanges, report.Status)
	}
	wantOrphans := []string{"cmd/ctx/main.go", "internal/openspec/spec_drift.go"}
	if !reflect.DeepEqual(report.OrphanCodeFiles, wantOrphans) {
		t.Fatalf("expected orphan files %v, got %v", wantOrphans, report.OrphanCodeFiles)
	}
	if report.ExistingSpecCount != 1 {
		t.Fatalf("expected ExistingSpecCount 1, got %d", report.ExistingSpecCount)
	}
}

func TestDetectSpecDrift_CleanWithCompanionChangeSpec(t *testing.T) {
	changed := []string{
		"internal/openspec/spec_drift.go",
		"openspec/changes/spec-drift-and-rework-telemetry/specs/spec-drift/spec.md",
	}

	report := DetectSpecDrift(changed, nil)

	if report.Status != SpecDriftStatusClean {
		t.Fatalf("expected status %q, got %q", SpecDriftStatusClean, report.Status)
	}
	if len(report.OrphanCodeFiles) != 0 {
		t.Fatalf("expected no orphan files, got %v", report.OrphanCodeFiles)
	}
	if len(report.ChangedSpecFiles) != 1 {
		t.Fatalf("expected 1 changed spec file, got %v", report.ChangedSpecFiles)
	}
}

func TestDetectSpecDrift_CleanWithCompanionMainSpec(t *testing.T) {
	changed := []string{
		"cmd/ctx-serve/main.go",
		"openspec/specs/control-plane/spec.md",
	}

	report := DetectSpecDrift(changed, []string{"openspec/specs/control-plane/spec.md"})

	if report.Status != SpecDriftStatusClean {
		t.Fatalf("expected status %q, got %q", SpecDriftStatusClean, report.Status)
	}
	if len(report.OrphanCodeFiles) != 0 {
		t.Fatalf("expected no orphan files, got %v", report.OrphanCodeFiles)
	}
}

func TestDetectSpecDrift_TestOnlyAndDocsAreClean(t *testing.T) {
	changed := []string{
		"internal/openspec/spec_drift_test.go",
		"cmd/ctx/main_test.go",
		"README.md",
		"",
	}

	report := DetectSpecDrift(changed, nil)

	if report.Status != SpecDriftStatusClean {
		t.Fatalf("expected status %q, got %q", SpecDriftStatusClean, report.Status)
	}
	if len(report.OrphanCodeFiles) != 0 {
		t.Fatalf("expected no orphan files, got %v", report.OrphanCodeFiles)
	}
}

func TestComputeShortTermChurn_ReworkAndHighChurnFiles(t *testing.T) {
	commits := [][]string{
		{"internal/b.go", "internal/a.go", "internal/a.go"}, // duplicate within same commit counts once
		{"internal/a.go", "internal/c.go"},
		{"./internal/a.go", "internal/b.go", "internal/d.go"},
	}

	report := ComputeShortTermChurn(commits)

	if report.TotalEdits != 7 {
		t.Fatalf("expected TotalEdits 7, got %d", report.TotalEdits)
	}
	if report.UniqueFiles != 4 {
		t.Fatalf("expected UniqueFiles 4, got %d", report.UniqueFiles)
	}
	if math.Abs(report.ReworkRatio-0.5) > 1e-9 {
		t.Fatalf("expected ReworkRatio 0.5, got %v", report.ReworkRatio)
	}
	wantHighChurn := []string{"internal/a.go", "internal/b.go"}
	if !reflect.DeepEqual(report.HighChurnFiles, wantHighChurn) {
		t.Fatalf("expected HighChurnFiles %v, got %v", wantHighChurn, report.HighChurnFiles)
	}
}

func TestComputeShortTermChurn_EmptyWindow(t *testing.T) {
	report := ComputeShortTermChurn(nil)

	if report.TotalEdits != 0 || report.UniqueFiles != 0 || report.ReworkRatio != 0 || len(report.HighChurnFiles) != 0 {
		t.Fatalf("expected zero ChurnReport, got %+v", report)
	}
}
