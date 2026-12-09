package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func runTasksAndSessionsContractTest(t *testing.T, repo Repository, advanceClock func(time.Duration)) {
	t.Helper()
	ctx := context.Background()

	if err := repo.UpsertActor(ctx, Actor{
		ID:        "admin",
		Name:      "Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: HashToken("tok-admin"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert admin: %v", err)
	}
	if err := repo.UpsertActor(ctx, Actor{
		ID:        "dev-1",
		Name:      "Developer 1",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("tok-dev1"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert dev-1: %v", err)
	}
	if err := repo.UpsertActor(ctx, Actor{
		ID:        "inactive-1",
		Name:      "Disabled",
		Role:      contracts.RoleViewer,
		TokenHash: HashToken("tok-disabled"),
		Active:    false,
	}); err != nil {
		t.Fatalf("upsert inactive-1: %v", err)
	}

	runTeamWorkflow(t, repo)
	actors, err := repo.ListActors(ctx)
	if err != nil {
		t.Fatalf("list actors: %v", err)
	}
	if len(actors) != 2 {
		t.Fatalf("expected 2 active actors, got %d", len(actors))
	}

	src := Source{ID: "src-git-1", Kind: "git", Name: "repo-web", Config: map[string]any{}, Enabled: true}
	if err := repo.UpsertSource(ctx, src); err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	mat, _, err := repo.UpsertMaterial(ctx, UpsertMaterialInput{
		SourceID:      src.ID,
		ExternalKey:   "openspec/specs/auth/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/auth/spec.md",
		Title:         "Auth Spec",
		BodyText:      "# Auth",
		SourceVersion: "c1",
	})
	if err != nil {
		t.Fatalf("upsert material: %v", err)
	}
	spec, _, err := repo.UpsertSpec(ctx, "auth", "Auth Spec", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatalf("upsert spec: %v", err)
	}

	created, err := repo.CreateTask(ctx, CreateTaskInput{
		TicketKey:       "RISKINT-200",
		ChangeSlug:      "web-ui-contract",
		Title:           "Реализовать Web UI",
		Description:     "Командный интерфейс задач и контекста",
		Status:          contracts.TaskStatusTodo,
		Phase:           contracts.PhaseSpec,
		AssigneeActorID: "dev-1",
		CreatedBy:       "admin",
		SpecID:          spec.ID,
		PinnedURIs:      []string{"viking://resources/specs/auth/spec.md"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if created.Revision != 1 || created.SpecSlug != "auth" || created.ChangeSlug != "web-ui-contract" || len(created.PinnedURIs) != 1 {
		t.Fatalf("unexpected created task: %+v", created)
	}
	bySlug, err := repo.ListTasks(ctx, TaskFilter{ChangeSlug: "web-ui-contract"})
	if err != nil || len(bySlug) != 1 || bySlug[0].ID != created.ID {
		t.Fatalf("expected ListTasks by ChangeSlug, got %v %+v", err, bySlug)
	}

	// Связать material pin и proposal с задачей.
	if err := repo.SetTaskPin(ctx, created.ID, mat.ID, "", mat.BlobSHA256); err != nil {
		t.Fatalf("set task pin: %v", err)
	}
	if _, err := repo.CreateProposal(ctx, spec.ID, "dev-1", contracts.ProposalDecision, "ADR-1", "body", created.ID); err != nil {
		t.Fatalf("create task proposal: %v", err)
	}

	got, err := repo.GetTask(ctx, created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if got.PinsCount != 1 || got.ProposalsCount != 1 {
		t.Fatalf("expected pins_count=1 and proposals_count=1, got pins=%d proposals=%d", got.PinsCount, got.ProposalsCount)
	}

	// Обновление с верной ревизией.
	newStatus := contracts.TaskStatusInProgress
	newPhase := contracts.PhaseImplement
	updated, err := repo.UpdateTask(ctx, created.ID, UpdateTaskInput{
		ExpectedRevision: 1,
		Status:           &newStatus,
		Phase:            &newPhase,
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Revision != 2 || updated.Status != contracts.TaskStatusInProgress || updated.Phase != contracts.PhaseImplement {
		t.Fatalf("unexpected updated task: %+v", updated)
	}

	// Конфликт при устаревшей ревизии.
	if _, err := repo.UpdateTask(ctx, created.ID, UpdateTaskInput{
		ExpectedRevision: 1,
		Status:           &newStatus,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on stale revision, got %v", err)
	}

	// Фильтрация списка задач.
	listed, err := repo.ListTasks(ctx, TaskFilter{Status: contracts.TaskStatusInProgress, Query: "riskint-200"})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("unexpected list result: %+v", listed)
	}

	// Wildcard '_' в Query не должен матчить произвольные символы.
	wildcardRes, err := repo.ListTasks(ctx, TaskFilter{Query: "_"})
	if err != nil {
		t.Fatalf("wildcard list tasks: %v", err)
	}
	if len(wildcardRes) != 0 {
		t.Fatalf("expected 0 tasks matching literal '_', got %d", len(wildcardRes))
	}

	// Регистр UUID не должен мешать GetTask.
	upperGot, err := repo.GetTask(ctx, strings.ToUpper(created.ID))
	if err != nil || upperGot.ID != created.ID {
		t.Fatalf("expected uppercase UUID lookup to succeed, got %v %+v", err, upperGot)
	}

	// Неактивный исполнитель отклоняется одинаково в MemoryStore и PGStore.
	inactive := "inactive-1"
	if _, err := repo.UpdateTask(ctx, created.ID, UpdateTaskInput{
		ExpectedRevision: 2,
		AssigneeActorID:  &inactive,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for inactive assignee, got %v", err)
	}

	// Пробельная строка в AssigneeActorID очищает назначение.
	spaces := "   "
	cleared, err := repo.UpdateTask(ctx, created.ID, UpdateTaskInput{
		ExpectedRevision: 2,
		AssigneeActorID:  &spaces,
	})
	if err != nil || cleared.AssigneeActorID != "" || cleared.Revision != 3 {
		t.Fatalf("expected whitespace assignee to clear assignment, got err=%v task=%+v", err, cleared)
	}

	// Web sessions: создание, чтение, touch, удаление, истечение.
	rawSessHash := HashToken("raw-session-token-1")
	now := time.Now().UTC()
	sess := contracts.WebSession{
		ID:        "sess-1",
		ActorID:   "dev-1",
		CSRFToken: "csrf-hex-token-1",
		ExpiresAt: now.Add(30 * time.Minute),
	}
	if err := repo.CreateWebSession(ctx, sess, rawSessHash); err != nil {
		t.Fatalf("create web session: %v", err)
	}
	gotSess, gotActor, err := repo.GetWebSessionByTokenHash(ctx, rawSessHash)
	if err != nil {
		t.Fatalf("get web session: %v", err)
	}
	if gotSess.CSRFToken != "csrf-hex-token-1" || gotActor.ID != "dev-1" {
		t.Fatalf("unexpected session/actor: %+v %+v", gotSess, gotActor)
	}
	if err := repo.TouchWebSession(ctx, "sess-1", now.Add(time.Minute)); err != nil {
		t.Fatalf("touch web session: %v", err)
	}

	// Проверка истечения срока жизни сессии.
	if advanceClock != nil {
		advanceClock(31 * time.Minute)
		if _, _, err := repo.GetWebSessionByTokenHash(ctx, rawSessHash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected ErrNotFound for expired session, got %v", err)
		}
		if err := repo.DeleteExpiredWebSessions(ctx, now.Add(31*time.Minute)); err != nil {
			t.Fatalf("delete expired sessions: %v", err)
		}
	} else {
		if err := repo.DeleteWebSession(ctx, "sess-1"); err != nil {
			t.Fatalf("delete web session: %v", err)
		}
		if _, _, err := repo.GetWebSessionByTokenHash(ctx, rawSessHash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected ErrNotFound after delete, got %v", err)
		}
	}
}

func TestTasksAndWebSessionsMemory(t *testing.T) {
	m := NewMemoryStore()
	now := time.Now().UTC()
	m.nowFn = func() time.Time { return now }
	runTasksAndSessionsContractTest(t, m, func(d time.Duration) {
		now = now.Add(d)
	})
}

func TestTasksAndWebSessionsPostgres(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pg := NewPGStore(pool)
	now := time.Now().UTC()
	pg.nowFn = func() time.Time { return now }
	runTasksAndSessionsContractTest(t, pg, func(d time.Duration) {
		now = now.Add(d)
	})
}

func TestCreateTaskAutoTicketKey(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{
		ID:        "alice",
		Name:      "Alice",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("alice-ticket-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}

	// Предсуществующий SDD-1 должен быть пропущен при автогенерации.
	if _, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Existing SDD-1",
		TicketKey: "SDD-1",
		CreatedBy: "alice",
	}); err != nil {
		t.Fatal(err)
	}

	// (a) Явный ticket_key сохраняется.
	tExplicit, err := st.CreateTask(ctx, CreateTaskInput{
		Title:      "Explicit key",
		TicketKey:  "CUSTOM-7",
		ChangeSlug: "riskint-999-ignored",
		CreatedBy:  "alice",
	})
	if err != nil || tExplicit.TicketKey != "CUSTOM-7" {
		t.Fatalf("explicit ticket_key: got %+v err=%v", tExplicit, err)
	}

	// (b) Префикс тикета извлекается из change_slug в верхнем регистре.
	tFromSlug, err := st.CreateTask(ctx, CreateTaskInput{
		Title:      "From slug",
		ChangeSlug: "riskint-169-oauth",
		CreatedBy:  "alice",
	})
	if err != nil || tFromSlug.TicketKey != "RISKINT-169" {
		t.Fatalf("slug prefix ticket_key: got %+v err=%v", tFromSlug, err)
	}

	// (c) Обычный slug без префикса тикета получает следующий свободный SDD-2.
	tAuto, err := st.CreateTask(ctx, CreateTaskInput{
		Title:      "Auto key",
		ChangeSlug: "fix-ui-bug",
		CreatedBy:  "alice",
	})
	if err != nil || tAuto.TicketKey != "SDD-2" {
		t.Fatalf("auto SDD-2 ticket_key: got %+v err=%v", tAuto, err)
	}
}

func TestUpdateTaskDoneReleasesActiveAgentLeases(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{
		ID:        "alice",
		Name:      "Alice",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("alice-done-lease-tok"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Done lease cleanup",
		Status:    contracts.TaskStatusInProgress,
		Phase:     contracts.PhaseReview,
		CreatedBy: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey:     "sdd-harness/feat/done-cleanup",
		TaskID:          task.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/done-cleanup",
		ActorID:         "alice",
		AgentKind:       "agy",
		SessionID:       "sess-done-1",
		Phase:           contracts.PhaseReview,
		State:           AgentLeaseStateWaitingHuman,
		ActivitySummary: "waiting on checkpoint review",
		TaskProgress:    "2/2",
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	doneStatus := contracts.TaskStatusDone
	if _, err := st.UpdateTask(ctx, task.ID, UpdateTaskInput{
		ExpectedRevision: task.Revision,
		Status:           &doneStatus,
	}); err != nil {
		t.Fatalf("UpdateTask done: %v", err)
	}

	lease, err := st.GetAgentLease(ctx, "sdd-harness/feat/done-cleanup")
	if err != nil {
		t.Fatalf("GetAgentLease: %v", err)
	}
	if lease.State != AgentLeaseStateReleased || lease.WaitingPageID != "" || lease.ActivitySummary != "" {
		t.Fatalf("expected released lease after task done, got %+v", lease)
	}
	sess, err := st.GetAgentSession(ctx, "sess-done-1")
	if err != nil || sess.Status != AgentSessionStatusIdle {
		t.Fatalf("expected idle agent_session after task done, got %+v err=%v", sess, err)
	}
}
