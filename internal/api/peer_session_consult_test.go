package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestPeerSessionConsultAPIAndSSE(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	if err := st.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev1-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(ctx, store.CreateTaskInput{Title: "Peer API", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})

	postMsg := func(sessionID, execKind string, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer dev1-tok")
		req.Header.Set("Content-Type", "application/json")
		if execKind != "" {
			req.Header.Set("X-Executor-Kind", execKind)
		}
		if sessionID != "" {
			req.Header.Set("X-Agent-Kind", "agy")
			req.Header.Set("X-Agent-Session", sessionID)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Self-consult той же сессии -> 422.
	rrSelf := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-a",
		"recipient_worktree_key": "repo/feat/a",
		"kind":                   "consult",
		"body_markdown":          "self consult",
	})
	if rrSelf.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for self-consult, got %d: %s", rrSelf.Code, rrSelf.Body.String())
	}

	// 2. Fail-closed блокировка секрета -> 422.
	rrSecret := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-b",
		"recipient_worktree_key": "repo/feat/b",
		"kind":                   "consult",
		"body_markdown":          "token ghp_1234567890abcdef1234567890abcdef1234",
	})
	if rrSecret.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in consult body, got %d: %s", rrSecret.Code, rrSecret.Body.String())
	}

	// 3. Межсессионный consult (sess-a -> sess-b) -> 200 + metadata-only SSE без сырого текста.
	secretBodyMarker := "UNIQUE_PRIVATE_CONSULT_TEXT_9981"
	rr1 := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-b",
		"recipient_worktree_key": "repo/feat/b",
		"kind":                   "consult",
		"body_markdown":          secretBodyMarker,
	})
	if rr1.Code != http.StatusOK {
		t.Fatalf("expected 200 for peer consult, got %d: %s", rr1.Code, rr1.Body.String())
	}
	var resp1 struct {
		Message struct {
			ID                   string `json:"id"`
			RecipientSessionID   string `json:"recipient_session_id"`
			RecipientWorktreeKey string `json:"recipient_worktree_key"`
		} `json:"message"`
	}
	if err := json.Unmarshal(rr1.Body.Bytes(), &resp1); err != nil || resp1.Message.ID == "" {
		t.Fatalf("decode resp1: %v body=%s", err, rr1.Body.String())
	}
	if resp1.Message.RecipientSessionID != "sess-b" || resp1.Message.RecipientWorktreeKey != "repo/feat/b" {
		t.Fatalf("unexpected recipient fields: %+v", resp1.Message)
	}

	// 4. Адресные reply (ходы 2, 3, 4) проходят, 5-й отклоняется с 409 peer_consult_turn_limit_reached.
	parentID := resp1.Message.ID
	for turn := 2; turn <= 4; turn++ {
		fromSess, toSess, toWT := "sess-b", "sess-a", "repo/feat/a"
		if turn%2 == 1 {
			fromSess, toSess, toWT = "sess-a", "sess-b", "repo/feat/b"
		}
		rr := postMsg(fromSess, "agent", map[string]any{
			"parent_id":              parentID,
			"recipient_actor_id":     "dev-1",
			"recipient_session_id":   toSess,
			"recipient_worktree_key": toWT,
			"kind":                   "reply",
			"body_markdown":          "peer reply body",
		})
		if rr.Code != http.StatusOK {
			t.Fatalf("turn %d failed: %d %s", turn, rr.Code, rr.Body.String())
		}
		var r struct {
			Message struct {
				ID string `json:"id"`
			} `json:"message"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		parentID = r.Message.ID
	}

	rr5 := postMsg("sess-a", "agent", map[string]any{
		"parent_id":              parentID,
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-b",
		"recipient_worktree_key": "repo/feat/b",
		"kind":                   "reply",
		"body_markdown":          "turn 5 blocked",
	})
	if rr5.Code != http.StatusConflict || !strings.Contains(rr5.Body.String(), "peer_consult_turn_limit_reached") {
		t.Fatalf("expected 409 peer_consult_turn_limit_reached on turn 5, got %d: %s", rr5.Code, rr5.Body.String())
	}

	// 5. Проверяем SSE-события: zero-PII (без secretBodyMarker), но с recipient_session_id и recipient_worktree_key.
	events, err := st.ListEventsSince(ctx, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var msgEvents int
	for _, ev := range events {
		if ev.Kind != contracts.EventTaskMessagePosted {
			continue
		}
		msgEvents++
		rawEv, _ := json.Marshal(ev)
		if strings.Contains(string(rawEv), secretBodyMarker) {
			t.Fatalf("SSE event leaked raw body_markdown: %s", string(rawEv))
		}
		if ev.Payload["recipient_session_id"] == "" || ev.Payload["recipient_worktree_key"] == "" || ev.Payload["message_id"] == "" {
			t.Fatalf("SSE event missing session addressing metadata: %+v", ev.Payload)
		}
	}
	if msgEvents != 4 {
		t.Fatalf("expected 4 metadata-only task_message.posted events (1 consult + 3 addressed replies), got %d", msgEvents)
	}

	// 6. Обычный reply без recipient_session_id от человека не эмитит SSE и сбрасывает лимит ходов.
	rrHuman := postMsg("", "human", map[string]any{
		"parent_id":     parentID,
		"kind":          "reply",
		"body_markdown": "Human guidance",
	})
	if rrHuman.Code != http.StatusOK {
		t.Fatalf("human reply failed: %d %s", rrHuman.Code, rrHuman.Body.String())
	}
	var rHuman struct {
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
	}
	_ = json.Unmarshal(rrHuman.Body.Bytes(), &rHuman)

	eventsAfterHuman, _ := st.ListEventsSince(ctx, 0, 50)
	var afterCount int
	for _, ev := range eventsAfterHuman {
		if ev.Kind == contracts.EventTaskMessagePosted {
			afterCount++
		}
	}
	if afterCount != 5 {
		t.Fatalf("human reply must emit metadata-only waking SSE for subscribed/active task agents, got %d events", afterCount)
	}

	rrAfterHuman := postMsg("sess-a", "agent", map[string]any{
		"parent_id":              rHuman.Message.ID,
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-b",
		"recipient_worktree_key": "repo/feat/b",
		"kind":                   "reply",
		"body_markdown":          "Agent turn after human reset",
	})
	if rrAfterHuman.Code != http.StatusOK {
		t.Fatalf("expected agent turn after human reply to succeed, got %d: %s", rrAfterHuman.Code, rrAfterHuman.Body.String())
	}

	// 7. Невалидные recipient_session_id и recipient_worktree_key -> 422.
	rrBadSess := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":   "dev-1",
		"recipient_session_id": "bad session with spaces!!!",
		"kind":                 "consult",
		"body_markdown":        "bad session",
	})
	if rrBadSess.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid recipient_session_id, got %d: %s", rrBadSess.Code, rrBadSess.Body.String())
	}
	rrBadWT := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":     "dev-1",
		"recipient_session_id":   "sess-b",
		"recipient_worktree_key": "/abs/host/path/forbidden",
		"kind":                   "consult",
		"body_markdown":          "bad worktree key",
	})
	if rrBadWT.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid recipient_worktree_key, got %d: %s", rrBadWT.Code, rrBadWT.Body.String())
	}

	// 8. Фильтр active leases по recipient_actor_id: не подхватывает чужой lease с тем же worktree_key.
	_ = st.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_, _ = st.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "repo/feat/shared",
		ActorID:     "dev-2",
		SessionID:   "sess-dev2-shared",
		Phase:       contracts.PhaseImplement,
		State:       "working",
	}, 2*time.Minute, false, false)
	rrMismatch := postMsg("sess-a", "agent", map[string]any{
		"recipient_actor_id":     "dev-1",
		"recipient_worktree_key": "repo/feat/shared",
		"kind":                   "consult",
		"body_markdown":          "should not bind dev-2 session when recipient_actor_id=dev-1",
	})
	if rrMismatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 (self-consult without dev-1 session match), got %d: %s", rrMismatch.Code, rrMismatch.Body.String())
	}
}
