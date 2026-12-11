package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func initApplyOpsFixtureRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	stateDir := t.TempDir()
	t.Setenv("SDD_HARNESS_STATE_DIR", stateDir)

	repo := t.TempDir()
	runApplyOpsGit(t, repo, "init", "-b", "main")
	runApplyOpsGit(t, repo, "config", "user.name", "Test")
	runApplyOpsGit(t, repo, "config", "user.email", "test@example.com")
	runApplyOpsGit(t, repo, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".worktrees/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "add", ".gitignore", "README.md")
	runApplyOpsGit(t, repo, "commit", "-m", "init")
	return repo
}

func runApplyOpsGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestPlanApplyActionsExtendedInternalPrefixes(t *testing.T) {
	bothCases := []string{
		"internal/backup/manager.go",
		"internal/adrparser/parser.go",
		"internal/ctxpaths/paths.go",
		"internal/contracts/types.go",
	}
	for _, p := range bothCases {
		plan := PlanApplyActions([]string{p}, false)
		if !plan.NeedInstallLocal || !plan.NeedReloadCP {
			t.Fatalf("expected both install-local and reload-cp for %q, got %+v", p, plan)
		}
	}

	cpOnly := PlanApplyActions([]string{"internal/notify/dispatcher.go"}, false)
	if !cpOnly.NeedReloadCP || cpOnly.NeedInstallLocal {
		t.Fatalf("expected reload-cp only for internal/notify, got %+v", cpOnly)
	}

	localOnlyCases := []string{
		"internal/tui/inlinehelper/model.go",
		"internal/gitops/git.go",
		"internal/hubclient/client.go",
	}
	for _, p := range localOnlyCases {
		plan := PlanApplyActions([]string{p}, false)
		if !plan.NeedInstallLocal || plan.NeedReloadCP {
			t.Fatalf("expected install-local only for %q, got %+v", p, plan)
		}
	}
}

func TestAgentOpsCLIAndBriefStatusVisibility(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	var out, errOut bytes.Buffer

	// Agent cannot execute operator queue through ctx agent ops.
	if err := runCLI([]string{"agent", "ops", "run", "--dir", repo}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected error for nonexistent execution subcommand under ctx agent ops")
	}

	// Enqueue rebuild via ctx agent ops add.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"agent", "ops", "add", "rebuild",
		"--dir", repo,
		"--target", "install-local",
		"--reason", "Пересобрать локальный CLI после изменений",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent ops add failed: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "ctx apply") {
		t.Fatalf("expected hint mentioning ctx apply, got: %s", out.String())
	}

	// List queue in JSON mode.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"agent", "ops", "list", "--dir", repo, "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent ops list --json failed: %v (stderr=%s)", err, errOut.String())
	}
	var q ctxclient.OperatorQueue
	if err := json.Unmarshal(out.Bytes(), &q); err != nil {
		t.Fatalf("unmarshal ops list json: %v (out=%s)", err, out.String())
	}
	if len(q.Actions) != 1 || q.Actions[0].Kind != ctxclient.OpKindRebuild {
		t.Fatalf("unexpected queue actions: %+v", q.Actions)
	}

	// ctx status displays pending operator actions callout.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"status", "--dir", repo}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx status failed: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "Ожидающие действия оператора: 1") || !strings.Contains(out.String(), "ctx apply") {
		t.Fatalf("expected ctx status to show pending operator actions hint, got:\n%s", out.String())
	}

	// Clear queue via ctx agent ops clear.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"agent", "ops", "clear", "--dir", repo}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent ops clear failed: %v (stderr=%s)", err, errOut.String())
	}
	qAfter, err := ctxclient.LoadOperatorQueue(context.Background(), repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue: %v", err)
	}
	if len(qAfter.Actions) != 0 {
		t.Fatalf("expected empty queue after clear, got %d", len(qAfter.Actions))
	}
}

