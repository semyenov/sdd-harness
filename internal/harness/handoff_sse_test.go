package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestDaemonHandlesHandoffConsultAndDraftAnswerSSE(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	wt := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wt, ".git"), 0o755)
	wt1 := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wt1, ".git"), 0o755)
	eng.RegisterSession(SessionBinding{
		SessionID:    "sess-dev2",
		ActorID:      "dev-2",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "wave4",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})
	eng.RegisterSession(SessionBinding{
		SessionID:    "sess-dev1",
		ActorID:      "dev-1",
		WorktreeRoot: wt1,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "wave4",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})

	d := &Daemon{
		engine: eng,
	}

	turnNotice := func() string {
		res := eng.Handle(context.Background(), hookwire.Request{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventBeforeTurn,
			SessionID: "sess-dev2",
			CWD:       wt,
		})
		return res.InjectContext
	}

	// 1. Open handoff notifies to_actor_id (dev-2) without leaking raw summary.
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:      10,
		Kind:     contracts.EventTaskHandoffUpdated,
		EntityID: "h-123",
		Payload: map[string]any{
			"handoff_id":    "h-123",
			"task_id":       "t-1",
			"status":        "open",
			"from_actor_id": "dev-1",
			"to_actor_id":   "dev-2",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(handoff open): %v", err)
	}
	if got := turnNotice(); !strings.Contains(got, "HANDOFF open h-123") || !strings.Contains(got, "dev-1->dev-2") {
		t.Fatalf("expected HANDOFF notice for dev-2, got %q", got)
	}

	// 2. Consult event notifies recipient with hop count and without raw body.
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:      11,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "m-consult-1",
		Payload: map[string]any{
			"task_id":            "t-1",
			"kind":               "consult",
			"hop_count":          2,
			"author_actor_id":    "dev-1",
			"recipient_actor_id": "dev-2",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(consult): %v", err)
	}
	if got := turnNotice(); !strings.Contains(got, "CONSULT (hop 2/2)") {
		t.Fatalf("expected CONSULT (hop 2/2) notice, got %q", got)
	}

	// 3. Draft answer event notifies signer with L2 signoff label.
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:      12,
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: "m-draft-1",
		Payload: map[string]any{
			"task_id":            "t-1",
			"kind":               "draft_answer",
			"author_actor_id":    "dev-1",
			"recipient_actor_id": "dev-2",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably(draft_answer): %v", err)
	}
	if got := turnNotice(); !strings.Contains(got, "DRAFT ANSWER (L2 signoff)") {
		t.Fatalf("expected DRAFT ANSWER (L2 signoff) notice, got %q", got)
	}
}
