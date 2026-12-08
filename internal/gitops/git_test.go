package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
	} {
		if _, stderr, err := Run(ctx, dir, args...); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, stderr)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, true, nil, "init"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir
}

func TestGitOpsCoreAndMergeLock(t *testing.T) {
	dir := initTestRepo(t)
	ctx := context.Background()

	br, err := CurrentBranch(ctx, dir)
	if err != nil || br != "main" {
		t.Fatalf("CurrentBranch = %q, %v", br, err)
	}
	sha, err := HeadSHA(ctx, dir)
	if err != nil || len(sha) != 40 {
		t.Fatalf("HeadSHA = %q, %v", sha, err)
	}
	if got := FormatRefDisplay(sha); got != sha[:12] {
		t.Fatalf("FormatRefDisplay(sha) = %q, want %q", got, sha[:12])
	}
	if got := FormatRefDisplay("origin/main"); got != "origin/main" {
		t.Fatalf("FormatRefDisplay(ref) = %q", got)
	}
	if _, err := ValidateGitBaseRef(ctx, dir, "-bad"); err == nil {
		t.Fatal("expected error for leading dash ref")
	}
	if _, err := ValidateGitBaseRef(ctx, dir, "HEAD"); err != nil {
		t.Fatalf("ValidateGitBaseRef(HEAD): %v", err)
	}
	if !IsAncestor(ctx, dir, "HEAD", "HEAD") {
		t.Fatal("expected HEAD to be ancestor of HEAD")
	}

	lock, err := AcquireRepoMergeLock(ctx, dir, "main", 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireRepoMergeLock: %v", err)
	}
	if !strings.HasSuffix(lock.Path(), "sdd-merge.lock") {
		t.Fatalf("unexpected lock path %q", lock.Path())
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
}

func TestIsReadOnlyGitArgs(t *testing.T) {
	readOnlyCases := [][]string{
		{"status", "--porcelain=v1", "-z", "-uall"},
		{"diff", "--name-only", "-z"},
		{"-C", "/tmp/repo", "diff", "--name-only", "--diff-filter=U", "-z"},
		{"--literal-pathspecs", "diff", "--cached", "--", "README.md"},
		{"-c", "core.quotepath=false", "rev-parse", "HEAD"},
		{"rev-parse", "--abbrev-ref", "HEAD"},
		{"log", "-n", "5", "--oneline"},
		{"worktree", "list", "--porcelain"},
		{"merge-tree", "--write-tree", "--name-only", "-z", "main", "HEAD"},
		{"merge-base", "--is-ancestor", "HEAD", "HEAD"},
		{"show", "HEAD:README.md"},
		{"ls-files", "-z"},
		{"cat-file", "-t", "HEAD"},
		{"branch"},
		{"branch", "--show-current"},
		{"branch", "--list", "feat/*"},
		{"branch", "-a", "--format=%(refname:short)"},
		{"--no-optional-locks", "status"},
	}
	for _, args := range readOnlyCases {
		if !IsReadOnlyGitArgs(args) {
			t.Errorf("IsReadOnlyGitArgs(%v) = false, want true", args)
		}
	}

	mutatingCases := [][]string{
		{"add", "-A"},
		{"--literal-pathspecs", "add", "--", "README.md"},
		{"commit", "-m", "msg"},
		{"merge", "--no-commit", "--no-ff", "main"},
		{"checkout", "main"},
		{"worktree", "add", "-b", "feat/x", "/tmp/wt", "main"},
		{"worktree", "remove", "/tmp/wt"},
		{"worktree", "prune"},
		{"stash", "push"},
		{"branch", "-D", "feat/old"},
		{"branch", "-m", "a", "b"},
		{"branch", "--list", "-D", "foo"},
		{"branch", "new-branch"},
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"reset", "--hard", "HEAD"},
		{"-C", "/tmp/repo"},
		{"-c", "a=b"},
		{"--git-dir=/tmp/.git"},
		{"--", "status"},
		{},
	}
	for _, args := range mutatingCases {
		if IsReadOnlyGitArgs(args) {
			t.Errorf("IsReadOnlyGitArgs(%v) = true, want false", args)
		}
	}
}

