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

func TestApproveProposalCreatesTaskAndPublishesEvent(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	adminTok := "tok-admin-prop"
	devTok := "tok-dev-prop"
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken(adminTok), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken(devTok), Active: true})

	sc, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	srv, _ := NewRouter(Dependencies{Repo: repo, OV: identityFakeOV{}, Scanner: sc})

	// Scenario 1: spec_delta approval creates exactly 1 task, links both ways, subscribes author+reviewer, emits metadata-only proposal.approved.
	secretBody := "Detailed architecture delta body without secrets"
	pr1, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalSpecDelta, "Add subscriptions", secretBody)
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}

	approveOnce := func() map[string]any {
		body, _ := json.Marshal(map[string]any{"expected_sha256": pr1.BlobSHA256})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/proposals/"+pr1.ID+"/approve", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("approve status=%d body=%s", rr.Code, rr.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return out
	}

	_ = approveOnce()
	_ = approveOnce() // idempotent repeat

	tasks, err := repo.ListTasks(ctx, store.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected exactly 1 task created from spec_delta, got %d", len(tasks))
	}
	t1 := tasks[0]
	if t1.SourceProposalID != pr1.ID {
		t.Fatalf("expected task.SourceProposalID=%s, got %s", pr1.ID, t1.SourceProposalID)
	}
	gotPr1, err := repo.GetProposal(ctx, pr1.ID)
	if err != nil || gotPr1.TaskUUID != t1.ID {
		t.Fatalf("expected proposal.TaskUUID=%s, got %+v", t1.ID, gotPr1)
	}
	subs, err := repo.ListTaskSubscriptions(ctx, t1.ID)
	if err != nil {
		t.Fatalf("list subs: %v", err)
	}
	hasDev, hasAdmin := false, false
	for _, s := range subs {
		if s.SubscriberAddress == "dev-1@human" {
			hasDev = true
		}
		if s.SubscriberAddress == "admin@human" {
			hasAdmin = true
		}
	}
	if !hasDev || !hasAdmin {
		t.Fatalf("expected dev-1@human and admin@human subscribed, got %+v", subs)
	}

	events, err := repo.ListEventsSince(ctx, 0, 100)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	foundApprovedEv := false
	for _, ev := range events {
		if ev.Kind == contracts.EventProposalApproved && ev.EntityID == pr1.ID {
			foundApprovedEv = true
			rawEv, _ := json.Marshal(ev)
			if strings.Contains(string(rawEv), secretBody) {
				t.Fatalf("proposal.approved event leaked raw body: %s", string(rawEv))
			}
			if ev.Payload["task_id"] != t1.ID {
				t.Fatalf("expected payload.task_id=%s, got %v", t1.ID, ev.Payload["task_id"])
			}
		}
	}
	if !foundApprovedEv {
		t.Fatalf("expected proposal.approved event in event log")
	}

	// Scenario 2: note (context_note) does NOT create a task automatically.
	pr2, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalNote, "Context note", "Just a note")
	if err != nil {
		t.Fatalf("create note proposal: %v", err)
	}
	body2, _ := json.Marshal(map[string]any{"expected_sha256": pr2.BlobSHA256})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/proposals/"+pr2.ID+"/approve", bytes.NewReader(body2))
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	req2.Header.Set("Content-Type", "application/json")
	rr2 := httptest.NewRecorder()
	srv.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("approve note status=%d body=%s", rr2.Code, rr2.Body.String())
	}
	tasksAfterNote, _ := repo.ListTasks(ctx, store.TaskFilter{})
	if len(tasksAfterNote) != 1 {
		t.Fatalf("expected note proposal not to create task, got %d tasks", len(tasksAfterNote))
	}
}

