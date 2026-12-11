package inlinehelper

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func extractBatchActionDone(cmd tea.Cmd) (actionDoneMsg, bool) {
	if cmd == nil {
		return actionDoneMsg{}, false
	}
	msg := cmd()
	if dm, ok := msg.(actionDoneMsg); ok {
		return dm, true
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub == nil {
				continue
			}
			if dm, ok := sub().(actionDoneMsg); ok {
				return dm, true
			}
		}
	}
	return actionDoneMsg{}, false
}

func extractBatchSnapshot(cmd tea.Cmd) (snapshotMsg, bool) {
	if cmd == nil {
		return snapshotMsg{}, false
	}
	msg := cmd()
	if sm, ok := msg.(snapshotMsg); ok {
		return sm, true
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub == nil {
				continue
			}
			if sm, ok := sub().(snapshotMsg); ok {
				return sm, true
			}
		}
	}
	return snapshotMsg{}, false
}

func TestLoadSnapshotBudgetAndConcurrentReviewFetch(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	repo := initTestRepo(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","postgres_ok":true,"openviking_ok":true}`))
		case "/api/v1/proposals":
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write([]byte(`{"proposals":[{"id":"p-11111111","kind":"decision","title":"Prop 1","status":"pending","blob_sha256":"sha1","body_text":"body1"}]}`))
		case "/api/v1/inbox":
			_, _ = w.Write([]byte(`{"items":[]}`))
		case "/api/v1/leases":
			_, _ = w.Write([]byte(`{"leases":[]}`))
		case "/api/v1/specs":
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write([]byte(`{"specs":[{"slug":"auth-spec","title":"Auth","status":"draft","current_sha256":"sha2","revision":1,"body_text":"spec body"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := &ctxclient.Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}
	m := New(Config{
		WorkDir:         repo,
		ControlPlaneURL: srv.URL,
		StateDir:        t.TempDir(),
		Client:          cl,
	})

	msg := m.loadSnapshotCmd()()
	snap, ok := msg.(snapshotMsg)
	if !ok {
		t.Fatalf("expected snapshotMsg, got %T", msg)
	}
	if snap.err != nil {
		t.Fatalf("loadSnapshotCmd error: %v", snap.err)
	}
	if snap.brief == nil || !snap.brief.ControlPlane.Reachable {
		t.Fatalf("expected reachable brief, got %+v", snap.brief)
	}
	if len(snap.reviewItems) != 2 {
		t.Fatalf("expected 2 review items (1 proposal + 1 draft spec), got %d: %+v", len(snap.reviewItems), snap.reviewItems)
	}
	if snap.reviewItems[0].IsSpec || snap.reviewItems[0].ID != "p-11111111" {
		t.Fatalf("expected proposal first, got %+v", snap.reviewItems[0])
	}
	if !snap.reviewItems[1].IsSpec || snap.reviewItems[1].ID != "auth-spec" {
		t.Fatalf("expected draft spec second, got %+v", snap.reviewItems[1])
	}
}

func TestDoneCleanupResetsWorkDirToRepoRoot(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	repo := initTestRepo(t)
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		realRepo = repo
	}

	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}

	wtDir := filepath.Join(repo, ".worktrees", "feat-demo-cleanup")
	runGit(repo, "worktree", "add", "-b", "feat/demo-cleanup", wtDir, "main")

	// Commit an already-archived change in the linked worktree so FinishChange(Merge=true, Cleanup=true) succeeds cleanly.
	archDir := filepath.Join(wtDir, "openspec", "changes", "archive", "2026-12-11-demo-cleanup")
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archDir, "proposal.md"), []byte("# Demo cleanup\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "feature.txt"), []byte("done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(wtDir, "add", ".")
	runGit(wtDir, "commit", "-m", "feat: demo cleanup")

	// Start TUI directly inside the linked worktree (worst case where cfg.WorkDir is also deleted).
	m := New(Config{
		WorkDir:  wtDir,
		StateDir: t.TempDir(),
	})
	m.doneChange = "demo-cleanup"
	m.mode = modeDone
	m.busy = false

	_, cmd := m.runDoneOption(1) // idx=1 => merge=true, cleanup=true
	doneMsg, ok := extractBatchActionDone(cmd)
	if !ok {
		t.Fatalf("expected actionDoneMsg from runDoneOption(1)")
	}
	if doneMsg.isErr {
		t.Fatalf("runDoneOption(1) failed unexpectedly: %s", doneMsg.notice)
	}
	if !doneMsg.refresh {
		t.Fatalf("expected refresh=true after worktree cleanup so TUI resets workDir and reloads")
	}

	// Verify the linked worktree was deleted on disk.
	if _, statErr := os.Stat(wtDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected worktree %s to be deleted after cleanup, statErr=%v", wtDir, statErr)
	}

	// Process actionDoneMsg through Model.Update on the main goroutine.
	updated, refreshCmd := m.Update(doneMsg)
	um, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}

	gotWorkDir := um.workDir
	if evalGot, evalErr := filepath.EvalSymlinks(gotWorkDir); evalErr == nil {
		gotWorkDir = evalGot
	}
	if gotWorkDir != realRepo {
		t.Fatalf("expected m.workDir to reset to repo root %q, got %q", realRepo, gotWorkDir)
	}

	snapMsg, ok := extractBatchSnapshot(refreshCmd)
	if !ok {
		t.Fatalf("expected snapshot refresh command after post-cleanup Update")
	}
	if snapMsg.err != nil {
		t.Fatalf("post-cleanup snapshot refresh failed: %v", snapMsg.err)
	}
	if snapMsg.brief == nil {
		t.Fatalf("expected non-nil brief after post-cleanup refresh")
	}
	gotBriefRoot := snapMsg.brief.WorktreeRoot
	if evalBrief, evalErr := filepath.EvalSymlinks(gotBriefRoot); evalErr == nil {
		gotBriefRoot = evalBrief
	}
	if gotBriefRoot != realRepo {
		t.Fatalf("expected refreshed brief WorktreeRoot %q, got %q", realRepo, gotBriefRoot)
	}
}

func TestDoneCleanupResetsWorkDirWhenStartedWithDotAndExternalParent(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}

	// 1. Default CLI WorkDir: "." launched inside the linked worktree that gets deleted.
	repo1 := initTestRepo(t)
	realRepo1, err := filepath.EvalSymlinks(repo1)
	if err != nil {
		realRepo1 = repo1
	}
	wt1 := filepath.Join(repo1, ".worktrees", "feat-dot-cleanup")
	runGit(repo1, "worktree", "add", "-b", "feat/dot-cleanup", wt1, "main")

	t.Chdir(wt1)
	mDot := New(Config{
		WorkDir:  ".",
		StateDir: t.TempDir(),
	})
	// Simulate worktree deletion while process CWD is still inside the unlinked directory.
	runGit(repo1, "worktree", "remove", "--force", wt1)
	mDot.loadSnapshotCmd()

	gotDot := mDot.workDir
	if evalGot, evalErr := filepath.EvalSymlinks(gotDot); evalErr == nil {
		gotDot = evalGot
	}
	if gotDot != realRepo1 {
		t.Fatalf("WorkDir='.' inside deleted worktree: got %q, want %q", gotDot, realRepo1)
	}

	// 2. External worktree placed under a parent directory containing an unrelated decoy git repo:
	// brief.LinkedWorktrees must be checked BEFORE walking parent directories.
	repo2 := initTestRepo(t)
	realRepo2, err := filepath.EvalSymlinks(repo2)
	if err != nil {
		realRepo2 = repo2
	}
	decoyParent := initTestRepo(t)
	wtExt := filepath.Join(decoyParent, "ext-wt-cleanup")
	runGit(repo2, "worktree", "add", "-b", "feat/ext-cleanup", wtExt, "main")

	mExt := New(Config{
		WorkDir:  wtExt,
		StateDir: t.TempDir(),
	})
	mExt.brief = &ctxclient.BriefSummary{
		WorktreeRoot: wtExt,
		LinkedWorktrees: []ctxclient.BriefWorktreeSummary{
			{Path: repo2, Branch: "main"},
		},
	}
	runGit(repo2, "worktree", "remove", "--force", wtExt)
	mExt.loadSnapshotCmd()

	gotExt := mExt.workDir
	if evalGot, evalErr := filepath.EvalSymlinks(gotExt); evalErr == nil {
		gotExt = evalGot
	}
	if gotExt != realRepo2 {
		t.Fatalf("external worktree fallback: got %q, want real repo %q (must not jump to decoy %q)", gotExt, realRepo2, decoyParent)
	}
}