func TestNewReadOnlyCommandAndPrepareCommand(t *testing.T) {
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	ctx := context.Background()

	checkEnvZero := func(t *testing.T, env []string) {
		t.Helper()
		count := 0
		for _, kv := range env {
			if strings.HasPrefix(kv, "GIT_OPTIONAL_LOCKS=") {
				count++
				if kv != "GIT_OPTIONAL_LOCKS=0" {
					t.Fatalf("unexpected env entry %q, want GIT_OPTIONAL_LOCKS=0", kv)
				}
			}
		}
		if count != 1 {
			t.Fatalf("GIT_OPTIONAL_LOCKS count = %d, want 1", count)
		}
	}

	// Порядок: --no-optional-locks идет первым до -C и субкоманды, cmd.Dir пустой при dir == "".
	cmd := NewReadOnlyCommand(ctx, "", "-C", "/tmp/repo", "diff", "--name-only")
	if len(cmd.Args) < 5 || cmd.Args[1] != "--no-optional-locks" || cmd.Args[2] != "-C" || cmd.Args[4] != "diff" {
		t.Fatalf("unexpected NewReadOnlyCommand Args = %v", cmd.Args)
	}
	if cmd.Dir != "" {
		t.Fatalf("expected empty cmd.Dir, got %q", cmd.Dir)
	}
	checkEnvZero(t, cmd.Env)

	// Без дублирования, если --no-optional-locks уже передан первым или после глобальных флагов (-C, --literal-pathspecs).
	dedup := NewReadOnlyCommand(ctx, "/tmp/repo", "--no-optional-locks", "status")
	if len(dedup.Args) != 3 || dedup.Args[1] != "--no-optional-locks" || dedup.Args[2] != "status" {
		t.Fatalf("unexpected dedup Args = %v", dedup.Args)
	}
	if dedup.Dir != "/tmp/repo" {
		t.Fatalf("expected cmd.Dir = /tmp/repo, got %q", dedup.Dir)
	}
	checkEnvZero(t, dedup.Env)

	dedupAfterC := NewReadOnlyCommand(ctx, "", "-C", "/tmp/repo", "--no-optional-locks", "status")
	wantAfterC := []string{"git", "--no-optional-locks", "-C", "/tmp/repo", "status"}
	if strings.Join(dedupAfterC.Args, "\x00") != strings.Join(wantAfterC, "\x00") {
		t.Fatalf("dedupAfterC Args = %v, want %v", dedupAfterC.Args, wantAfterC)
	}
	checkEnvZero(t, dedupAfterC.Env)

	dedupAfterLiteral := NewReadOnlyCommand(ctx, "/tmp/repo", "--literal-pathspecs", "--no-optional-locks", "diff")
	wantAfterLiteral := []string{"git", "--no-optional-locks", "--literal-pathspecs", "diff"}
	if strings.Join(dedupAfterLiteral.Args, "\x00") != strings.Join(wantAfterLiteral, "\x00") {
		t.Fatalf("dedupAfterLiteral Args = %v, want %v", dedupAfterLiteral.Args, wantAfterLiteral)
	}
	checkEnvZero(t, dedupAfterLiteral.Env)

	// PrepareCommand для read-only команды с --literal-pathspecs.
	roCmd := PrepareCommand(ctx, "/tmp/repo", "--literal-pathspecs", "diff", "--", "README.md")
	if len(roCmd.Args) < 4 || roCmd.Args[1] != "--no-optional-locks" || roCmd.Args[2] != "--literal-pathspecs" {
		t.Fatalf("unexpected read-only PrepareCommand Args = %v", roCmd.Args)
	}
	checkEnvZero(t, roCmd.Env)

	// PrepareCommand для мутирующих команд сохраняет штатную блокировку индекса.
	for _, mutArgs := range [][]string{
		{"add", "-A"},
		{"commit", "-m", "test"},
		{"merge", "--no-ff", "main"},
		{"checkout", "main"},
		{"worktree", "add", "/tmp/wt", "main"},
		{"worktree", "remove", "/tmp/wt"},
		{"stash"},
		{"branch", "-D", "feat/old"},
	} {
		mutCmd := PrepareCommand(ctx, "/tmp/repo", mutArgs...)
		for _, a := range mutCmd.Args {
			if a == "--no-optional-locks" {
				t.Fatalf("mutating cmd %v unexpectedly got --no-optional-locks: %v", mutArgs, mutCmd.Args)
			}
		}
		if len(mutCmd.Env) != 0 {
			t.Fatalf("mutating cmd %v unexpectedly overrode Env", mutArgs)
		}
	}
}

func TestReadOnlyGitOpsDoesNotCreateOrBlockOnIndexLock(t *testing.T) {
	dir := initTestRepo(t)
	ctx := context.Background()
	readme := filepath.Join(dir, "README.md")
	lockPath := filepath.Join(dir, ".git", "index.lock")

	// Сдвиг mtime без изменения содержимого заставляет обычный git status пытаться обновить stat-кэш.
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(readme, future, future); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	if _, err := Status(ctx, dir); err != nil {
		t.Fatalf("Status without lock: %v", err)
	}
	if _, err := Diff(ctx, dir, "README.md"); err != nil {
		t.Fatalf("Diff without lock: %v", err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected no .git/index.lock after read-only gitops calls, stat err=%v", err)
	}

	// При уже существующем .git/index.lock read-only операции продолжают работать и не трогают lock.
	const sentinel = "held-by-test"
	if err := os.WriteFile(lockPath, []byte(sentinel), 0o600); err != nil {
		t.Fatalf("write sentinel lock: %v", err)
	}
	future2 := future.Add(5 * time.Second)
	if err := os.Chtimes(readme, future2, future2); err != nil {
		t.Fatalf("Chtimes 2: %v", err)
	}
	if _, err := Status(ctx, dir); err != nil {
		t.Fatalf("Status with existing lock: %v", err)
	}
	if _, err := Diff(ctx, dir, "README.md"); err != nil {
		t.Fatalf("Diff with existing lock: %v", err)
	}
	got, err := os.ReadFile(lockPath)
	if err != nil || string(got) != sentinel {
		t.Fatalf("sentinel lock was modified: got=%q, err=%v", string(got), err)
	}
}
