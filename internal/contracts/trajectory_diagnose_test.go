package contracts

import "testing"

func TestDiagnoseTrajectoryEmpty(t *testing.T) {
	diag := DiagnoseTrajectory(nil)
	if len(diag.AntiPatterns) != 0 {
		t.Fatalf("expected no anti-patterns, got %+v", diag.AntiPatterns)
	}
	if diag.RootCauseEventID != "" || diag.RecoveredErrors != 0 || diag.UnresolvedErrors != 0 {
		t.Fatalf("expected zero error metrics, got %+v", diag)
	}
}

func TestDiagnoseTrajectorySearchLoop(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindSearch, Target: "foo", EffectLabel: EffectLabelOK},
		{EventID: "e2", ActionKind: ActionKindSearch, Target: "bar", EffectLabel: EffectLabelOK},
		{EventID: "e3", ActionKind: ActionKindSearch, Target: "baz", EffectLabel: EffectLabelOK},
		{EventID: "e4", ActionKind: ActionKindSearch, Target: "qux", EffectLabel: EffectLabelOK},
		{EventID: "e5", ActionKind: ActionKindEdit, Target: "a.go", EffectLabel: EffectLabelOK},
		{EventID: "e6", ActionKind: ActionKindTest, Target: "a.go", EffectLabel: EffectLabelOK},
	}

	diag := DiagnoseTrajectory(events)
	if len(diag.AntiPatterns) != 1 {
		t.Fatalf("expected 1 anti-pattern, got %+v", diag.AntiPatterns)
	}
	f := diag.AntiPatterns[0]
	if f.Kind != AntiPatternSearchLoop || f.Count != 4 || len(f.EventIDs) != 4 {
		t.Fatalf("unexpected finding: %+v", f)
	}
}

func TestDiagnoseTrajectoryThreeSearchesNoLoop(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindSearch, EffectLabel: EffectLabelOK},
		{EventID: "e2", ActionKind: ActionKindSearch, EffectLabel: EffectLabelOK},
		{EventID: "e3", ActionKind: ActionKindSearch, EffectLabel: EffectLabelOK},
		{EventID: "e4", ActionKind: ActionKindEdit, Target: "a.go", EffectLabel: EffectLabelOK},
		{EventID: "e5", ActionKind: ActionKindVerify, Target: "a.go", EffectLabel: EffectLabelOK},
	}

	diag := DiagnoseTrajectory(events)
	if len(diag.AntiPatterns) != 0 {
		t.Fatalf("expected no anti-patterns, got %+v", diag.AntiPatterns)
	}
}

func TestDiagnoseTrajectoryRereadChurnAndReset(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindRead, Target: "internal/contracts/contracts.go", EffectLabel: EffectLabelOK},
		{EventID: "e2", ActionKind: ActionKindRead, Target: "internal/contracts/contracts.go", EffectLabel: EffectLabelOK},
		{EventID: "e3", ActionKind: ActionKindRead, Target: "internal/contracts/contracts.go", EffectLabel: EffectLabelOK},
		// Target with 2 reads, edit, then 2 reads should NOT trigger reread_churn.
		{EventID: "e4", ActionKind: ActionKindRead, Target: "file.go", EffectLabel: EffectLabelOK},
		{EventID: "e5", ActionKind: ActionKindRead, Target: "file.go", EffectLabel: EffectLabelOK},
		{EventID: "e6", ActionKind: ActionKindEdit, Target: "file.go", EffectLabel: EffectLabelOK},
		{EventID: "e7", ActionKind: ActionKindRead, Target: "file.go", EffectLabel: EffectLabelOK},
		{EventID: "e8", ActionKind: ActionKindRead, Target: "file.go", EffectLabel: EffectLabelOK},
		{EventID: "e9", ActionKind: ActionKindTest, Target: "file.go", EffectLabel: EffectLabelOK},
	}

	diag := DiagnoseTrajectory(events)
	if len(diag.AntiPatterns) != 1 {
		t.Fatalf("expected 1 anti-pattern, got %+v", diag.AntiPatterns)
	}
	f := diag.AntiPatterns[0]
	if f.Kind != AntiPatternRereadChurn || f.Target != "internal/contracts/contracts.go" || f.Count != 3 {
		t.Fatalf("unexpected finding: %+v", f)
	}
}

func TestDiagnoseTrajectoryVerificationSkip(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindEdit, Target: "a.go", EffectLabel: EffectLabelOK},
		{EventID: "e2", ActionKind: ActionKindTest, Target: "a.go", EffectLabel: EffectLabelOK},
		{EventID: "e3", ActionKind: ActionKindEdit, Target: "b.go", EffectLabel: EffectLabelOK},
		{EventID: "e4", ActionKind: ActionKindRead, Target: "b.go", EffectLabel: EffectLabelOK},
	}

	diag := DiagnoseTrajectory(events)
	if len(diag.AntiPatterns) != 1 {
		t.Fatalf("expected 1 anti-pattern, got %+v", diag.AntiPatterns)
	}
	f := diag.AntiPatterns[0]
	if f.Kind != AntiPatternVerificationSkip || f.Target != "b.go" || len(f.EventIDs) != 1 || f.EventIDs[0] != "e3" {
		t.Fatalf("unexpected finding: %+v", f)
	}
}

func TestDiagnoseTrajectoryErrorLifecycleRecovered(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindTest, Target: "pkg/foo", EffectLabel: EffectLabelError, ErrorMessage: "test failed"},
		{EventID: "e2", ActionKind: ActionKindEdit, Target: "pkg/foo", EffectLabel: EffectLabelOK},
		{EventID: "e3", ActionKind: ActionKindTest, Target: "pkg/foo", EffectLabel: EffectLabelOK},
	}

	diag := DiagnoseTrajectory(events)
	if diag.RecoveredErrors != 1 || diag.UnresolvedErrors != 0 || diag.RootCauseEventID != "" {
		t.Fatalf("expected 1 recovered, 0 unresolved, empty root cause; got %+v", diag)
	}
}

func TestDiagnoseTrajectoryErrorLifecycleUnresolvedAndMixed(t *testing.T) {
	events := []TrajectoryEvent{
		{EventID: "e1", ActionKind: ActionKindTest, Target: "pkg/a", EffectLabel: EffectLabelError, ErrorMessage: "compile error"},
		{EventID: "e2", ActionKind: ActionKindTest, Target: "pkg/b", EffectLabel: EffectLabelError, ErrorMessage: "lint error"},
		{EventID: "e3", ActionKind: ActionKindVerify, Target: "pkg/a", EffectLabel: EffectLabelOK},
		{EventID: "e4", ActionKind: ActionKindTool, Target: "pkg/b", EffectLabel: EffectLabelError, ErrorMessage: "still failing"},
	}

	diag := DiagnoseTrajectory(events)
	if diag.RecoveredErrors != 1 {
		t.Fatalf("expected 1 recovered error, got %d", diag.RecoveredErrors)
	}
	if diag.UnresolvedErrors != 2 {
		t.Fatalf("expected 2 unresolved errors, got %d", diag.UnresolvedErrors)
	}
	if diag.RootCauseEventID != "e4" {
		t.Fatalf("expected root cause e4, got %q", diag.RootCauseEventID)
	}
}
