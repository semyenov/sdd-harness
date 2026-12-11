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
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initTempRepoForCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	return dir
}

func TestCLIAgentStartAutoBindsTaskIDAndReusesInPageMailAndPhase(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SDD_CONTROL_PLANE_URL", "")
	t.Setenv("SDD_API_TOKEN", "")
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: st, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	repoDir := initTempRepoForCLI(t)
	wtParent := filepath.Join(repoDir, ".worktrees")

	// 1. `ctx agent start` создает worktree, резолвит реального актора dev-1 и автоматически привязывает задачу tasks.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "start", "demo-bind",
		"--why", "Автопривязка задачи",
		"--repo", repoDir,
		"--dir", wtParent,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent start failed: %v\nstderr=%s", err, stderr.String())
	}
	if strings.Contains(stderr.String(), "ПРЕДУПРЕЖДЕНИЕ:") {
		t.Fatalf("expected no sync warning on successful ctx agent start, got stderr:\n%s", stderr.String())
	}
	wtDir := filepath.Join(wtParent, "feat-demo-bind")
	binding, err := ctxclient.LoadSessionBinding(wtDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if binding.TaskID == "" || binding.ActorID != "dev-1" {
		t.Fatalf("expected bound TaskID and real ActorID=dev-1 in .ctx/session.json, got %+v", binding)
	}

	// 2. `ctx agent page create --dir <wt>` автоматически подхватывает task_id без ручного --task-id.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "create",
		"--dir", wtDir,
		"--title", "Auto-linked page",
		"--body", "План",
		"--mode", "confirm",
		"--option", "ok:Ок",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page create failed: %v\nstderr=%s", err, stderr.String())
	}
	var createdPage struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(stdout.Bytes(), &createdPage)
	pageRec, err := st.GetActionPage(ctx, createdPage.ID)
	if err != nil || pageRec.TaskID != binding.TaskID {
		t.Fatalf("expected action page auto-linked to task %s, got %+v err=%v", binding.TaskID, pageRec, err)
	}

	// 3. `ctx agent mail send --dir <wt>` и `thread --dir <wt>` работают без явного --task-id.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--dir", wtDir,
		"--body", "Вопрос по автопривязке",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail send without --task-id failed: %v\nstderr=%s", err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "thread",
		"--dir", wtDir,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail thread without --task-id failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), binding.TaskID) || !strings.Contains(stdout.String(), "Вопрос по автопривязке") {
		t.Fatalf("unexpected thread output:\n%s", stdout.String())
	}

	// 4. `ctx agent phase implement` синхронизирует этап задачи на сервере.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "phase", "implement",
		"--dir", wtDir,
		"--spec", "demo-bind",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent phase implement failed: %v\nstderr=%s", err, stderr.String())
	}
	taskRec, err := st.GetTask(ctx, binding.TaskID)
	if err != nil || taskRec.Phase != contracts.PhaseImplement || taskRec.Status != contracts.TaskStatusInProgress {
		t.Fatalf("expected server task phase=implement, status=in_progress, got %+v err=%v", taskRec, err)
	}

	// 5. `ctx agent page wait --timeout 0` разрешается и завершается при закрытии страницы.
	closeErrCh := make(chan error, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		_, _, err := st.CloseActionPage(context.Background(), createdPage.ID, "dev-1", "Закрыто в тесте")
		closeErrCh <- err
	}()
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "wait",
		"--id", createdPage.ID,
		"--timeout", "0",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent page wait --timeout 0 failed: %v\nstderr=%s", err, stderr.String())
	}
	if cErr := <-closeErrCh; cErr != nil {
		t.Fatalf("CloseActionPage: %v", cErr)
	}
	if !strings.Contains(stdout.String(), `"status":"closed"`) {
		t.Fatalf("expected closed status from wait --timeout 0, got:\n%s", stdout.String())
	}

	// 6. `ctx agent phase review` синхронизирует статус задачи в in_review.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "phase", "review",
		"--dir", wtDir,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent phase review failed: %v\nstderr=%s", err, stderr.String())
	}
	taskRec, err = st.GetTask(ctx, binding.TaskID)
	if err != nil || taskRec.Phase != contracts.PhaseReview || taskRec.Status != contracts.TaskStatusInReview {
		t.Fatalf("expected server task phase=review, status=in_review, got %+v err=%v", taskRec, err)
	}

	// 7. `ctx agent mail reply --dir <wt>` и `mail wait --dir <wt> --timeout 0` работают без явного --task-id.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "reply",
		"--dir", wtDir,
		"--body", "Ответ без task-id",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail reply without --task-id failed: %v\nstderr=%s", err, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "wait",
		"--dir", wtDir,
		"--timeout", "0",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail wait --timeout 0 failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Ответ без task-id") {
		t.Fatalf("expected trailing reply from mail wait --timeout 0, got:\n%s", stdout.String())
	}
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "wait",
		"--dir", wtDir,
		"--timeout", "-1s",
	}, nil, &stdout, &stderr); err == nil {
		t.Fatalf("expected error for negative --timeout on mail wait")
	}

	// 8. `resolveWorktreeTaskID` работает из подкаталога worktree и игнорирует битый .task-id.
	subDir := filepath.Join(wtDir, "nested", "pkg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveWorktreeTaskID("", subDir); got != binding.TaskID {
		t.Fatalf("expected resolveWorktreeTaskID from subdir=%s, got %q", binding.TaskID, got)
	}

	// 9. `ctx agent start --ticket --project` привязывает существующую задачу и сохраняет ее прогресс; офлайн start работает без сервера.
	existingTaskID, err := st.ResolveProjectTask(ctx, store.ProjectTaskKey{Project: "sdd-harness", Ticket: "SDD-99"}, "Ticket task", "dev-1", "")
	if err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "start", "ticket-bind",
		"--ticket", "SDD-99",
		"--project", "sdd-harness",
		"--why", "Привязка к тикету",
		"--repo", repoDir,
		"--dir", wtParent,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent start --ticket failed: %v\nstderr=%s", err, stderr.String())
	}
	wtTicket := filepath.Join(wtParent, "feat-ticket-bind")
	ticketBinding, err := ctxclient.LoadSessionBinding(wtTicket)
	if err != nil || ticketBinding.TaskID != existingTaskID {
		t.Fatalf("expected ticket task binding %s, got %+v err=%v", existingTaskID, ticketBinding, err)
	}
	updatedTicket, err := st.GetTask(ctx, existingTaskID)
	if err != nil || updatedTicket.ChangeSlug != "ticket-bind" || updatedTicket.Status != contracts.TaskStatusInProgress {
		t.Fatalf("expected ticket task updated with change_slug=ticket-bind & in_progress, got %+v err=%v", updatedTicket, err)
	}

	// Офлайн start без URL.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", "",
		"agent", "start", "offline-feat",
		"--why", "Офлайн-режим",
		"--repo", repoDir,
		"--dir", wtParent,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("offline ctx agent start failed: %v\nstderr=%s", err, stderr.String())
	}
	wtOffline := filepath.Join(wtParent, "feat-offline-feat")
	offBinding, err := ctxclient.LoadSessionBinding(wtOffline)
	if err != nil || offBinding.SpecSlug != "offline-feat" || offBinding.TaskID != "" {
		t.Fatalf("unexpected offline binding: %+v err=%v", offBinding, err)
	}

	// 10. `FinishChange --merge --no-sync` переводит привязанную серверную задачу в status=done (после утверждённого CHECKPOINT 2).
	cpPage, _, err := st.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindCheckpoint,
		TaskID:       binding.TaskID,
		CreatedBy:    "dev-1",
		Title:        "CHECKPOINT 2: demo-bind",
		BodyMarkdown: "Review ready",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage for finish: %v", err)
	}
	if _, err := st.RecordActionPageResponse(ctx, cpPage.ID, cpPage.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		SelectedIDs: []string{"A"},
	}); err != nil {
		t.Fatalf("RecordActionPageResponse for finish: %v", err)
	}
	cl := ctxclient.New(srv.URL, "dev1-tok")
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"agent", "diff", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent diff failed: %v\nstderr=%s", err, stderr.String())
	}
	finRes, err := ctxclient.FinishChange(ctx, cl, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtDir,
		ChangeName:    "demo-bind",
		CommitMessage: "feat: finish demo-bind",
		Merge:         true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("FinishChange --merge --no-sync failed: %v", err)
	}
	if !finRes.Merged {
		t.Fatalf("expected merged=true, got %+v", finRes)
	}
	doneTask, err := st.GetTask(ctx, binding.TaskID)
	if err != nil || doneTask.Status != contracts.TaskStatusDone {
		t.Fatalf("expected server task status=done after finish --merge, got %+v err=%v", doneTask, err)
	}
}

