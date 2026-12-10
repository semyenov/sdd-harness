package notice

import (
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestSanitizeHelpers(t *testing.T) {
	t.Parallel()

	if got := SanitizeToken("  hello\nworld\t!  ", 8); got != "hello wo" {
		t.Fatalf("SanitizeToken got %q", got)
	}
	if got := SanitizeSafeIdentifier("task_1/a-b.c;rm -rf", 64); got != "task_1/a-b.crm-rf" {
		t.Fatalf("SanitizeSafeIdentifier got %q", got)
	}
}

func TestExtractHelpers(t *testing.T) {
	t.Parallel()

	ev := contracts.Event{
		Payload: map[string]any{
			"targets": []any{" a ", "b", "a", ""},
			"hop":     float64(2),
		},
	}
	got := ExtractEventStringSlice(ev, "targets")
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("ExtractEventStringSlice got %v", got)
	}
	if n := ExtractEventInt(ev, "hop", 1); n != 2 {
		t.Fatalf("ExtractEventInt got %d, want 2", n)
	}
	if n := ExtractEventInt(ev, "missing", 5); n != 5 {
		t.Fatalf("ExtractEventInt fallback got %d, want 5", n)
	}
}

func TestFormatNotices(t *testing.T) {
	t.Parallel()

	ap := FormatActionPageNotice(contracts.Event{
		EntityID: "page-1",
		Payload: map[string]any{
			"actor_id":          "alice",
			"selected_ids":      []string{"approve"},
			"gate_level":        "L2",
			"annotations_count": 2,
		},
	})
	if !strings.Contains(ap, "Action page page-1 answered by alice selected=[approve] gate=L2 annotations=2") {
		t.Fatalf("unexpected action page notice: %q", ap)
	}

	tm := FormatTaskMessageNotice(contracts.Event{
		Payload: map[string]any{
			"task_id":         "SDD-58",
			"kind":            "consult",
			"hop_count":       2,
			"author_actor_id": "bob",
		},
	})
	if !strings.Contains(tm, "CONSULT (hop 2/2) for SDD-58 from bob") {
		t.Fatalf("unexpected task message notice: %q", tm)
	}

	pc := FormatPeerConsultNotice(contracts.Event{
		EntityID: "msg-9",
		Payload:  map[string]any{"task_id": "SDD-58", "author_worktree_key": "wt-1"},
	})
	if !strings.Contains(pc, "Peer consult [msg=msg-9, task=SDD-58] from wt-1") {
		t.Fatalf("unexpected peer consult notice: %q", pc)
	}

	ho := FormatTaskHandoffNotice(contracts.Event{
		EntityID: "ho-1",
		Payload:  map[string]any{"task_id": "SDD-58", "status": "accepted", "from_actor_id": "a", "to_actor_id": "b"},
	})
	if !strings.Contains(ho, "HANDOFF accepted ho-1 a->b") {
		t.Fatalf("unexpected handoff notice: %q", ho)
	}

	wf := FormatWorkflowDecisionNotice(contracts.Event{
		EntityID: "SDD-58",
		Revision: 3,
		Payload:  map[string]any{"action": "approve"},
	})
	if !strings.Contains(wf, "Workflow decision (approve) recorded for task SDD-58 (rev=3;") {
		t.Fatalf("unexpected workflow notice: %q", wf)
	}
}