func TestUnifiedApplyExecutesQueueInOrderWithDryRunAndNonTTYGuard(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	markerFile := filepath.Join(t.TempDir(), "install-local.ran")
	makefile := "install-local:\n\t@echo ok > " + markerFile + "\n"
	if err := os.WriteFile(filepath.Join(repo, "Makefile"), []byte(makefile), 0o644); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "add", "Makefile")
	runApplyOpsGit(t, repo, "commit", "-m", "chore: add test Makefile")

	// Create stale linked worktree.
	staleWT := filepath.Join(repo, ".worktrees", "feat-stale")
	if err := os.MkdirAll(filepath.Dir(staleWT), 0o755); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "worktree", "add", "-b", "feat/stale", staleWT, "HEAD")

	// Create target spec edit and unrelated untracked file.
	specPath := filepath.Join(repo, "openspec", "specs", "demo", "spec.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPath, []byte("# Capability: demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "unrelated.txt"), []byte("keep untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Enqueue 3 actions via ctx agent ops add.
	var out, errOut bytes.Buffer
	for _, args := range [][]string{
		{"agent", "ops", "add", "prune_worktree", "--dir", repo, "--worktree", ".worktrees/feat-stale", "--reason", "Удалить устаревший worktree"},
		{"agent", "ops", "add", "commit_paths", "--dir", repo, "--path", "openspec/specs/demo/spec.md", "--message", "docs(openspec): локализация demo", "--reason", "Закоммитить правку спецификации"},
		{"agent", "ops", "add", "rebuild", "--dir", repo, "--target", "install-local", "--reason", "Пересобрать локальный CLI"},
	} {
		out.Reset()
		errOut.Reset()
		if err := runCLI(args, nil, &out, &errOut); err != nil {
			t.Fatalf("runCLI(%v) failed: %v (stderr=%s)", args, err, errOut.String())
		}
	}

	// 1. --dry-run --json reports all 3 actions without side effects.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--dry-run", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --dry-run --json failed: %v (stderr=%s)", err, errOut.String())
	}
	var dryPlan ApplyPlan
	if err := json.Unmarshal(out.Bytes(), &dryPlan); err != nil {
		t.Fatalf("unmarshal dry-run plan: %v (out=%s)", err, out.String())
	}
	if len(dryPlan.QueuedActions) != 3 || !dryPlan.NeedInstallLocal {
		t.Fatalf("expected 3 queued actions and NeedInstallLocal=true, got %+v", dryPlan)
	}
	if _, err := os.Stat(staleWT); err != nil {
		t.Fatalf("dry-run must not delete worktree: %v", err)
	}
	if _, err := os.Stat(markerFile); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not run install-local")
	}

	// 2. Non-TTY with real *os.File stdin (even containing "y\n") without --yes must fail closed.
	rPipe, wPipe, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatal(pipeErr)
	}
	_, _ = wPipe.WriteString("y\n")
	_ = wPipe.Close()
	defer func() { _ = rPipe.Close() }()

	out.Reset()
	errOut.Reset()
	err := runCLI([]string{"apply", "--dir", repo}, rPipe, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected fail-closed --yes prompt error in non-TTY pipe, got: %v (stdout=%q)", err, out.String())
	}
	if _, err := os.Stat(staleWT); err != nil {
		t.Fatalf("aborted apply must not delete worktree: %v", err)
	}

	// 3. Execute with --yes --json: removes worktree, commits only specPath, runs install-local, stamps HEAD, clears queue.
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--yes", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --yes --json failed: %v (stderr=%s)", err, errOut.String())
	}
	var execResp map[string]any
	if err := json.Unmarshal(out.Bytes(), &execResp); err != nil {
		t.Fatalf("expected valid JSON stdout, got error %v (out=%s)", err, out.String())
	}
	if _, err := os.Stat(staleWT); !os.IsNotExist(err) {
		t.Fatalf("expected stale worktree to be removed")
	}
	if _, err := os.Stat(markerFile); err != nil {
		t.Fatalf("expected install-local marker file to exist: %v", err)
	}
	lastMsg := runApplyOpsGit(t, repo, "log", "-1", "--pretty=%s")
	if lastMsg != "docs(openspec): локализация demo" {
		t.Fatalf("unexpected commit message: %q", lastMsg)
	}
	committedFiles := runApplyOpsGit(t, repo, "show", "--pretty=", "--name-only", "HEAD")
	if committedFiles != "openspec/specs/demo/spec.md" {
		t.Fatalf("expected only openspec/specs/demo/spec.md committed, got %q", committedFiles)
	}
	status := runApplyOpsGit(t, repo, "status", "--porcelain")
	if !strings.Contains(status, "?? unrelated.txt") {
		t.Fatalf("expected unrelated.txt to remain untracked, got %q", status)
	}
	stampRaw, err := os.ReadFile(filepath.Join(repo, ".git", "sdd-last-applied-sha"))
	if err != nil {
		t.Fatalf("read sdd-last-applied-sha: %v", err)
	}
	headSHA := runApplyOpsGit(t, repo, "rev-parse", "HEAD")
	if strings.TrimSpace(string(stampRaw)) != headSHA {
		t.Fatalf("expected stamp %s to equal new HEAD %s", strings.TrimSpace(string(stampRaw)), headSHA)
	}
	qAfter, err := ctxclient.LoadOperatorQueue(context.Background(), repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue: %v", err)
	}
	if len(qAfter.Actions) != 0 {
		t.Fatalf("expected empty queue after unified apply, got %+v", qAfter.Actions)
	}
}

