package ctxclient_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func TestResolveActiveChangePriority(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "openspec", "changes", "add-bubbletea-tui")
	dirB := filepath.Join(root, "openspec", "changes", "next")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-1 * time.Minute)
	if err := os.Chtimes(dirA, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dirB, newTime, newTime); err != nil {
		t.Fatal(err)
	}

	changes := []ctxclient.OpenSpecChangeInfo{
		{Name: "add-bubbletea-tui", Dir: dirA},
		{Name: "next", Dir: dirB},
	}

	// 1. SpecSlug takes highest priority.
	got := ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"feat/next",
		&harness.SessionBinding{SpecSlug: "add-bubbletea-tui"},
		changes,
	)
	if got == nil || got.Name != "add-bubbletea-tui" {
		t.Fatalf("expected SpecSlug match add-bubbletea-tui, got %+v", got)
	}

	// 2. Branch/worktree name resolves when SpecSlug is empty (must not fall back alphabetically).
	got = ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"feat/next",
		&harness.SessionBinding{SpecSlug: ""},
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected branch/worktree match next, got %+v", got)
	}

	// 3. Worktree directory basename matches even if branch is detached.
	got = ctxclient.ResolveActiveChange(
		"/repo/.worktrees/feat-next",
		"HEAD",
		nil,
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected worktree dir match next, got %+v", got)
	}

	// 4. Fallback picks most recently modified change when neither SpecSlug nor branch matches.
	got = ctxclient.ResolveActiveChange(
		"/repo",
		"main",
		nil,
		changes,
	)
	if got == nil || got.Name != "next" {
		t.Fatalf("expected mtime fallback next, got %+v", got)
	}
}

func TestComputeNextStepAllBranches(t *testing.T) {
	// Prepare a scaffolded placeholder change and an authored change.
	repo := t.TempDir()
	scaffoldDir, err := ctxclient.ScaffoldOpenSpecChange(repo, "alpha", "alpha", "Alpha Feature", "Test scaffold")
	if err != nil {
		t.Fatal(err)
	}
	authoredDir, err := ctxclient.ScaffoldOpenSpecChange(repo, "beta", "beta", "Beta Feature", "Real change")
	if err != nil {
		t.Fatal(err)
	}
	// Replace scaffold boilerplate in beta/design.md so it counts as authored.
	if err := os.WriteFile(filepath.Join(authoredDir, "design.md"), []byte("# Design: Beta\n\nCustom architecture.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	scaffoldChange := ctxclient.OpenSpecChangeInfo{Name: "alpha", Dir: scaffoldDir, TotalTasks: 2, DoneTasks: 0}
	authoredChange := ctxclient.OpenSpecChangeInfo{Name: "beta", Dir: authoredDir, TotalTasks: 2, DoneTasks: 0}
	invalidChange := ctxclient.OpenSpecChangeInfo{
		Name:   "broken",
		Dir:    authoredDir,
		Issues: []openspec.Issue{{Path: "proposal.md", Message: "missing ## Why"}},
	}

	// 1. Drift always wins.
	step := ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecDrifted: true},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	if step.ID != ctxclient.NextStepSyncDrift {
		t.Fatalf("expected sync_drift, got %+v", step)
	}

	// 2. No active change -> start_feature.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec},
	})
	if step.ID != ctxclient.NextStepStartFeature {
		t.Fatalf("expected start_feature, got %+v", step)
	}

	// 3. Invalid change -> fix_spec.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec},
		Changes: []ctxclient.OpenSpecChangeInfo{invalidChange},
	})
	if step.ID != ctxclient.NextStepFixSpec {
		t.Fatalf("expected fix_spec, got %+v", step)
	}

	// 4. Untouched scaffold in spec phase -> write_spec.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec, SpecSlug: "alpha"},
		Changes: []ctxclient.OpenSpecChangeInfo{scaffoldChange},
	})
	if step.ID != ctxclient.NextStepWriteSpec {
		t.Fatalf("expected write_spec, got %+v", step)
	}

	// 5. Authored valid spec in spec phase -> advance_implement.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseSpec, SpecSlug: "beta"},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	if step.ID != ctxclient.NextStepAdvanceImpl {
		t.Fatalf("expected advance_implement, got %+v", step)
	}

	// 6. Implement phase with incomplete tasks -> launch_agent.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session: &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes: []ctxclient.OpenSpecChangeInfo{authoredChange},
	})
	if step.ID != ctxclient.NextStepLaunchAgent {
		t.Fatalf("expected launch_agent, got %+v", step)
	}

	// 7. All tasks done, checks not passed -> run_checks.
	doneChange := authoredChange
	doneChange.DoneTasks = 2
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		GitFiles:     []ctxclient.GitFileStatus{{Code: " M", Path: "main.go"}},
		ChecksPassed: false,
	})
	if step.ID != ctxclient.NextStepRunChecks {
		t.Fatalf("expected run_checks, got %+v", step)
	}

	// 8. Checks passed with dirty git tree -> commit_changes.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		GitFiles:     []ctxclient.GitFileStatus{{Code: " M", Path: "main.go"}},
		ChecksPassed: true,
	})
	if step.ID != ctxclient.NextStepCommitChanges {
		t.Fatalf("expected commit_changes, got %+v", step)
	}

	// 9. Checks passed and git tree clean -> archive_change.
	step = ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		Session:      &harness.SessionBinding{Phase: contracts.PhaseImplement, SpecSlug: "beta"},
		Changes:      []ctxclient.OpenSpecChangeInfo{doneChange},
		ChecksPassed: true,
	})
	if step.ID != ctxclient.NextStepArchiveChange {
		t.Fatalf("expected archive_change, got %+v", step)
	}
}

