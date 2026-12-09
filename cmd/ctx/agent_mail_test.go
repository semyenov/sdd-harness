package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestCLIAgentMailSendReplyInboxThreadWaitAndBriefCounter(t *testing.T) {
	repoDir := initCLITestRepo(t)
	ctx := context.Background()

	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = st.UpsertActor(ctx, store.Actor{ID: "lead-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("lead-tok"), Active: true})
	task, err := st.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Почта задач",
		TicketKey: "SDD-4",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "v1",
		Expected: 0,
		Action:   "draft",
		Version:  "v1",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R3": "v1 req"}},
	}, false); err != nil {
		t.Fatal(err)
	}

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: st, Scanner: scanner})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// 1. ctx agent mail send от dev-1 -> lead-1 по R3/v1.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "send",
		"--task-id", task.ID,
		"--to", "lead-1",
		"--ref", "R3",
		"--version", "v1",
		"--key", "cli-q-1",
		"--body", "Уточните требование R3",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail send failed: %v\nstderr=%s", err, stderr.String())
	}
	var sendResp struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		ThreadURL string `json:"thread_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &sendResp); err != nil || sendResp.Message.ID == "" || !strings.Contains(sendResp.ThreadURL, "/tasks/"+task.ID) {
		t.Fatalf("unexpected mail send output: %s err=%v", stdout.String(), err)
	}

	// Выходит v2.
	if _, err := st.WriteWorkflow(ctx, task.ID, "lead-1", store.WorkflowCommand{
		Key:      "v2",
		Expected: 1,
		Action:   "draft",
		Version:  "v2",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R3": "v2 req"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wfAfterV2, err := st.ReadWorkflow(ctx, task.ID)
	if err != nil || wfAfterV2.Draft == "" {
		t.Fatalf("ReadWorkflow after v2: %+v err=%v", wfAfterV2, err)
	}

	// 2. lead-1 видит входящее через ctx inbox и ctx agent brief.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "lead-tok", "inbox"}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx inbox failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "SDD-4") || !strings.Contains(stdout.String(), "R3/v1 -> "+wfAfterV2.Draft) || !strings.Contains(stdout.String(), "/inbox?scope=mine") || !strings.Contains(stdout.String(), "#msg-") {
		t.Fatalf("expected SDD-4, stale version and clean URLs in ctx inbox output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"--url", srv.URL, "--token", "lead-tok", "agent", "brief", "--dir", repoDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent brief failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Входящие:") {
		t.Fatalf("expected inbox counter in ctx agent brief:\n%s", stdout.String())
	}

	// 3. lead-1 отвечает через ctx agent mail reply.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "lead-tok",
		"agent", "mail", "reply",
		"--task-id", task.ID,
		"--parent", sendResp.Message.ID,
		"--to", "dev-1",
		"--key", "cli-r-1",
		"--body", "Ответ по R3 готов",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail reply failed: %v\nstderr=%s", err, stderr.String())
	}

	// 4. Новая сессия dev-1 вызывает ctx agent mail wait (уже записанный ответ возвращается сразу из БД без SSE) и thread.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "wait",
		"--task-id", task.ID,
		"--message-id", sendResp.Message.ID,
		"--timeout", (2 * time.Second).String(),
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail wait failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Ответ по R3 готов") || !strings.Contains(stdout.String(), `"latest_version":"`+wfAfterV2.Draft+`"`) {
		t.Fatalf("unexpected mail wait output:\n%s", stdout.String())
	}

	// 4b. F8: ctx agent mail wait БЕЗ --message-id также сразу возвращает существующий ответ после question (устойчивость к обрыву SSE).
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "wait",
		"--task-id", task.ID,
		"--timeout", (2 * time.Second).String(),
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("F8: ctx agent mail wait without --message-id failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Ответ по R3 готов") {
		t.Fatalf("F8: expected immediate trailing reply without --message-id, got:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "mail", "thread",
		"--task-id", task.ID,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("ctx agent mail thread failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"untrusted_content":true`) || !strings.Contains(stdout.String(), `"stale_version":true`) {
		t.Fatalf("expected untrusted_content and stale_version in thread output:\n%s", stdout.String())
	}

	// 5. G7: прямой вызов `ctx agent page create` с новыми флагами (--to, --ref, --version, --capability, --audience, --parent)
	// и `ctx agent mail inbox --scope mine`.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "dev1-tok",
		"agent", "page", "create",
		"--task-id", task.ID,
		"--to", "lead-1",
		"--ref", "R3",
		"--version", "v1",
		"--capability", "tui-cli",
		"--audience", "restricted",
		"--parent", sendResp.Message.ID,
		"--title", "Адресный выбор по R3",
		"--body", "Выберите подход",
		"--mode", "single",
		"--option", "optA:Подход A",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("G7: ctx agent page create with mail flags failed: %v\nstderr=%s", err, stderr.String())
	}
	var createdPageOut struct {
		ID      string `json:"id"`
		PageURL string `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &createdPageOut); err != nil || createdPageOut.ID == "" || !strings.Contains(createdPageOut.PageURL, "/pages/") {
		t.Fatalf("G7: unexpected page create output:\n%s", stdout.String())
	}
	storedPage, err := st.GetActionPage(ctx, createdPageOut.ID)
	if err != nil || storedPage.Audience != store.AudienceRestricted || storedPage.RecipientActorID != "lead-1" || storedPage.ParentMessageID != sendResp.Message.ID || storedPage.RequirementRef != "R3" || storedPage.VersionRef != "v1" {
		t.Fatalf("G7: expected persisted mail metadata on created page, got %+v err=%v", storedPage, err)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", srv.URL, "--token", "lead-tok",
		"agent", "mail", "inbox",
		"--scope", "mine",
		"--task-id", task.ID,
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("G7: ctx agent mail inbox failed: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"inbox_url"`) || !strings.Contains(stdout.String(), "Адресный выбор по R3") {
		t.Fatalf("G7: expected inbox_url and addressed page in ctx agent mail inbox:\n%s", stdout.String())
	}
}
