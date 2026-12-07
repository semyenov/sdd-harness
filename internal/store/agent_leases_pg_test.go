package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPostgresAgentLeasesMigrationConcurrencyAndLifecycle(t *testing.T) {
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

	suffix := uuid.NewString()[:8]
	actor1 := "lease-dev1-" + suffix
	actor2 := "lease-dev2-" + suffix
	adminID := "lease-adm-" + suffix
	for _, a := range []Actor{
		{ID: actor1, Name: "Lease Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("ltok1-" + suffix), Active: true},
		{ID: actor2, Name: "Lease Dev 2", Role: contracts.RoleMember, TokenHash: HashToken("ltok2-" + suffix), Active: true},
		{ID: adminID, Name: "Lease Admin", Role: contracts.RoleAdmin, TokenHash: HashToken("ltoka-" + suffix), Active: true},
	} {
		if err := pg.UpsertActor(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Параллельный первый захват одного worktree_key: ровно один выигрывает, второй получает ErrLeaseConflict.
	raceKey := "sdd-harness/feat-race-" + suffix
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, sess := range []string{"race-s1", "race-s2"} {
		wg.Add(1)
		go func(idx int, sid string) {
			defer wg.Done()
			_, e := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
				WorktreeKey: raceKey,
				RepoName:    "sdd-harness",
				Branch:      "feat/race-" + suffix,
				ActorID:     actor1,
				AgentKind:   "agy",
				SessionID:   sid,
				Phase:       contracts.PhaseImplement,
				State:       AgentLeaseStateWorking,
			}, 90*time.Second, false, false)
			errs <- e
		}(i, sess)
	}
	wg.Wait()
	close(errs)
	var okCnt, conflictCnt int
	for e := range errs {
		switch {
		case e == nil:
			okCnt++
		case errors.Is(e, ErrLeaseConflict):
			conflictCnt++
		default:
			t.Fatalf("unexpected concurrent acquire error: %v", e)
		}
	}
	if okCnt != 1 || conflictCnt != 1 {
		t.Fatalf("expected 1 ok and 1 ErrLeaseConflict, got ok=%d conflict=%d", okCnt, conflictCnt)
	}

	// 2. GetAgentLease / ListAgentLeases / RBAC на takeover и release.
	got, err := pg.GetAgentLease(ctx, raceKey)
	if err != nil || got.WorktreeKey != raceKey {
		t.Fatalf("GetAgentLease: err=%v got=%+v", err, got)
	}
	listed, err := pg.ListAgentLeases(ctx, AgentLeaseFilter{ActiveOnly: true, ActorID: actor1})
	if err != nil || len(listed) == 0 {
		t.Fatalf("ListAgentLeases: err=%v listed=%+v", err, listed)
	}
	if _, err := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: raceKey,
		ActorID:     actor2,
		AgentKind:   "codex",
		SessionID:   "s2-steal",
		Phase:       contracts.PhaseImplement,
	}, 90*time.Second, true, false); !errors.Is(err, ErrLeaseForbidden) {
		t.Fatalf("expected ErrLeaseForbidden for actor2 takeover, got %v", err)
	}
	if _, err := pg.ReleaseAgentLease(ctx, raceKey, actor2, false); !errors.Is(err, ErrLeaseForbidden) {
		t.Fatalf("expected ErrLeaseForbidden for actor2 release, got %v", err)
	}
	taken, err := pg.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: raceKey,
		ActorID:     adminID,
		AgentKind:   "codex",
		SessionID:   "admin-s",
		Phase:       contracts.PhaseReview,
	}, 90*time.Second, true, true)
	if err != nil || taken.ActorID != adminID {
		t.Fatalf("admin takeover failed: err=%v taken=%+v", err, taken)
	}
	if _, err := pg.ReleaseAgentLease(ctx, raceKey, adminID, true); err != nil {
		t.Fatalf("ReleaseAgentLease: %v", err)
	}

	// 3. Проверяем Down-миграцию 20261207190000 -> 20261207180000 и повторный RunMigrations.
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	goose.SetBaseFS(migrationsFS)
	_ = goose.SetDialect("postgres")
	if err := goose.DownToContext(ctx, db, "migrations", 20261207180000); err != nil {
		t.Fatalf("goose.DownToContext: %v", err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("re-RunMigrations: %v", err)
	}
}