func TestStartFeatureCreatesWorktreeAndValidOpenSpec(t *testing.T) {
	ctx := context.Background()
	repoDir := initTempGitRepo(t)
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reject path traversal / invalid names.
	if _, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "../escape",
	}); err == nil {
		t.Fatalf("expected error for path-traversal feature name")
	}

	res, err := ctxclient.StartFeature(ctx, nil, ctxclient.StartFeatureOptions{
		Repo: repoDir,
		Name: "Simplify UX",
		Why:  "Reduce workflow friction",
	})
	if err != nil {
		t.Fatalf("StartFeature failed: %v", err)
	}

	if res.Slug != "simplify-ux" || res.Branch != "feat/simplify-ux" {
		t.Fatalf("unexpected slug/branch: %+v", res)
	}
	expectedSuffix := filepath.Join(".worktrees", "feat-simplify-ux")
	if filepath.Base(filepath.Dir(res.WorktreeDir)) != ".worktrees" || filepath.Base(res.WorktreeDir) != "feat-simplify-ux" {
		t.Fatalf("expected worktree ending in %s, got %s", expectedSuffix, res.WorktreeDir)
	}

	sess, err := ctxclient.LoadSessionBinding(res.WorktreeDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if sess.Phase != contracts.PhaseSpec || sess.SpecSlug != "simplify-ux" {
		t.Fatalf("expected phase=spec and spec_slug=simplify-ux, got %+v", sess)
	}

	for _, rel := range []string{
		"openspec/changes/simplify-ux/proposal.md",
		"openspec/changes/simplify-ux/design.md",
		"openspec/changes/simplify-ux/tasks.md",
		"openspec/changes/simplify-ux/specs/simplify-ux/spec.md",
	} {
		if _, err := os.Stat(filepath.Join(res.WorktreeDir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %s: %v", rel, err)
		}
	}

	if issues := openspec.ValidateChange(res.WorktreeDir, "simplify-ux"); len(issues) > 0 {
		t.Fatalf("scaffolded change failed validation: %v", issues)
	}

	// InspectNextStep inside the new worktree recommends write_spec right after start.
	step, active, err := ctxclient.InspectNextStep(ctx, res.WorktreeDir, false)
	if err != nil {
		t.Fatalf("InspectNextStep: %v", err)
	}
	if active == nil || active.Name != "simplify-ux" {
		t.Fatalf("expected active change simplify-ux, got %+v", active)
	}
	if step.ID != ctxclient.NextStepWriteSpec {
		t.Fatalf("expected write_spec right after StartFeature, got %+v", step)
	}
}
