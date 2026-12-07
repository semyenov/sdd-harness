package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMemoryStoreAgentLeasesLifecycleRBACAndExpiry(t *testing.T) {
	ctx := context.Background()
	m := NewMemoryStore()
	now := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	m.nowFn = func() time.Time { return now }

	_ = m.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("t1"), Active: true})
	_ = m.UpsertActor(ctx, Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: HashToken("t2"), Active: true})
	_ = m.UpsertActor(ctx, Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: HashToken("ta"), Active: true})

	// 1. Захват lease сессией sess-1.
	l1, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:     "sdd-harness/feat-w2",
		RepoName:        "sdd-harness",
		Branch:          "feat/w2",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-1",
		Phase:           contracts.PhaseImplement,
		State:           AgentLeaseStateWorking,
		ConflictSummary: "main: api.go",
	}, 60*time.Second, false, false)
	if err != nil {
		t.Fatalf("acquire l1: %v", err)
	}
	if !l1.IsActive(now) {
		t.Fatalf("expected active lease")
	}

	// 1b. Повторный heartbeat того же владельца без conflict_summary сохраняет существующий conflict_summary.
	l1Refresh, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 60*time.Second, false, false)
	if err != nil || l1Refresh.ConflictSummary != "main: api.go" {
		t.Fatalf("expected heartbeat to preserve conflict_summary, got err=%v lease=%+v", err, l1Refresh)
	}

	// 2. Вторая сессия получает ErrLeaseConflict с текущим держателем.
	holder, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "dev-1",
		AgentKind:   "codex",
		SessionID:   "sess-2",
		Phase:       contracts.PhaseImplement,
	}, 60*time.Second, false, false)
	if !errors.Is(err, ErrLeaseConflict) || holder.SessionID != "sess-1" {
		t.Fatalf("expected ErrLeaseConflict with holder sess-1, got err=%v holder=%+v", err, holder)
	}

	// 2b. Чужой member dev-2 получает ErrLeaseForbidden на takeover и release.
	if _, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "dev-2",
		AgentKind:   "codex",
		SessionID:   "sess-dev2",
		Phase:       contracts.PhaseImplement,
	}, 60*time.Second, true, false); !errors.Is(err, ErrLeaseForbidden) {
		t.Fatalf("expected ErrLeaseForbidden for dev-2 takeover, got %v", err)
	}
	if _, err := m.ReleaseAgentLease(ctx, "sdd-harness/feat-w2", "dev-2", false); !errors.Is(err, ErrLeaseForbidden) {
		t.Fatalf("expected ErrLeaseForbidden for dev-2 release, got %v", err)
	}

	// 3. Явный takeover того же актора перехватывает lease.
	taken, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "dev-1",
		AgentKind:   "codex",
		SessionID:   "sess-2",
		Phase:       contracts.PhaseImplement,
	}, 60*time.Second, true, false)
	if err != nil || taken.SessionID != "sess-2" || taken.AgentKind != "codex" {
		t.Fatalf("takeover failed: err=%v lease=%+v", err, taken)
	}

	// 3b. Admin может перехватить чужой активный lease.
	adminTaken, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "admin-1",
		AgentKind:   "pigo",
		SessionID:   "sess-admin",
		Phase:       contracts.PhaseReview,
	}, 60*time.Second, true, true)
	if err != nil || adminTaken.ActorID != "admin-1" {
		t.Fatalf("admin takeover failed: err=%v lease=%+v", err, adminTaken)
	}

	// 4. По истечении TTL другая сессия может свободно захватить lease без forceTakeover.
	now = now.Add(61 * time.Second)
	active, err := m.ListAgentLeases(ctx, AgentLeaseFilter{ActiveOnly: true})
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active leases after TTL expiry, got %+v err=%v", active, err)
	}
	l3, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-w2",
		ActorID:     "dev-2",
		AgentKind:   "pigo",
		SessionID:   "sess-3",
		Phase:       contracts.PhaseSpec,
	}, 60*time.Second, false, false)
	if err != nil || l3.ActorID != "dev-2" {
		t.Fatalf("expected clean acquire after expiry, got err=%v lease=%+v", err, l3)
	}

	// 5. Release владельцем переводит lease в released и убирает из ActiveOnly; несуществующий -> ErrNotFound.
	rel, err := m.ReleaseAgentLease(ctx, "sdd-harness/feat-w2", "dev-2", false)
	if err != nil || rel.State != AgentLeaseStateReleased {
		t.Fatalf("release failed: err=%v rel=%+v", err, rel)
	}
	if _, err := m.ReleaseAgentLease(ctx, "sdd-harness/nonexistent", "dev-2", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing lease, got %v", err)
	}
	active, _ = m.ListAgentLeases(ctx, AgentLeaseFilter{ActiveOnly: true})
	if len(active) != 0 {
		t.Fatalf("expected 0 active leases after release, got %+v", active)
	}

	// 6. Абсолютный путь ФС хоста отклоняется (защита от утечки /Users/...), включая repo_name/branch.
	for _, bad := range []AgentLease{
		{WorktreeKey: "/Users/secret/repo", ActorID: "dev-1", SessionID: "sess-1"},
		{WorktreeKey: "sdd-harness/feat-ok", RepoName: "/Users/secret", ActorID: "dev-1", SessionID: "sess-1"},
		{WorktreeKey: "sdd-harness/feat-ok", Branch: "../escape", ActorID: "dev-1", SessionID: "sess-1"},
	} {
		if _, err := m.AcquireOrHeartbeatAgentLease(ctx, bad, 60*time.Second, false, false); !errors.Is(err, ErrLeaseInput) {
			t.Fatalf("expected ErrLeaseInput for %+v, got %v", bad, err)
		}
	}
}
