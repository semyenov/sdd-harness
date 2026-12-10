package ctxclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestRemoveWorktreeCleansLeftoverCtxDir(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		fullArgs := append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)
		cmd := exec.Command("git", fullArgs...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run(repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", "README.md")
	run(repo, "commit", "-m", "init")

	res, err := PrepareWorktree(ctx, nil, PrepareWorktreeOptions{
		Repo:   repo,
		Branch: "feat/zombie-cleanup",
		Phase:  contracts.PhaseSpec,
		Actor:  "dev-1",
	})
	if err != nil {
		t.Fatalf("PrepareWorktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(res.TargetDir, harness.StateDirName, "session.json")); err != nil {
		t.Fatalf("expected .ctx/session.json in worktree: %v", err)
	}

	// Проверяем удаление по относительному пути от repoDir (как бывает при вызове CLI).
	relTarget, err := filepath.Rel(repo, res.TargetDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, repo, relTarget, false); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if _, err := os.Stat(res.TargetDir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree directory (including leftover .ctx/) to be completely removed, stat err=%v", err)
	}
}
