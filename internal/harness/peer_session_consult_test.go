package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type spyPeerWakeDriver struct {
	mu      sync.Mutex
	calls   []WakeSignal
	targets []WakeTarget
}

func (s *spyPeerWakeDriver) Name() string { return "spy-peer" }

func (s *spyPeerWakeDriver) Supports(target WakeTarget) bool {
	return strings.TrimSpace(target.SessionID) != "" || strings.TrimSpace(target.ConversationID) != ""
}

func (s *spyPeerWakeDriver) Wake(_ context.Context, target WakeTarget, sig WakeSignal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, sig)
	s.targets = append(s.targets, target)
	return nil
}

func (s *spyPeerWakeDriver) snapshot() ([]WakeSignal, []WakeTarget) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]WakeSignal(nil), s.calls...), append([]WakeTarget(nil), s.targets...)
}

func TestHarnessPeerConsultDualModeWorkingVsIdle(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	wtA := t.TempDir()
	wtB := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wtA, ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(wtB, ".git"), 0o755)

	eng.RegisterSession(SessionBinding{
		SessionID:           "sess-a",
		AgentConversationID: "sess-a",
		LastHookSessionID:   "sess-a",
		LastAgentKind:       hookwire.AgentAgy,
		ActorID:             "dev-1",
		RepoName:            "sdd-harness",
		Branch:              "feat/a",
		WorktreeRoot:        wtA,
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "a",
		SpecSHA256:          "sha-a",
		SpecApproved:        true,
		IsBusy:              true,
	})
	eng.RegisterSession(SessionBinding{
		SessionID:           "sess-b",
		AgentConversationID: "sess-b",
		LastHookSessionID:   "sess-b",
		LastAgentKind:       hookwire.AgentAgy,
		ActorID:             "dev-1",
		RepoName:            "sdd-harness",
		Branch:              "feat/b",
		WorktreeRoot:        wtB,
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "b",
		SpecSHA256:          "sha-b",
		SpecApproved:        true,
		IsBusy:              true, // working
	})

	spy := &spyPeerWakeDriver{}
	wr := NewWakeRouter([]WakeDriver{spy}, 50*time.Millisecond, 2*time.Second, nil)
	d := &Daemon{
		engine:     eng,
		wakeRouter: wr,
	}

	// 1. Working target (IsBusy=true): буферизуется L0-подсказка в BeforeTurn, WakeRouter НЕ вызывается, sess-a не получает уведомление.
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:      50,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-1",
		Payload: map[string]any{
			"message_id":             "msg-1",
			"task_id":                "task-1",
			"kind":                   "consult",
			"author_actor_id":        "dev-1",
			"author_session":         "sess-a",
			"recipient_actor_id":     "dev-1",
			"recipient_session_id":   "sess-b",
			"recipient_worktree_key": "sdd-harness/feat/b",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(working): %v", err)
	}
	wr.Wait()
	if calls, _ := spy.snapshot(); len(calls) != 0 {
		t.Fatalf("expected 0 wake calls for working session, got %d", len(calls))
	}

	// sess-a не должна получить свое же уведомление.
	respA := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "sess-a",
		CWD:       wtA,
	})
	if strings.Contains(respA.InjectContext, "Peer consult [msg=msg-1") {
		t.Fatalf("originating sess-a must not receive peer consult notice: %s", respA.InjectContext)
	}

	// sess-b получает однострочную L0-подсказку в BeforeTurn.
	respB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "sess-b",
		CWD:       wtB,
	})
	if !strings.Contains(respB.InjectContext, "Peer consult [msg=msg-1, task=task-1]") ||
		!strings.Contains(respB.InjectContext, "ctx agent mail list --task-id task-1") {
		t.Fatalf("expected peer consult L0 notice in sess-b BeforeTurn, got: %s", respB.InjectContext)
	}

	// 2. Idle target (IsBusy=false): WakeRouter вызывается 1 раз с kind="peer_consult", повтор seq=77 дедуплицируется.
	eng.mu.Lock()
	for _, s := range eng.sessions {
		if s.SessionID == "sess-b" {
			s.IsBusy = false
		}
	}
	eng.mu.Unlock()

	idleEv := contracts.Event{
		Seq:      77,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-2",
		Payload: map[string]any{
			"message_id":             "msg-2",
			"task_id":                "task-2",
			"kind":                   "consult",
			"author_actor_id":        "dev-1",
			"author_session":         "sess-a",
			"recipient_actor_id":     "dev-1",
			"recipient_session_id":   "sess-b",
			"recipient_worktree_key": "sdd-harness/feat/b",
		},
	}
	if err := d.ApplyEventEffectsDurably(context.Background(), idleEv); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(idle 1): %v", err)
	}
	if err := d.ApplyEventEffectsDurably(context.Background(), idleEv); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(idle dup): %v", err)
	}
	wr.Wait()

	calls, targets := spy.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected exactly 1 deduplicated wake call for idle session, got %d", len(calls))
	}
	if calls[0].Kind != "peer_consult" || calls[0].TaskID != "task-2" || calls[0].EntityID != "msg-2" || calls[0].EventSeq != 77 {
		t.Fatalf("unexpected WakeSignal: %+v", calls[0])
	}
	if targets[0].SessionID != "sess-b" {
		t.Fatalf("expected wake target sess-b, got %+v", targets[0])
	}

	// 3. Fallback по recipient_worktree_key соблюдает recipient_actor_id и пропускает LeaseReleased=true.
	if idle, matched := eng.DeliverPeerConsultNotice("Peer consult wrong actor", "dev-2", "", "sdd-harness/feat/b", "sess-a"); matched || len(idle) != 0 {
		t.Fatalf("expected no match for wrong recipient_actor_id, got matched=%v idle=%d", matched, len(idle))
	}
	eng.mu.Lock()
	for _, s := range eng.sessions {
		if s.SessionID == "sess-b" {
			s.LeaseReleased = true
		}
	}
	eng.mu.Unlock()
	if idle, matched := eng.DeliverPeerConsultNotice("Peer consult released", "dev-1", "sess-b", "sdd-harness/feat/b", "sess-a"); matched || len(idle) != 0 {
		t.Fatalf("expected no match for LeaseReleased session, got matched=%v idle=%d", matched, len(idle))
	}

	// 4. buildWakeSignal при пустом task_id использует fallback `ctx agent mail inbox`.
	sigNoTask := buildWakeSignal(contracts.Event{
		Seq:      88,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-notask",
		Payload: map[string]any{
			"message_id":           "msg-notask",
			"kind":                 "consult",
			"recipient_session_id": "sess-b",
		},
	})
	if sigNoTask.Kind != "peer_consult" || !strings.Contains(sigNoTask.Hint, "ctx agent mail inbox") || strings.Contains(sigNoTask.Hint, "--task-id") {
		t.Fatalf("expected inbox fallback hint when task_id empty, got: %+v", sigNoTask)
	}
}
