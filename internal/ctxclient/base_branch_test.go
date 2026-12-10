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
