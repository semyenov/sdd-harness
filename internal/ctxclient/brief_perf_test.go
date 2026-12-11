package ctxclient

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func runBriefPerfGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func initBriefPerfRepo(t *testing.T) string {
	t.Helper()
	repoDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runBriefPerfGit(t, repoDir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".ctx/\n.worktrees/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runBriefPerfGit(t, repoDir, "add", ".")
	runBriefPerfGit(t, repoDir, "commit", "-m", "init")
	return repoDir
}

func writeTestWorktreeSession(t *testing.T, wtDir string, b harness.SessionBinding) {
	t.Helper()
	ctxDir := filepath.Join(wtDir, ".ctx")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListWorktreesParallelPreservesOrderAndDirtyCount(t *testing.T) {
	t.Parallel()

	repoDir := initBriefPerfRepo(t)
	wt1 := filepath.Join(repoDir, ".worktrees", "feat-alpha")
	wt2 := filepath.Join(repoDir, ".worktrees", "feat-beta")
	runBriefPerfGit(t, repoDir, "worktree", "add", "-b", "feat/alpha", wt1)
	runBriefPerfGit(t, repoDir, "worktree", "add", "-b", "feat/beta", wt2)

	if err := os.WriteFile(filepath.Join(wt1, "dirty1.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt2, "dirty1.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt2, "dirty2.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestWorktreeSession(t, wt1, harness.SessionBinding{
		SessionID: "s-alpha",
		Phase:     contracts.PhaseImplement,
		SpecSlug:  "alpha",
	})

	wts, err := ListWorktrees(context.Background(), repoDir, "")
	if err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if len(wts) != 3 {
		t.Fatalf("expected 3 worktrees, got %d", len(wts))
	}
	if !wts[0].IsMain {
		t.Fatalf("expected wts[0] to be main worktree, got %+v", wts[0])
	}
	byBranch := make(map[string]WorktreeInfo, len(wts))
	for _, w := range wts {
		byBranch[w.Branch] = w
	}
	if got := byBranch["feat/alpha"]; got.DirtyCount != 1 || got.Session == nil || got.Session.SpecSlug != "alpha" {
		t.Fatalf("unexpected feat/alpha info: %+v", got)
	}
	if got := byBranch["feat/beta"]; got.DirtyCount != 2 {
		t.Fatalf("unexpected feat/beta dirty count: %+v", got)
	}
}

func TestListOpenSpecChangesLightReadsTasksWithoutValidation(t *testing.T) {
	t.Parallel()

	wtDir := t.TempDir()
	chgDir := filepath.Join(wtDir, "openspec", "changes", "light-demo")
	if err := os.MkdirAll(chgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tasksContent := "# Tasks\n\n- [x] 1. Done task\n- [ ] 2. Open task\n"
	if err := os.WriteFile(filepath.Join(chgDir, "tasks.md"), []byte(tasksContent), 0o644); err != nil {
		t.Fatal(err)
	}

	changes := listOpenSpecChangesLight(wtDir)
	if len(changes) != 1 {
		t.Fatalf("expected 1 change, got %d", len(changes))
	}
	if changes[0].Name != "light-demo" || changes[0].DoneTasks != 1 || changes[0].TotalTasks != 2 {
		t.Fatalf("unexpected change summary: %+v", changes[0])
	}
}

func TestBriefCompactPrioritizesLocalActiveWorktrees(t *testing.T) {
	t.Parallel()

	repoDir := initBriefPerfRepo(t)
	extWT := filepath.Join(t.TempDir(), "subagent-external")
	localWT := filepath.Join(repoDir, ".worktrees", "feat-active")
	runBriefPerfGit(t, repoDir, "worktree", "add", "-b", "subagent-external", extWT)
	runBriefPerfGit(t, repoDir, "worktree", "add", "-b", "feat/active", localWT)

	writeTestWorktreeSession(t, extWT, harness.SessionBinding{
		SessionID: "s-ext",
		Phase:     contracts.PhaseSpec,
	})
	writeTestWorktreeSession(t, localWT, harness.SessionBinding{
		SessionID: "s-local",
		Phase:     contracts.PhaseImplement,
		SpecSlug:  "active",
	})
	chgDir := filepath.Join(localWT, "openspec", "changes", "active")
	if err := os.MkdirAll(chgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chgDir, "tasks.md"), []byte("- [x] 1. First\n- [ ] 2. Second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localWT, "work.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary, err := BuildBriefWithOptions(context.Background(), nil, repoDir, BriefOptions{Full: false})
	if err != nil {
		t.Fatalf("BuildBriefWithOptions: %v", err)
	}
	if len(summary.LinkedWorktrees) != 2 {
		t.Fatalf("expected 2 linked worktrees preserved, got %d", len(summary.LinkedWorktrees))
	}
	first := summary.LinkedWorktrees[0]
	if first.Branch != "feat/active" {
		t.Fatalf("expected local active worktree feat/active prioritized first, got %q (%+v)", first.Branch, summary.LinkedWorktrees)
	}
	if first.DoneTasks != 1 || first.TotalTasks != 2 {
		t.Fatalf("expected tasks 1/2, got %d/%d", first.DoneTasks, first.TotalTasks)
	}
	if first.DirtyCount < 1 {
		t.Fatalf("expected DirtyCount >= 1 for prioritized local worktree, got %d", first.DirtyCount)
	}
}
