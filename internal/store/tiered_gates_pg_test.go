package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPostgresTieredGatesAnnotationsAndDownMigration(t *testing.T) {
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
	actorID := "w3-dev-" + suffix
	if err := pg.UpsertActor(ctx, Actor{ID: actorID, Name: "W3 Dev", Role: contracts.RoleMember, TokenHash: HashToken("w3tok-" + suffix), Active: true}); err != nil {
		t.Fatal(err)
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "W3 PG " + suffix, CreatedBy: actorID})
	if err != nil {
		t.Fatal(err)
	}

	page, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:       task.ID,
		CreatedBy:    actorID,
		GateLevel:    GateLevelL3,
		Title:        "PG L3 " + suffix,
		BodyMarkdown: "Escalation",
		Mode:         ActionPageModeSingle,
		Options:      []ActionPageOption{{ID: "A", Label: "Approve"}},
		AllowComment: true,
	})
	if err != nil || page.GateLevel != GateLevelL3 {
		t.Fatalf("CreateActionPage PG: err=%v page=%+v", err, page)
	}

	listed, err := pg.ListActionPages(ctx, ActionPageFilter{TaskID: task.ID, GateLevel: GateLevelL3})
	if err != nil || len(listed) != 1 || listed[0].ID != page.ID {
		t.Fatalf("ListActionPages PG GateLevel: err=%v listed=%+v", err, listed)
	}

	ans, _, err := pg.RecordActionPageResponseTx(ctx, page.ID, page.ContentSHA256, ActionPageResponse{
		ActorID:     actorID,
		SelectedIDs: []string{"A"},
		Annotations: []ReviewAnnotation{{FilePath: "internal/api/server.go", LineRange: "12-20", RequirementRef: "R2", Comment: "PG annotation"}},
		RespondedAt: time.Now().UTC(),
	}, nil)
	if err != nil || ans.Response == nil || len(ans.Response.Annotations) != 1 || ans.Response.Annotations[0].Comment != "PG annotation" {
		t.Fatalf("RecordActionPageResponseTx PG annotations: err=%v resp=%+v", err, ans.Response)
	}

	msg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: actorID,
		AuthorKind:    TaskMessageAuthorAgent,
		Kind:          TaskMessageKindStatusNote,
		BodyMarkdown:  "L0 PG status note",
	}, nil)
	if err != nil || msg.Kind != TaskMessageKindStatusNote {
		t.Fatalf("CreateTaskMessage PG status_note: err=%v msg=%+v", err, msg)
	}

	// Проверяем обратимость Down-миграции 20261207200000 -> 20261207190000 и повторный RunMigrations.
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	goose.SetBaseFS(migrationsFS)
	_ = goose.SetDialect("postgres")
	if err := goose.DownToContext(ctx, db, "migrations", 20261207190000); err != nil {
		t.Fatalf("goose.DownToContext: %v", err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("re-RunMigrations: %v", err)
	}
}
