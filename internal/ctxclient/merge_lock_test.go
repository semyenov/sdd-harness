package ctxclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func runGitTestCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestAcquireRepoMergeLockAcrossWorktreesAndConcurrentFinish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	mainDir := filepath.Join(root, "repo")
	if err := os.MkdirAll(mainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, mainDir, "init", "-b", "main")
	runGitTestCmd(t, mainDir, "config", "user.name", "Test")
	runGitTestCmd(t, mainDir, "config", "user.email", "test@example.com")
	runGitTestCmd(t, mainDir, "config", "commit.gpgsign", "false")
	runGitTestCmd(t, mainDir, "config", "tag.gpgsign", "false")

	if err := os.WriteFile(filepath.Join(mainDir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mainDir, "openspec", "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, mainDir, "add", ".")
	runGitTestCmd(t, mainDir, "commit", "-m", "initial")

	wt1 := filepath.Join(root, "wt-1")
	wt2 := filepath.Join(root, "wt-2")
	runGitTestCmd(t, mainDir, "worktree", "add", "-b", "feat/wave-1", wt1, "main")
	runGitTestCmd(t, mainDir, "worktree", "add", "-b", "feat/wave-2", wt2, "main")

	// 1. Both linked worktrees resolve the exact same common git dir and lock path.
	commonMain, err := ResolveGitCommonDir(ctx, mainDir)
	if err != nil {
		t.Fatalf("ResolveGitCommonDir(main): %v", err)
	}
	commonWT1, err := ResolveGitCommonDir(ctx, wt1)
	if err != nil {
		t.Fatalf("ResolveGitCommonDir(wt1): %v", err)
	}
	commonWT2, err := ResolveGitCommonDir(ctx, wt2)
	if err != nil {
		t.Fatalf("ResolveGitCommonDir(wt2): %v", err)
	}
	if evalPath(commonMain) != evalPath(commonWT1) || evalPath(commonMain) != evalPath(commonWT2) {
		t.Fatalf("expected identical git common dir across worktrees: main=%s wt1=%s wt2=%s", commonMain, commonWT1, commonWT2)
	}

	// 2. Mutual exclusion & timeout check on AcquireRepoMergeLock.
	lockA, err := AcquireRepoMergeLock(ctx, wt1, "feat/wave-1", time.Second)
	if err != nil {
		t.Fatalf("AcquireRepoMergeLock(wt1): %v", err)
	}
	if _, err := AcquireRepoMergeLock(ctx, wt2, "feat/wave-2", 120*time.Millisecond); err == nil {
		t.Fatalf("expected timeout error when merge lock is held by another worktree")
	}

	// Concurrent serialization check: release lockA after 80ms while 3 contenders wait.
	var active atomic.Int32
	var maxConcurrent atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			lk, lErr := AcquireRepoMergeLock(ctx, wt2, "feat/wave-2", 3*time.Second)
			if lErr != nil {
				t.Errorf("contender %d failed to acquire lock: %v", idx, lErr)
				return
			}
			cur := active.Add(1)
			for {
				prev := maxConcurrent.Load()
				if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(35 * time.Millisecond)
			active.Add(-1)
			_ = lk.Release()
		}(i)
	}
	time.Sleep(80 * time.Millisecond)
	if err := lockA.Release(); err != nil {
		t.Fatalf("Release lockA: %v", err)
	}
	wg.Wait()
	if maxConcurrent.Load() != 1 {
		t.Fatalf("expected strict mutual exclusion (maxConcurrent=1), got %d", maxConcurrent.Load())
	}

	// 3. Concurrent git merges from two non-conflicting worktrees using AcquireRepoMergeLock both land cleanly on main.
	if err := os.WriteFile(filepath.Join(wt1, "file1.txt"), []byte("wave 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, wt1, "add", "file1.txt")
	runGitTestCmd(t, wt1, "commit", "-m", "feat: wave 1")

	if err := os.WriteFile(filepath.Join(wt2, "file2.txt"), []byte("wave 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, wt2, "add", "file2.txt")
	runGitTestCmd(t, wt2, "commit", "-m", "feat: wave 2")

	var mergeWG sync.WaitGroup
	errs := make(chan error, 2)
	for _, br := range []string{"feat/wave-1", "feat/wave-2"} {
		mergeWG.Add(1)
		go func(branch string) {
			defer mergeWG.Done()
			lk, err := AcquireRepoMergeLock(ctx, mainDir, branch, 5*time.Second)
			if err != nil {
				errs <- err
				return
			}
			defer func() { _ = lk.Release() }()
			if _, _, err := runGit(ctx, mainDir, "merge", "--no-edit", branch); err != nil {
				errs <- err
			}
		}(br)
	}
	mergeWG.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent serialized merge failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mainDir, "file1.txt")); err != nil {
		t.Fatalf("file1.txt missing on main after serialized merge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mainDir, "file2.txt")); err != nil {
		t.Fatalf("file2.txt missing on main after serialized merge: %v", err)
	}
}

func evalPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}
