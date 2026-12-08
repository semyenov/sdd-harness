package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

func runGitSetup(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v (%s)", args, err, string(out))
	}
}

func TestHarnessReadOnlyGitHelpersDoNotCreateOrBlockOnIndexLock(t *testing.T) {
	repo := t.TempDir()
	runGitSetup(t, repo, "init", "-b", "main")
	runGitSetup(t, repo, "config", "user.name", "Test")
	runGitSetup(t, repo, "config", "user.email", "test@example.com")

	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitSetup(t, repo, "add", "README.md")
	runGitSetup(t, repo, "commit", "-m", "init")

	lockPath := filepath.Join(repo, ".git", "index.lock")
	ctx := context.Background()

	// Сдвиг mtime провоцирует попытку обновления stat-кэша индекса в обычном git status.
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(readme, future, future); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	snap, err := InspectGit(ctx, repo)
	if err != nil {
		t.Fatalf("InspectGit: %v", err)
	}
	if snap.Branch != "main" {
		t.Fatalf("InspectGit branch = %q, want main", snap.Branch)
	}
	_ = InspectLinkedWorktrees(ctx, repo, 4)
	if _, _, ok := scanWorktreeDirtyHashes(ctx, repo); !ok {
		t.Fatal("scanWorktreeDirtyHashes returned ok=false")
	}
	if _, ok := scanWorktreeTouchedFiles(ctx, repo); !ok {
		t.Fatal("scanWorktreeTouchedFiles returned ok=false")
	}
	_ = listGitUnmergedPaths(repo)

	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected no .git/index.lock after harness read-only calls, stat err=%v", err)
	}

	// При наличии чужого .git/index.lock все read-only хелперы harnessd успешно выполняются
	// и не перезаписывают существующий файл блокировки.
	const sentinel = "held-by-test"
	if err := os.WriteFile(lockPath, []byte(sentinel), 0o600); err != nil {
		t.Fatalf("write sentinel lock: %v", err)
	}
	future2 := future.Add(5 * time.Second)
	if err := os.Chtimes(readme, future2, future2); err != nil {
		t.Fatalf("Chtimes 2: %v", err)
	}

	snap2, err := InspectGit(ctx, repo)
	if err != nil {
		t.Fatalf("InspectGit with existing lock: %v", err)
	}
	if snap2.Branch != "main" {
		t.Fatalf("InspectGit with lock branch = %q, want main", snap2.Branch)
	}
	_ = InspectLinkedWorktrees(ctx, repo, 4)
	if _, _, ok := scanWorktreeDirtyHashes(ctx, repo); !ok {
		t.Fatal("scanWorktreeDirtyHashes with lock returned ok=false")
	}
	if _, ok := scanWorktreeTouchedFiles(ctx, repo); !ok {
		t.Fatal("scanWorktreeTouchedFiles with lock returned ok=false")
	}
	_ = listGitUnmergedPaths(repo)
	if _, err := gitops.NewReadOnlyCommand(ctx, "", "-C", repo, "diff", "--name-only", "--diff-filter=U", "-z").Output(); err != nil {
		t.Fatalf("NewReadOnlyCommand diff -U with existing lock failed: %v", err)
	}

	got, err := os.ReadFile(lockPath)
	if err != nil || string(got) != sentinel {
		t.Fatalf("sentinel lock was modified: got=%q, err=%v", string(got), err)
	}
}
