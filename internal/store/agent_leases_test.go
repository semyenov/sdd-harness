package store

import (
	"context"
	"errors"
	"strings"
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

func TestAgentLeaseActivitySummaryAndProgress(t *testing.T) {
	ctx := context.Background()
	m := NewMemoryStore()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	m.nowFn = func() time.Time { return now }

	_ = m.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("h1"), Active: true})
	_ = m.UpsertActor(ctx, Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: HashToken("h2"), Active: true})

	// 1. Нормализация: удаление управляющих символов, схлопывание пробелов и обрезка до 160 рун.
	longText := "edit_file\t\n\x00\x1f  " + strings.Repeat("a", 200)
	l1, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:     "sdd-harness/feat-act",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-1",
		Phase:           contracts.PhaseImplement,
		State:           AgentLeaseStateWorking,
		ActivitySummary: longText,
		TaskProgress:    "2/6",
	}, 60*time.Second, false, false)
	if err != nil {
		t.Fatalf("acquire with activity failed: %v", err)
	}
	if len([]rune(l1.ActivitySummary)) != 160 || strings.ContainsAny(l1.ActivitySummary, "\x00\x1f\t\n") {
		t.Fatalf("unexpected normalized activity_summary: len=%d val=%q", len([]rune(l1.ActivitySummary)), l1.ActivitySummary)
	}
	if l1.TaskProgress != "2/6" {
		t.Fatalf("expected task_progress=2/6, got %q", l1.TaskProgress)
	}

	// 2. Обратная совместимость: повторный heartbeat того же владельца без полей сохраняет прежние значения.
	l2, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-act",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 60*time.Second, false, false)
	if err != nil {
		t.Fatalf("backward-compatible heartbeat failed: %v", err)
	}
	if l2.ActivitySummary != l1.ActivitySummary || l2.TaskProgress != "2/6" {
		t.Fatalf("expected preserved activity/progress on empty same-owner heartbeat, got %+v", l2)
	}

	// 3. Takeover новым владельцем перезаписывает/очищает поля.
	taken, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: "sdd-harness/feat-act",
		ActorID:     "admin-1",
		AgentKind:   "codex",
		SessionID:   "sess-admin",
		Phase:       contracts.PhaseReview,
	}, 60*time.Second, true, true)
	if err != nil {
		t.Fatalf("takeover failed: %v", err)
	}
	if taken.ActivitySummary != "" || taken.TaskProgress != "" {
		t.Fatalf("expected cleared activity/progress on takeover without fields, got %+v", taken)
	}

	// 4. Задаем новые значения и проверяем очистку при ReleaseAgentLease.
	if _, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:     "sdd-harness/feat-act",
		ActorID:         "admin-1",
		AgentKind:       "codex",
		SessionID:       "sess-admin",
		Phase:           contracts.PhaseReview,
		ActivitySummary: "run_command go test",
		TaskProgress:    "6/6",
	}, 60*time.Second, false, true); err != nil {
		t.Fatalf("update activity failed: %v", err)
	}
	rel, err := m.ReleaseAgentLease(ctx, "sdd-harness/feat-act", "admin-1", true)
	if err != nil {
		t.Fatalf("release failed: %v", err)
	}
	if rel.ActivitySummary != "" || rel.TaskProgress != "" {
		t.Fatalf("expected cleared activity/progress on release, got %+v", rel)
	}

	// 5. Невалидный task_progress отклоняется с ErrLeaseInput.
	for _, badProgress := range []string{"invalid", "7/3", "0/0", "-1/5", "2/ 6", "1/2/3", strings.Repeat("1", 33)} {
		if _, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
			WorktreeKey:  "sdd-harness/feat-bad",
			ActorID:      "dev-1",
			SessionID:    "sess-1",
			TaskProgress: badProgress,
		}, 60*time.Second, false, false); !errors.Is(err, ErrLeaseInput) {
			t.Fatalf("expected ErrLeaseInput for task_progress=%q, got %v", badProgress, err)
		}
	}

	// 6. AcceptTaskHandoff с TransferLease очищает activity_summary и task_progress.
	_ = m.UpsertActor(ctx, Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: HashToken("h3"), Active: true})
	task, err := m.CreateTask(ctx, CreateTaskInput{
		Title:           "Handoff lease clear",
		TicketKey:       "SDD-99",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := m.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:     "sdd-harness/feat-handoff",
		TaskID:          task.ID,
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-h1",
		Phase:           contracts.PhaseImplement,
		State:           AgentLeaseStateWorking,
		ActivitySummary: "edit_file internal/store/agent_leases.go",
		TaskProgress:    "3/8",
	}, 60*time.Second, false, false); err != nil {
		t.Fatalf("acquire before handoff: %v", err)
	}
	h, _, err := m.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   "dev-1",
		ToActorID:     "dev-2",
		Summary:       "Передаю задачу",
		WorktreeKey:   "sdd-harness/feat-handoff",
		TransferLease: true,
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff: %v", err)
	}
	acc, err := m.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "dev-2",
		AgentKind:     "codex",
		SessionID:     "sess-h2",
	})
	if err != nil || !acc.LeaseTransferred {
		t.Fatalf("AcceptTaskHandoff transfer failed: err=%v res=%+v", err, acc)
	}
	transferred, err := m.GetAgentLease(ctx, "sdd-harness/feat-handoff")
	if err != nil || transferred.ActivitySummary != "" || transferred.TaskProgress != "" {
		t.Fatalf("expected cleared activity/progress after handoff transfer, got %+v err=%v", transferred, err)
	}
}
