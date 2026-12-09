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

type spyWakeDriver struct {
	mu      sync.Mutex
	targets []WakeTarget
}

func (s *spyWakeDriver) Name() string               { return "spy" }
func (s *spyWakeDriver) Supports(t WakeTarget) bool { return t.SessionID != "" }
func (s *spyWakeDriver) Wake(_ context.Context, t WakeTarget, _ WakeSignal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.targets = append(s.targets, t)
	return nil
}
func (s *spyWakeDriver) snapshot() []WakeTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WakeTarget, len(s.targets))
	copy(out, s.targets)
	return out
}

func TestDaemonDeliversHumanMailToSameActorAgentSessions(t *testing.T) {
	engine, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	busyDir := t.TempDir()
	idleDir := t.TempDir()
	_ = os.Mkdir(filepath.Join(busyDir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(busyDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.Mkdir(filepath.Join(idleDir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(idleDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

	engine.RegisterSession(SessionBinding{
		SessionID:           "sess-busy",
		ActorID:             "admin",
		WorktreeRoot:        busyDir,
		TaskID:              "task-1",
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "agent-mail-addressing",
		SpecSHA256:          "sha-spec-1",
		SpecApproved:        true,
		IsBusy:              true,
		LastAgentKind:       hookwire.AgentAgy,
		AgentConversationID: "sess-busy",
	})
	engine.RegisterSession(SessionBinding{
		SessionID:           "sess-idle",
		ActorID:             "admin",
		WorktreeRoot:        idleDir,
		TaskID:              "task-1",
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "agent-mail-addressing",
		SpecSHA256:          "sha-spec-1",
		SpecApproved:        true,
		IsBusy:              false,
		LastAgentKind:       hookwire.AgentAgy,
		AgentConversationID: "sess-idle",
	})

	driver := &spyWakeDriver{}
	wr := NewWakeRouter([]WakeDriver{driver}, 10*time.Millisecond, time.Second, nil)

	d := &Daemon{engine: engine, wakeRouter: wr}
	ctx := context.Background()

	// 1. Сообщение от человека admin@human к занятой сессии sess-busy того же actor_id="admin".
	evBusy := contracts.Event{
		Seq:      10,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-busy",
		Payload: map[string]any{
			"task_id":                "task-1",
			"kind":                   "reply",
			"author_kind":            contracts.ExecutorHuman,
			"author_actor_id":        "admin",
			"from_address":           "admin@human",
			"to_address":             "agy@sdd-harness/feat-busy",
			"recipient_kind":         contracts.MailRecipientAgent,
			"recipient_actor_id":     "admin",
			"recipient_session_id":   "sess-busy",
			"recipient_worktree_key": "sdd-harness/feat-busy",
		},
	}
	if err := d.ApplyEventEffectsDurably(ctx, evBusy); err != nil {
		t.Fatalf("ApplyEventEffectsDurably busy: %v", err)
	}

	resp := engine.Handle(ctx, hookwire.Request{
		Event:     hookwire.EventBeforeTurn,
		SessionID: "sess-busy",
		CWD:       busyDir,
	})
	if !strings.Contains(resp.InjectContext, "admin@human") {
		t.Fatalf("expected BeforeTurn InjectContext for sess-busy with admin@human, got: %q", resp.InjectContext)
	}

	// 2. Сообщение от человека admin@human к ожидающей сессии sess-idle того же actor_id="admin".
	evIdle := contracts.Event{
		Seq:      11,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-idle",
		Payload: map[string]any{
			"task_id":                "task-1",
			"kind":                   "question",
			"author_kind":            contracts.ExecutorHuman,
			"author_actor_id":        "admin",
			"from_address":           "admin@human",
			"to_address":             "agy@sdd-harness/feat-idle",
			"recipient_kind":         contracts.MailRecipientAgent,
			"recipient_actor_id":     "admin",
			"recipient_session_id":   "sess-idle",
			"recipient_worktree_key": "sdd-harness/feat-idle",
		},
	}
	if err := d.ApplyEventEffectsDurably(ctx, evIdle); err != nil {
		t.Fatalf("ApplyEventEffectsDurably idle: %v", err)
	}

	// WakeRouter.Dispatch запускает асинхронный wake; ждём короткий интервал.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if len(driver.snapshot()) >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	woken := driver.snapshot()
	if len(woken) != 1 || woken[0].SessionID != "sess-idle" {
		t.Fatalf("expected WakeRouter.Dispatch for sess-idle, got: %+v", woken)
	}

	// 3. Anti-loop: status_note от человека не будит агентов.
	evStatus := contracts.Event{
		Seq:      12,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "msg-status",
		Payload: map[string]any{
			"task_id":              "task-1",
			"kind":                 "status_note",
			"author_kind":          contracts.ExecutorHuman,
			"author_actor_id":      "admin",
			"recipient_actor_id":   "admin",
			"recipient_session_id": "sess-idle",
		},
	}
	if err := d.ApplyEventEffectsDurably(ctx, evStatus); err != nil {
		t.Fatalf("ApplyEventEffectsDurably status_note: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if len(driver.snapshot()) != 1 {
		t.Fatalf("status_note must not wake idle session, got woken=%+v", driver.snapshot())
	}
}
