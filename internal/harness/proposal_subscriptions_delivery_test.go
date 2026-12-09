package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestDaemonDeliversHumanReplyAndProposalApprovedToAllTaskSessions(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	wtBusy := t.TempDir()
	wtIdle := t.TempDir()
	_ = os.Mkdir(filepath.Join(wtBusy, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(wtBusy, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.Mkdir(filepath.Join(wtIdle, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(wtIdle, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	taskID := "11111111-1111-1111-1111-111111111111"

	eng.mu.Lock()
	eng.sessions[wtBusy] = &SessionBinding{
		WorktreeRoot:  wtBusy,
		ActorID:       "admin",
		TaskID:        taskID,
		SessionID:     "sess-busy",
		LastAgentKind: hookwire.AgentAgy,
		IsBusy:        true,
	}
	eng.sessions[wtIdle] = &SessionBinding{
		WorktreeRoot:        wtIdle,
		ActorID:             "admin",
		TaskID:              taskID,
		SessionID:           "sess-idle",
		LastAgentKind:       hookwire.AgentCodex,
		AgentConversationID: "conv-idle",
		IsBusy:              false,
	}
	eng.mu.Unlock()

	driver := &spyWakeDriver{}
	wr := NewWakeRouter([]WakeDriver{driver}, 10*time.Millisecond, time.Second, nil)
	d := &Daemon{engine: eng, wakeRouter: wr}
	ctx := context.Background()

	// 1. Human reply without recipient_session_id -> busy gets PendingNotices, idle gets WakeRouter.Dispatch, no raw body leak.
	ev := contracts.Event{
		Seq:      10,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-1",
		Summary:  "Task SDD-1 reply from admin@human to team@all",
		Payload: map[string]any{
			"task_id":         taskID,
			"author_actor_id": "admin",
			"author_kind":     "human",
			"from_address":    "admin@human",
			"to_address":      "team@all",
			"kind":            "reply",
			"thread_path":     "/tasks/" + taskID,
		},
	}
	if err := d.ApplyEventEffectsDurably(ctx, ev); err != nil {
		t.Fatalf("ApplyEventEffectsDurably human reply: %v", err)
	}

	eng.mu.Lock()
	busyNotices := append([]string(nil), eng.sessions[wtBusy].PendingNotices...)
	eng.mu.Unlock()
	if len(busyNotices) == 0 {
		t.Fatalf("expected PendingNotices for busy session")
	}
	if strings.Contains(busyNotices[0], "CONFIDENTIAL") {
		t.Fatalf("unexpected raw body in notice: %s", busyNotices[0])
	}
	time.Sleep(40 * time.Millisecond)
	woken := driver.snapshot()
	if len(woken) != 1 || woken[0].SessionID != "sess-idle" {
		t.Fatalf("expected sess-idle woken via WakeRouter, got %+v", woken)
	}

	// 2. proposal.approved -> delivers metadata-only L0 notice to task sessions.
	driver.mu.Lock()
	driver.targets = nil
	driver.mu.Unlock()
	time.Sleep(15 * time.Millisecond)

	evProp := contracts.Event{
		Seq:      11,
		Kind:     contracts.EventProposalApproved,
		EntityID: "prop-1",
		Payload: map[string]any{
			"proposal_id":          "prop-1",
			"proposal_kind":        "spec_delta",
			"task_id":              taskID,
			"ticket_key":           "SDD-42",
			"author_actor_id":      "admin",
			"subscriber_addresses": []any{"admin@human"},
		},
	}
	if err := d.ApplyEventEffectsDurably(ctx, evProp); err != nil {
		t.Fatalf("ApplyEventEffectsDurably proposal.approved: %v", err)
	}
	eng.mu.Lock()
	busyNotices2 := append([]string(nil), eng.sessions[wtBusy].PendingNotices...)
	eng.mu.Unlock()
	foundPropNotice := false
	for _, n := range busyNotices2 {
		if strings.Contains(n, "[proposal.approved]") && strings.Contains(n, "SDD-42") {
			foundPropNotice = true
		}
	}
	if !foundPropNotice {
		t.Fatalf("expected proposal.approved notice in busy PendingNotices, got %+v", busyNotices2)
	}
	time.Sleep(40 * time.Millisecond)
	woken = driver.snapshot()
	if len(woken) != 1 || woken[0].SessionID != "sess-idle" {
		t.Fatalf("expected sess-idle woken on proposal.approved, got %+v", woken)
	}

	// 3. Anti-loop: agent status_note does NOT wake.
	driver.mu.Lock()
	driver.targets = nil
	driver.mu.Unlock()
	time.Sleep(15 * time.Millisecond)

	evAgentNote := contracts.Event{
		Seq:      12,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-2",
		Payload: map[string]any{
			"task_id":         taskID,
			"author_actor_id": "admin",
			"author_kind":     "agent",
			"kind":            "status_note",
		},
	}
	_ = d.ApplyEventEffectsDurably(ctx, evAgentNote)
	time.Sleep(30 * time.Millisecond)
	if got := driver.snapshot(); len(got) != 0 {
		t.Fatalf("expected no wake for agent status_note, got %+v", got)
	}
}