func TestTaskSubscriptionsAutoManualUIAndInboxMine(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	adminTok := "tok-admin-sub"
	aliceTok := "tok-alice-sub"
	bobTok := "tok-bob-sub"
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken(adminTok), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "alice", Name: "Alice", Role: contracts.RoleMember, TokenHash: store.HashToken(aliceTok), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "bob", Name: "Bob", Role: contracts.RoleMember, TokenHash: store.HashToken(bobTok), Active: true})

	sc, err := security.NewScanner()
	if err != nil {
		t.Fatalf("new scanner: %v", err)
	}
	srv, _ := NewRouter(Dependencies{Repo: repo, Scanner: sc})

	// 1. Create task as admin -> auto-subscribes admin@human.
	createBody, _ := json.Marshal(map[string]any{"title": "Sub task"})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(createBody))
	reqCreate.Header.Set("Authorization", "Bearer "+adminTok)
	reqCreate.Header.Set(HeaderExecutorKind, contracts.ExecutorHuman)
	reqCreate.Header.Set("Content-Type", "application/json")
	rrCreate := httptest.NewRecorder()
	srv.ServeHTTP(rrCreate, reqCreate)
	if rrCreate.Code != http.StatusOK && rrCreate.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", rrCreate.Code, rrCreate.Body.String())
	}
	var createdResp contracts.Task
	_ = json.Unmarshal(rrCreate.Body.Bytes(), &createdResp)
	taskID := createdResp.ID

	// 2. Lease heartbeat for agy@sdd-harness/feat-sub -> auto-subscribes agent.
	hbBody, _ := json.Marshal(map[string]any{
		"worktree_key": "sdd-harness/feat-sub",
		"agent_kind":   "agy",
		"session_id":   "sess-a",
		"task_id":      taskID,
	})
	reqHB := httptest.NewRequest(http.MethodPost, "/api/v1/leases/heartbeat", bytes.NewReader(hbBody))
	reqHB.Header.Set("Authorization", "Bearer "+adminTok)
	reqHB.Header.Set("Content-Type", "application/json")
	rrHB := httptest.NewRecorder()
	srv.ServeHTTP(rrHB, reqHB)
	if rrHB.Code != http.StatusOK {
		t.Fatalf("heartbeat status=%d body=%s", rrHB.Code, rrHB.Body.String())
	}

	// 3. Alice posts message -> auto-subscribes alice@human.
	msgBody, _ := json.Marshal(map[string]any{
		"kind":          "reply",
		"to_address":    "team@all",
		"body_markdown": "Hello everyone in thread",
	})
	reqMsg := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+taskID+"/messages", bytes.NewReader(msgBody))
	reqMsg.Header.Set("Authorization", "Bearer "+aliceTok)
	reqMsg.Header.Set(HeaderExecutorKind, contracts.ExecutorHuman)
	reqMsg.Header.Set("Content-Type", "application/json")
	rrMsg := httptest.NewRecorder()
	srv.ServeHTTP(rrMsg, reqMsg)
	if rrMsg.Code != http.StatusOK && rrMsg.Code != http.StatusCreated {
		t.Fatalf("post msg status=%d body=%s", rrMsg.Code, rrMsg.Body.String())
	}

	// Verify GET /api/v1/tasks/{T}/subscriptions has admin@human, agy@sdd-harness/feat-sub, alice@human.
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+taskID+"/subscriptions", nil)
	reqList.Header.Set("Authorization", "Bearer "+adminTok)
	rrList := httptest.NewRecorder()
	srv.ServeHTTP(rrList, reqList)
	if rrList.Code != http.StatusOK {
		t.Fatalf("list subs status=%d body=%s", rrList.Code, rrList.Body.String())
	}
	var listResp struct {
		Subscriptions []store.TaskSubscription `json:"subscriptions"`
	}
	_ = json.Unmarshal(rrList.Body.Bytes(), &listResp)
	addrSet := map[string]bool{}
	for _, s := range listResp.Subscriptions {
		addrSet[s.SubscriberAddress] = true
	}
	for _, want := range []string{"admin@human", "agy@sdd-harness/feat-sub", "alice@human"} {
		if !addrSet[want] {
			t.Fatalf("expected %s in subscriptions, got %+v", want, listResp.Subscriptions)
		}
	}

	// 4. Web UI manual subscribe & unsubscribe by bob with cookie + CSRF.
	bobCookieTok := "web-sess-bob"
	bobCSRF := "csrf-bob-123"
	_ = repo.CreateWebSession(ctx, contracts.WebSession{
		ID:         "ws-bob",
		ActorID:    "bob",
		CSRFToken:  bobCSRF,
		ExpiresAt:  time.Now().Add(time.Hour),
		CreatedAt:  time.Now(),
		LastSeenAt: time.Now(),
	}, store.HashToken(bobCookieTok))

	formSub := url.Values{"_csrf": {bobCSRF}, "action": {"subscribe"}}
	reqUISub := httptest.NewRequest(http.MethodPost, "/tasks/"+taskID+"/subscription", strings.NewReader(formSub.Encode()))
	reqUISub.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqUISub.AddCookie(&http.Cookie{Name: SessionCookieName, Value: bobCookieTok})
	rrUISub := httptest.NewRecorder()
	srv.ServeHTTP(rrUISub, reqUISub)
	if rrUISub.Code != http.StatusSeeOther {
		t.Fatalf("UI subscribe status=%d body=%s", rrUISub.Code, rrUISub.Body.String())
	}
	subsAfterBob, _ := repo.ListTaskSubscriptions(ctx, taskID)
	foundBob := false
	for _, s := range subsAfterBob {
		if s.SubscriberAddress == "bob@human" {
			foundBob = true
		}
	}
	if !foundBob {
		t.Fatalf("expected bob@human subscribed via UI, got %+v", subsAfterBob)
	}

	// Unsubscribe bob via UI.
	formUnsub := url.Values{"_csrf": {bobCSRF}, "action": {"unsubscribe"}}
	reqUIUnsub := httptest.NewRequest(http.MethodPost, "/tasks/"+taskID+"/subscription", strings.NewReader(formUnsub.Encode()))
	reqUIUnsub.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqUIUnsub.AddCookie(&http.Cookie{Name: SessionCookieName, Value: bobCookieTok})
	rrUIUnsub := httptest.NewRecorder()
	srv.ServeHTTP(rrUIUnsub, reqUIUnsub)
	if rrUIUnsub.Code != http.StatusSeeOther {
		t.Fatalf("UI unsubscribe status=%d", rrUIUnsub.Code)
	}
	subsAfterBobUnsub, _ := repo.ListTaskSubscriptions(ctx, taskID)
	for _, s := range subsAfterBobUnsub {
		if s.SubscriberAddress == "bob@human" {
			t.Fatalf("expected bob@human unsubscribed")
		}
	}

	// 5. Scenario: Human reply (team@all) appears in GET /api/v1/inbox?scope=mine for BOTH subscribed agents.
	_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
		TaskID:            taskID,
		SubscriberAddress: "codex@sdd-harness/feat-b",
		ActorID:           "admin",
		SessionID:         "sess-b",
		WorktreeKey:       "sdd-harness/feat-b",
		Source:            store.TaskSubscriptionSourceManual,
	})
	_, _ = repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat-b",
		ActorID:     "admin",
		AgentKind:   "codex",
		SessionID:   "sess-b",
		TaskID:      taskID,
	}, 5*time.Minute, false, true)

	for _, tc := range []struct {
		agentKind string
		sessionID string
	}{
		{"agy", "sess-a"},
		{"codex", "sess-b"},
	} {
		reqInbox := httptest.NewRequest(http.MethodGet, "/api/v1/inbox?scope=mine", nil)
		reqInbox.Header.Set("Authorization", "Bearer "+adminTok)
		reqInbox.Header.Set(HeaderExecutorKind, contracts.ExecutorAgent)
		reqInbox.Header.Set(HeaderAgentKind, tc.agentKind)
		reqInbox.Header.Set(HeaderAgentSession, tc.sessionID)
		rrInbox := httptest.NewRecorder()
		srv.ServeHTTP(rrInbox, reqInbox)
		if rrInbox.Code != http.StatusOK {
			t.Fatalf("inbox %s status=%d body=%s", tc.sessionID, rrInbox.Code, rrInbox.Body.String())
		}
		if !strings.Contains(rrInbox.Body.String(), taskID) {
			t.Fatalf("expected human reply in scope=mine for agent %s (%s), got: %s", tc.agentKind, tc.sessionID, rrInbox.Body.String())
		}
	}
}