func TestStartFeatureOfflineHubSetsSyncErrorAndCLIWarnsStderr(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("SDD_CONTROL_PLANE_URL", "")
	t.Setenv("SDD_API_TOKEN", "")

	repoDir := initTempRepoForCLI(t)
	wtParent := filepath.Join(repoDir, ".worktrees")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"detail":"hub unavailable"}`))
	}))
	defer srv.Close()

	// 1. Direct StartFeature call sets SyncError while still creating worktree locally.
	res, err := ctxclient.StartFeature(context.Background(), ctxclient.New(srv.URL, "secret-tok-value"), ctxclient.StartFeatureOptions{
		Repo:      repoDir,
		Name:      "offline-direct",
		Why:       "Offline sync warning direct",
		ParentDir: wtParent,
	})
	if err != nil {
		t.Fatalf("expected offline StartFeature without --ticket to succeed locally, got err=%v", err)
	}
	if res.TaskID != "" {
		t.Fatalf("expected empty TaskID when Hub is unavailable, got %q", res.TaskID)
	}
	if res.SyncError == "" {
		t.Fatalf("expected non-empty SyncError when ListTasksByChangeSlug fails")
	}
	if strings.Contains(res.SyncError, "secret-tok-value") {
		t.Fatalf("SyncError must not leak bearer token: %q", res.SyncError)
	}

	// 2. CLI `ctx agent start` prints explicit warning to stderr while succeeding locally.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "secret-tok-value",
		"agent", "start", "offline-warn",
		"--why", "Проверка офлайн-предупреждения",
		"--repo", repoDir,
		"--dir", wtParent,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("expected offline ctx agent start to succeed locally, got err=%v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ПРЕДУПРЕЖДЕНИЕ:") {
		t.Fatalf("expected warning in stderr when CTX Hub is unavailable, got:\n%s", stderr.String())
	}
	if strings.Contains(stderr.String(), "secret-tok-value") {
		t.Fatalf("stderr warning must not leak bearer token:\n%s", stderr.String())
	}
}
