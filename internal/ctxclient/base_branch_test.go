package ctxclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestRepoWithBranch(t *testing.T, initialBranch string) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	runG := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runG("init", "-b", initialBranch)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runG("add", ".")
	runG("commit", "-m", "initial commit")
	return dir
}

func TestResolveBaseBranchDevelopAutoDetect(t *testing.T) {
	ctx := context.Background()
	dir := initTestRepoWithBranch(t, "develop")

	got, err := ResolveBaseBranch(ctx, dir, "")
	if err != nil {
		t.Fatalf("ResolveBaseBranch: %v", err)
	}
	if got != "develop" {
		t.Fatalf("got %q, want develop", got)
	}
}

func TestResolveBaseBranchConfigPriorityAndError(t *testing.T) {
	ctx := context.Background()
	dir := initTestRepoWithBranch(t, "main")

	if _, _, err := runGit(ctx, dir, "branch", "develop"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, dir, "branch", "release/v2"); err != nil {
		t.Fatal(err)
	}

	cfgDir := filepath.Join(dir, "openspec")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("schema: spec-driven\nbase_branch: release/v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveBaseBranch(ctx, dir, "")
	if err != nil {
		t.Fatalf("ResolveBaseBranch config priority: %v", err)
	}
	if got != "release/v2" {
		t.Fatalf("got %q, want release/v2", got)
	}

	// Nonexistent base_branch in config.yaml must fail fast without silent fallback.
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("schema: spec-driven\nbase_branch: nonexistent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = ResolveBaseBranch(ctx, dir, "")
	if err == nil || !strings.Contains(err.Error(), "nonexistent") {
		t.Fatalf("expected error mentioning nonexistent, got: %v", err)
	}
}

func TestMergeSyncAndCleanReviewDiffWithDevelopBase(t *testing.T) {
	ctx := context.Background()
	dir := initTestRepoWithBranch(t, "develop")

	// MergeSyncWorktree directly on develop must be rejected.
	if _, err := MergeSyncWorktree(ctx, MergeSyncOptions{WorktreeDir: dir}); err == nil {
		t.Fatalf("expected MergeSyncWorktree to fail when run on base branch develop")
	}

	// Create a linked feature worktree from develop.
	wtDir := filepath.Join(t.TempDir(), "wt-feat")
	if _, stderr, err := runGit(ctx, dir, "worktree", "add", "-b", "feat/test-branch", wtDir, "develop"); err != nil {
		t.Fatalf("worktree add: %v: %s", err, stderr)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "feature.txt"), []byte("hello develop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wtDir, "add", "feature.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wtDir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "add feature"); err != nil {
		t.Fatal(err)
	}

	baseRef, err := resolveMergeSyncBaseRef(ctx, wtDir, "")
	if err != nil {
		t.Fatalf("resolveMergeSyncBaseRef: %v", err)
	}
	if baseRef != "develop" {
		t.Fatalf("got baseRef=%q, want develop", baseRef)
	}

	diff, err := CleanReviewDiff(ctx, wtDir, "")
	if err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	if !strings.Contains(diff, "hello develop") {
		t.Fatalf("expected diff to contain feature.txt change, got:\n%s", diff)
	}
}

func TestPreflightFinishMergeTargetResolveBaseBranch(t *testing.T) {
	ctx := context.Background()

	// 1. Repository with base branch develop (no main/master).
	devRepo := initTestRepoWithBranch(t, "develop")
	wtDev := filepath.Join(t.TempDir(), "wt-dev-feat")
	if _, stderr, err := runGit(ctx, devRepo, "worktree", "add", "-b", "feat/demo", wtDev, "develop"); err != nil {
		t.Fatalf("worktree add: %v: %s", err, stderr)
	}
	target, err := preflightFinishMergeTarget(ctx, wtDev, "")
	if err != nil {
		t.Fatalf("preflightFinishMergeTarget on develop: %v", err)
	}
	if target.mainBranch != "develop" {
		t.Fatalf("got mainBranch=%q, want develop", target.mainBranch)
	}

	// Negative: main worktree on unrelated feature branch must be rejected.
	if _, stderr, err := runGit(ctx, devRepo, "checkout", "-b", "feat/other"); err != nil {
		t.Fatalf("checkout feat/other: %v: %s", err, stderr)
	}
	if _, err := preflightFinishMergeTarget(ctx, wtDev, ""); err == nil {
		t.Fatalf("expected preflightFinishMergeTarget to fail when main worktree is on feat/other")
	}

	// 2. Repository with custom openspec/config.yaml base_branch: release/v2.
	relRepo := initTestRepoWithBranch(t, "release/v2")
	cfgDir := filepath.Join(relRepo, "openspec")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("schema: spec-driven\nbase_branch: release/v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, relRepo, "add", "openspec/config.yaml"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, relRepo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "add config"); err != nil {
		t.Fatal(err)
	}
	wtRel := filepath.Join(t.TempDir(), "wt-rel-feat")
	if _, stderr, err := runGit(ctx, relRepo, "worktree", "add", "-b", "feat/rel-demo", wtRel, "release/v2"); err != nil {
		t.Fatalf("worktree add release/v2: %v: %s", err, stderr)
	}
	relTarget, err := preflightFinishMergeTarget(ctx, wtRel, "")
	if err != nil {
		t.Fatalf("preflightFinishMergeTarget on release/v2: %v", err)
	}
	if relTarget.mainBranch != "release/v2" {
		t.Fatalf("got mainBranch=%q, want release/v2", relTarget.mainBranch)
	}
}

func TestWasArchivedInCurrentWorktreeOrBranchDevelopBase(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepoWithBranch(t, "develop")

	// Add a historical archive directly on develop.
	histDir := filepath.Join(repo, "openspec", "changes", "archive", "2026-01-01-old-change")
	if err := os.MkdirAll(histDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(histDir, "proposal.md"), []byte("# old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "historical archive"); err != nil {
		t.Fatal(err)
	}

	// Create feature worktree from develop and commit its own archive.
	wt := filepath.Join(t.TempDir(), "wt-archive")
	if _, stderr, err := runGit(ctx, repo, "worktree", "add", "-b", "feat/demo", wt, "develop"); err != nil {
		t.Fatalf("worktree add: %v: %s", err, stderr)
	}
	demoDir := filepath.Join(wt, "openspec", "changes", "archive", "2026-12-11-demo")
	if err := os.MkdirAll(demoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(demoDir, "proposal.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "archive demo"); err != nil {
		t.Fatal(err)
	}

	if !wasArchivedInCurrentWorktreeOrBranch(ctx, wt, "demo", nil, "feat/demo") {
		t.Fatalf("expected wasArchivedInCurrentWorktreeOrBranch to return true for demo archived on develop base")
	}
	if wasArchivedInCurrentWorktreeOrBranch(ctx, wt, "old-change", nil, "feat/demo") {
		t.Fatalf("expected wasArchivedInCurrentWorktreeOrBranch to return false for historical archive from develop")
	}
}

func TestBuildReviewDiffReportDevelopBase(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepoWithBranch(t, "develop")
	baseSHA, err := GitHeadSHA(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}

	wt := filepath.Join(t.TempDir(), "wt-diff")
	if _, stderr, err := runGit(ctx, repo, "worktree", "add", "-b", "feat/demo", wt, "develop"); err != nil {
		t.Fatalf("worktree add: %v: %s", err, stderr)
	}
	if err := os.WriteFile(filepath.Join(wt, "feature.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "add", "feature.go"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "add feature.go"); err != nil {
		t.Fatal(err)
	}

	rep, err := BuildReviewDiffReport(ctx, wt, "")
	if err != nil {
		t.Fatalf("BuildReviewDiffReport: %v", err)
	}
	if rep.BaseRef != baseSHA {
		t.Fatalf("got BaseRef=%q, want develop merge-base %q (must not fall back to HEAD)", rep.BaseRef, baseSHA)
	}
	found := false
	for _, f := range rep.Files {
		if f.Path == "feature.go" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected feature.go in report.Files, got %+v", rep.Files)
	}
}

func TestBriefAndDetectBaseBranchDevelopAndCustomConfig(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepoWithBranch(t, "develop")
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "add", "shared.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "add shared"); err != nil {
		t.Fatal(err)
	}

	wt := filepath.Join(t.TempDir(), "wt-conflict")
	if _, stderr, err := runGit(ctx, repo, "worktree", "add", "-b", "feat/conflict", wt, "develop"); err != nil {
		t.Fatalf("worktree add: %v: %s", err, stderr)
	}
	// Advance develop on shared.txt and make conflicting change on feat/conflict.
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("develop-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "add", "shared.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "develop edit"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "shared.txt"), []byte("feat-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "add", "shared.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runGit(ctx, wt, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "feat edit"); err != nil {
		t.Fatal(err)
	}

	if got := detectBaseBranch(ctx, repo); got != "develop" {
		t.Fatalf("detectBaseBranch: got %q, want develop", got)
	}

	// Brief from feature worktree detects conflict against develop.
	featBrief, err := BuildBrief(ctx, nil, wt)
	if err != nil {
		t.Fatalf("BuildBrief(wt): %v", err)
	}
	sawDevelopConflict := false
	for _, c := range featBrief.Conflicts {
		if c.TargetBranch == "develop" {
			sawDevelopConflict = true
			break
		}
	}
	if !sawDevelopConflict {
		t.Fatalf("expected conflict against develop in featBrief.Conflicts, got %+v", featBrief.Conflicts)
	}

	// Brief from main develop worktree populates TouchedFiles for feat/conflict.
	mainBrief, err := BuildBrief(ctx, nil, repo)
	if err != nil {
		t.Fatalf("BuildBrief(repo): %v", err)
	}
	sawTouched := false
	for _, lw := range mainBrief.LinkedWorktrees {
		if lw.Branch == "feat/conflict" {
			for _, f := range lw.TouchedFiles {
				if f == "shared.txt" {
					sawTouched = true
				}
			}
		}
	}
	if !sawTouched {
		t.Fatalf("expected shared.txt in LinkedWorktrees TouchedFiles, got %+v", mainBrief.LinkedWorktrees)
	}

	// Custom openspec/config.yaml base_branch takes priority in detectBaseBranch.
	if _, _, err := runGit(ctx, repo, "branch", "release/v3"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\nbase_branch: release/v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectBaseBranch(ctx, repo); got != "release/v3" {
		t.Fatalf("detectBaseBranch with custom base_branch: got %q, want release/v3", got)
	}
}
