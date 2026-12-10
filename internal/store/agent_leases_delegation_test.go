package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestAgentLeaseDelegationMetadataAndFilter(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st.nowFn = func() time.Time { return now }

	parent, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "wt-parent",
		ActorID:     "alice",
		AgentKind:   "agy",
		SessionID:   "sess-parent",
		Role:        "coordinator",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if err != nil {
		t.Fatalf("acquire parent: %v", err)
	}
	if parent.Role != "coordinator" {
		t.Fatalf("expected role=coordinator, got %q", parent.Role)
	}

	child, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:       "wt-child",
		ParentWorktreeKey: "wt-parent",
		ParentSessionID:   "sess-parent",
		Role:              "Spec-Writer",
		ActorID:           "alice",
		AgentKind:         "agy",
		SessionID:         "sess-child",
		Phase:             contracts.PhaseSpec,
		State:             AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if err != nil {
		t.Fatalf("acquire child: %v", err)
	}
	if child.ParentWorktreeKey != "wt-parent" || child.ParentSessionID != "sess-parent" || child.Role != "spec-writer" {
		t.Fatalf("unexpected child delegation fields: %+v", child)
	}

	// Same-owner heartbeat without repeating parent/role preserves them.
	refreshed, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "wt-child",
		ActorID:     "alice",
		AgentKind:   "agy",
		SessionID:   "sess-child",
		Phase:       contracts.PhaseSpec,
		State:       AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if err != nil {
		t.Fatalf("refresh child: %v", err)
	}
	if refreshed.ParentWorktreeKey != "wt-parent" || refreshed.Role != "spec-writer" {
		t.Fatalf("expected delegation metadata preserved on heartbeat, got %+v", refreshed)
	}

	// Filter by ParentWorktreeKey returns only children of wt-parent.
	children, err := st.ListAgentLeases(ctx, AgentLeaseFilter{
		ActiveOnly:        true,
		ParentWorktreeKey: "wt-parent",
	})
	if err != nil {
		t.Fatalf("list children: %v", err)
	}
	if len(children) != 1 || children[0].WorktreeKey != "wt-child" {
		t.Fatalf("expected 1 child lease, got %+v", children)
	}
}

func TestAgentLeaseDelegationRejectsCyclesAndInvalidRole(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	st.nowFn = func() time.Time { return now }

	// Self-reference rejected.
	_, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:       "wt-self",
		ParentWorktreeKey: "wt-self",
		ActorID:           "alice",
		SessionID:         "sess-self",
		Phase:             contracts.PhaseSpec,
		State:             AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if !errors.Is(err, ErrLeaseInput) {
		t.Fatalf("expected ErrLeaseInput for self-reference, got %v", err)
	}

	// Invalid role rejected.
	_, err = st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "wt-bad-role",
		Role:        "bad role!",
		ActorID:     "alice",
		SessionID:   "sess-bad-role",
		Phase:       contracts.PhaseSpec,
		State:       AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if !errors.Is(err, ErrLeaseInput) {
		t.Fatalf("expected ErrLeaseInput for invalid role, got %v", err)
	}

	// 2-node cycle A -> B -> A rejected.
	if _, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "wt-a",
		ActorID:     "alice",
		SessionID:   "sess-a",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 120*time.Second, false, false); err != nil {
		t.Fatalf("acquire wt-a: %v", err)
	}
	if _, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:       "wt-b",
		ParentWorktreeKey: "wt-a",
		ActorID:           "alice",
		SessionID:         "sess-b",
		Phase:             contracts.PhaseImplement,
		State:             AgentLeaseStateWorking,
	}, 120*time.Second, false, false); err != nil {
		t.Fatalf("acquire wt-b: %v", err)
	}
	_, err = st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:       "wt-a",
		ParentWorktreeKey: "wt-b",
		ActorID:           "alice",
		SessionID:         "sess-a",
		Phase:             contracts.PhaseImplement,
		State:             AgentLeaseStateWorking,
	}, 120*time.Second, false, false)
	if !errors.Is(err, ErrLeaseInput) {
		t.Fatalf("expected ErrLeaseInput for cyclic parent_worktree_key, got %v", err)
	}
}