func TestUnifiedApplyPartialFailurePreservesCompletedProgress(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	specPath := filepath.Join(repo, "openspec", "specs", "demo", "spec.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPath, []byte("# Capability: demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"agent", "ops", "add", "commit_paths",
		"--dir", repo,
		"--path", "openspec/specs/demo/spec.md",
		"--message", "docs: add demo spec",
		"--reason", "Закоммитить спецификацию",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue commit_paths: %v", err)
	}
	if err := runCLI([]string{
		"agent", "ops", "add", "git_push",
		"--dir", repo,
		"--remote", "missing-remote",
		"--branch", "main",
		"--reason", "Отправить main на remote",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue git_push: %v", err)
	}

	out.Reset()
	errOut.Reset()
	err := runCLI([]string{"apply", "--dir", repo, "--yes"}, nil, &out, &errOut)
	if err == nil {
		t.Fatalf("expected error from failing git_push to missing-remote")
	}

	// commit_paths succeeded and was removed; git_push remains in queue.
	if msg := runApplyOpsGit(t, repo, "log", "-1", "--pretty=%s"); msg != "docs: add demo spec" {
		t.Fatalf("expected commit_paths to persist before push failure, got HEAD msg=%q", msg)
	}
	qAfter, err := ctxclient.LoadOperatorQueue(context.Background(), repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue: %v", err)
	}
	if len(qAfter.Actions) != 1 || qAfter.Actions[0].Kind != ctxclient.OpKindGitPush {
		t.Fatalf("expected only failed git_push remaining in queue, got %+v", qAfter.Actions)
	}
}

func TestUnifiedApplyPruneWorktreeRejectsMainRootAndActiveLease(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	staleWT := filepath.Join(repo, ".worktrees", "feat-active")
	if err := os.MkdirAll(filepath.Dir(staleWT), 0o755); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "worktree", "add", "-b", "feat/active", staleWT, "HEAD")

	// Mock active working lease on feat/active.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/leases" {
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"demo/feat/active","actor_id":"dev-1","agent_kind":"agy","session_id":"s1","phase":"implement","state":"working"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"agent", "ops", "add", "prune_worktree",
		"--dir", repo,
		"--worktree", ".worktrees/feat-active",
		"--reason", "Попытка удалить активный worktree",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue prune_worktree: %v", err)
	}

	out.Reset()
	errOut.Reset()
	err := runCLI([]string{"--url", srv.URL, "--token", "tok", "apply", "--dir", repo, "--yes"}, nil, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "активные работающие агенты") {
		t.Fatalf("expected active working lease guard error, got %v", err)
	}
	if _, statErr := os.Stat(staleWT); statErr != nil {
		t.Fatalf("active worktree must not be deleted: %v", statErr)
	}

	// Also verify pruning main repo root is always rejected fail-closed.
	if _, err := ctxclient.ClearOperatorQueue(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.EnqueueOperatorAction(context.Background(), repo, ctxclient.OperatorAction{
		Kind:         ctxclient.OpKindPruneWorktree,
		Reason:       "Попытка удалить корень репозитория",
		WorktreePath: repo,
	}); err != nil {
		t.Fatalf("enqueue main root: %v", err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--yes", "--force"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected fail-closed rejection when attempting to prune main repo root")
	}
}

