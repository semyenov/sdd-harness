package service

import (
	"context"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubInboxStore struct {
	listTasksCalled bool
}

func (s *stubInboxStore) ListSubscribedTaskIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s *stubInboxStore) ListAgentLeases(context.Context, store.AgentLeaseFilter) ([]store.AgentLease, error) {
	return nil, nil
}
func (s *stubInboxStore) GetTask(context.Context, string) (*contracts.Task, error) {
	return nil, store.ErrNotFound
}
func (s *stubInboxStore) ListTasks(context.Context, store.TaskFilter) ([]contracts.Task, error) {
	s.listTasksCalled = true
	return nil, nil
}
func (s *stubInboxStore) ListWorkflows(context.Context, []string) (map[string]store.Workflow, error) {
	return map[string]store.Workflow{}, nil
}
func (s *stubInboxStore) ReadWorkflow(context.Context, string) (store.Workflow, error) {
	return store.Workflow{}, nil
}

func TestInboxService_PrepareContext_InactiveOrNilActor(t *testing.T) {
	repo := &stubInboxStore{}
	svc := NewInboxService(repo)

	ctx := context.Background()
	if ic, _, err := svc.PrepareContext(ctx, nil, "bearer", InboxExecutor{}, InboxQuery{}); err != nil || ic != nil {
		t.Fatalf("expected nil context for nil actor, got ic=%v err=%v", ic, err)
	}
	if ic, _, err := svc.PrepareContext(ctx, &store.Actor{ID: "u1", Active: false}, "bearer", InboxExecutor{}, InboxQuery{}); err != nil || ic != nil {
		t.Fatalf("expected nil context for inactive actor, got ic=%v err=%v", ic, err)
	}
	if repo.listTasksCalled {
		t.Fatalf("expected no store queries for nil/inactive actor")
	}
}

func TestInboxService_MatchesGateFilterAndNormalizeQuery(t *testing.T) {
	q, ok := NormalizeQuery(InboxQuery{Limit: 999, GateFilter: "l2", Query: "  hello  "})
	if !ok {
		t.Fatalf("expected valid query")
	}
	if q.Limit != 200 || q.GateFilter != store.GateLevelL2 || q.Query != "hello" {
		t.Fatalf("unexpected normalized query: %+v", q)
	}
	if _, ok := NormalizeQuery(InboxQuery{FilterTaskID: "not-a-uuid"}); ok {
		t.Fatalf("expected invalid UUID to return ok=false")
	}

	if MatchesGateFilter(store.GateLevelL0, store.GateLevelL2) {
		t.Fatalf("L0 should not match L2 filter")
	}
	if MatchesGateFilter(store.GateLevelL1, store.GateLevelL2) {
		t.Fatalf("L1 should not match L2 filter")
	}
	if !MatchesGateFilter(store.GateLevelL2, store.GateLevelL2) {
		t.Fatalf("L2 should match L2 filter")
	}
	if !MatchesGateFilter(store.GateLevelL3, store.GateLevelL2) {
		t.Fatalf("L3 should match L2 filter")
	}
}
