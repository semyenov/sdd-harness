package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentMailAddressingScenarios(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	adminToken := "tok-admin-mail-addr"
	_, err := repo.CreateActor(ctx, "admin", "Admin", contracts.RoleAdmin, store.HashToken(adminToken))
	if err != nil {
		t.Fatalf("CreateActor admin: %v", err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey: "SDD-901",
		Title:     "Agent mail addressing task",
		CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Регистрируем активный agent_lease актора admin в worktree sdd-harness/feat-mail.
	_, err = repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat-mail",
		RepoName:    "sdd-harness",
		Branch:      "feat/mail",
		ActorID:     "admin",
		AgentKind:   "agy",
		SessionID:   "sess-1",
		TaskID:      task.ID,
		Phase:       contracts.PhaseImplement,
	}, 15*time.Minute, false, true)
	if err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	sc, err := security.NewScanner()
	if err != nil {
		t.Fatalf("security.NewScanner: %v", err)
	}
	srv, _ := NewRouter(Dependencies{Repo: repo, Scanner: sc})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Создаем браузерную cookie-сессию для человека admin@human.
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, adminToken)

	// Scenario 1a: Человек admin@human адресует сообщение своему агенту agy@sdd-harness/feat-mail через Web UI POST /tasks/{T}/reply.
	form := url.Values{
		"_csrf":         {adminCSRF},
		"to_address":    {"agy@sdd-harness/feat-mail"},
		"kind":          {"question"},
		"body_markdown": {"Привет агент, проверь пожалуйста задачу"},
	}
	req := httptest.NewRequest(http.MethodPost, "/tasks/"+task.ID+"/reply", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(adminCookie)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /tasks/{id}/reply status = %d, want 303; body=%s", rr.Code, rr.Body.String())
	}

	msgs, err := repo.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID})
	if err != nil || len(msgs) != 1 {
		t.Fatalf("ListTaskMessages len=%d err=%v", len(msgs), err)
	}
	m1 := msgs[0]
	if m1.FromAddress != "admin@human" ||
		m1.ToAddress != "agy@sdd-harness/feat-mail" ||
		m1.RecipientKind != contracts.MailRecipientAgent ||
		m1.RecipientActorID != "admin" ||
		m1.RecipientSessionID != "sess-1" ||
		m1.RecipientWorktreeKey != "sdd-harness/feat-mail" {
		t.Fatalf("unexpected Web UI message addressing: %+v", m1)
	}

	// Scenario 1b + 3: Агент agy@sdd-harness/feat-mail отвечает человеку admin@human через REST API.
	agentPayload, _ := json.Marshal(map[string]any{
		"to_address":    "admin@human",
		"kind":          "question",
		"body_markdown": "Уточни требования к формату ответа",
	})
	reqAgentPost := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", bytes.NewReader(agentPayload))
	reqAgentPost.Header.Set("Authorization", "Bearer "+adminToken)
	reqAgentPost.Header.Set("Content-Type", "application/json")
	reqAgentPost.Header.Set(HeaderAgentKind, "agy")
	reqAgentPost.Header.Set(HeaderAgentSession, "sess-1")
	rrAgentPost := httptest.NewRecorder()
	srv.ServeHTTP(rrAgentPost, reqAgentPost)
	if rrAgentPost.Code != http.StatusOK && rrAgentPost.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/tasks/{id}/messages status = %d, body=%s", rrAgentPost.Code, rrAgentPost.Body.String())
	}

	// Scenario 3a: GET /api/v1/inbox?scope=mine от имени агента (sess-1) включает сообщение человека.
	reqAgentInbox := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?scope=mine&task_id="+task.ID, nil)
	reqAgentInbox.Header.Set("Authorization", "Bearer "+adminToken)
	reqAgentInbox.Header.Set(HeaderAgentKind, "agy")
	reqAgentInbox.Header.Set(HeaderAgentSession, "sess-1")
	rrAgentInbox := httptest.NewRecorder()
	srv.ServeHTTP(rrAgentInbox, reqAgentInbox)
	if rrAgentInbox.Code != http.StatusOK {
		t.Fatalf("agent inbox status = %d, body=%s", rrAgentInbox.Code, rrAgentInbox.Body.String())
	}
	if !strings.Contains(rrAgentInbox.Body.String(), "admin@human") {
		t.Fatalf("expected human message in agent scope=mine inbox, got: %s", rrAgentInbox.Body.String())
	}

	// Scenario 3b: GET /api/v1/inbox?scope=mine от имени человека (cookie) включает сообщение агента.
	reqHumanInbox := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?scope=mine&task_id="+task.ID, nil)
	reqHumanInbox.AddCookie(adminCookie)
	rrHumanInbox := httptest.NewRecorder()
	srv.ServeHTTP(rrHumanInbox, reqHumanInbox)
	if rrHumanInbox.Code != http.StatusOK {
		t.Fatalf("human inbox status = %d, body=%s", rrHumanInbox.Code, rrHumanInbox.Body.String())
	}
	if !strings.Contains(rrHumanInbox.Body.String(), "agy@sdd-harness/feat-mail") {
		t.Fatalf("expected agent message in human scope=mine inbox, got: %s", rrHumanInbox.Body.String())
	}

	// Scenario 5: GET /tasks/{T} отображает From/To и опцию активного агента в списке «Кому».
	reqThread := httptest.NewRequest(http.MethodGet, "/tasks/"+task.ID, nil)
	reqThread.AddCookie(adminCookie)
	rrThread := httptest.NewRecorder()
	srv.ServeHTTP(rrThread, reqThread)
	if rrThread.Code != http.StatusOK {
		t.Fatalf("GET /tasks/{id} status = %d", rrThread.Code)
	}
	html := rrThread.Body.String()
	for _, want := range []string{
		"agy@sdd-harness/feat-mail",
		"admin@human",
		`data-option-value="agy@sdd-harness/feat-mail"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("expected %q in /tasks/{id} HTML", want)
		}
	}
}