func TestUnifiedApplyExecutesQueuedApplyBundle(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	wtDir := filepath.Join(repo, ".worktrees", "feat-demo-skill")
	if err := os.MkdirAll(filepath.Dir(wtDir), 0o755); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "worktree", "add", "-b", "feat/demo-skill", wtDir, "HEAD")

	changeDir := filepath.Join(wtDir, "openspec", "changes", "demo-skill")
	bundleDir := filepath.Join(changeDir, "bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	proposal := "---\nowned_paths:\n  - .agents/skills/ctx\n---\n# Proposal\n"
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposal), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "SKILL.md"), []byte("# Updated Skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := runCLI([]string{
		"agent", "ops", "add", "apply_bundle",
		"--dir", wtDir,
		"--change", "demo-skill",
		"--reason", "Перенести комплект навыка",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue apply_bundle: %v (stderr=%s)", err, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--yes"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --yes failed: %v (stderr=%s)", err, errOut.String())
	}

	got, err := os.ReadFile(filepath.Join(wtDir, ".agents", "skills", "ctx", "SKILL.md"))
	if err != nil {
		t.Fatalf("expected SKILL.md copied into worktree: %v", err)
	}
	if string(got) != "# Updated Skill\n" {
		t.Fatalf("unexpected SKILL.md contents: %q", string(got))
	}
	if _, err := os.Stat(bundleDir); !os.IsNotExist(err) {
		t.Fatalf("expected bundle/ to be removed")
	}
	qAfter, err := ctxclient.LoadOperatorQueue(context.Background(), repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue: %v", err)
	}
	if len(qAfter.Actions) != 0 {
		t.Fatalf("expected queue cleared after apply_bundle, got %+v", qAfter.Actions)
	}
}

func TestUnifiedApplyHardeningCommitDirSymlinkAndAutoRebuildAfterCommit(t *testing.T) {
	repo := initApplyOpsFixtureRepo(t)
	markerFile := filepath.Join(t.TempDir(), "auto-install-local.ran")
	makefile := "install-local:\n\t@echo ok > " + markerFile + "\n"
	if err := os.WriteFile(filepath.Join(repo, "Makefile"), []byte(makefile), 0o644); err != nil {
		t.Fatal(err)
	}
	runApplyOpsGit(t, repo, "add", "Makefile")
	runApplyOpsGit(t, repo, "commit", "-m", "chore: makefile")

	// Stamp current HEAD so initial diff is empty.
	headSHA := runApplyOpsGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, ".git", "sdd-last-applied-sha"), []byte(headSHA+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. commit_paths rejects a directory path.
	if err := os.MkdirAll(filepath.Join(repo, "cmd", "ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "cmd", "ctx", "demo.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.EnqueueOperatorAction(context.Background(), repo, ctxclient.OperatorAction{
		Kind:          ctxclient.OpKindCommitPaths,
		Reason:        "Попытка закоммитить каталог",
		Paths:         []string{"cmd/ctx"},
		CommitMessage: "feat: dir",
	}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"apply", "--dir", repo, "--yes"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected fail-closed error when commit_paths targets a directory")
	}
	if _, err := ctxclient.ClearOperatorQueue(context.Background(), repo); err != nil {
		t.Fatal(err)
	}

	// 2. commit_paths rejects a file under a symlinked parent directory.
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "leak.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(repo, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.EnqueueOperatorAction(context.Background(), repo, ctxclient.OperatorAction{
		Kind:          ctxclient.OpKindCommitPaths,
		Reason:        "Попытка пройти через симлинк-родитель",
		Paths:         []string{"linkdir/leak.txt"},
		CommitMessage: "feat: symlink",
	}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--yes"}, nil, &out, &errOut); err == nil {
		t.Fatalf("expected fail-closed error when commit_paths traverses a symlinked parent dir")
	}
	if _, err := ctxclient.ClearOperatorQueue(context.Background(), repo); err != nil {
		t.Fatal(err)
	}

	// 3. commit_paths(cmd/ctx/demo.go) + rebuild(auto) recomputes targets after commit and runs install-local.
	if err := runCLI([]string{
		"agent", "ops", "add", "commit_paths",
		"--dir", repo,
		"--path", "cmd/ctx/demo.go",
		"--message", "feat(ctx): add demo file",
		"--reason", "Закоммитить правку CLI",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue commit_paths: %v", err)
	}
	if err := runCLI([]string{
		"agent", "ops", "add", "rebuild",
		"--dir", repo,
		"--target", "auto",
		"--reason", "Автопересборка после коммита",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("enqueue rebuild(auto): %v", err)
	}
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"apply", "--dir", repo, "--yes", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --yes --json failed: %v (stderr=%s)", err, errOut.String())
	}
	if _, err := os.Stat(markerFile); err != nil {
		t.Fatalf("expected rebuild(auto) after commit_paths to run install-local: %v", err)
	}
	var payload struct {
		Plan ApplyPlan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	newHead := runApplyOpsGit(t, repo, "rev-parse", "HEAD")
	if payload.Plan.HeadSHA != newHead {
		t.Fatalf("expected JSON plan.head_sha=%s after commit_paths, got %s", newHead, payload.Plan.HeadSHA)
	}
}
