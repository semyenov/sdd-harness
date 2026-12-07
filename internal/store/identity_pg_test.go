package store

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPostgresActorExecutorIdentityMigrationAndPersistence(t *testing.T) {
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
		t.Fatalf("RunMigrations (WithAllowMissing + timestamp migration): %v", err)
	}
	pg := NewPGStore(pool)

	suffix := uuid.NewString()[:8]
	actorID := "id-dev-" + suffix
	if err := pg.UpsertActor(ctx, Actor{
		ID:        actorID,
		Name:      "Identity Dev",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("tok-" + suffix),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:     "PG Identity Test " + suffix,
		CreatedBy: actorID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	page, isNew, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        actorID,
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-pg-" + suffix,
		Title:            "PG Agent Page",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil || !isNew {
		t.Fatalf("CreateActionPage: %v isNew=%v", err, isNew)
	}
	if page.CreatedByKind != contracts.ExecutorAgent || page.CreatedByAgent != "agy" || page.CreatedBySession != "sess-pg-"+suffix {
		t.Fatalf("unexpected persisted ActionPage identity: %+v", page)
	}

	msg, isNew, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: actorID,
		AuthorKind:    TaskMessageAuthorAgent,
		AuthorAgent:   "codex",
		AuthorSession: "sess-msg-" + suffix,
		Kind:          TaskMessageKindQuestion,
		BodyMarkdown:  "Hello from codex",
	}, nil)
	if err != nil || !isNew {
		t.Fatalf("PostTaskMessage: %v isNew=%v", err, isNew)
	}
	if msg.AuthorAgent != "codex" || msg.AuthorSession != "sess-msg-"+suffix {
		t.Fatalf("unexpected persisted TaskMessage identity: %+v", msg)
	}

	propCtx := WithProposalExecutor(ctx, contracts.ExecutorAgent, "mcp")
	pr, err := pg.CreateProposal(propCtx, "", actorID, contracts.ProposalNote, "PG Proposal "+suffix, "Body "+suffix)
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	if pr.AuthorKind != contracts.ExecutorAgent || pr.AuthorAgent != "mcp" {
		t.Fatalf("unexpected persisted Proposal identity: %+v", pr)
	}

	// Проверяем откат Down (до версии 13) и повторное применение RunMigrations с goose.WithAllowMissing().
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	goose.SetBaseFS(migrationsFS)
	_ = goose.SetDialect("postgres")
	if err := goose.DownToContext(ctx, db, "migrations", 13); err != nil {
		t.Fatalf("goose.DownToContext(13): %v", err)
	}
	var colCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND ((table_name = 'action_pages' AND column_name = 'created_by_session')
		    OR (table_name = 'task_messages' AND column_name = 'author_session')
		    OR (table_name = 'proposals' AND column_name = 'author_agent'))
	`).Scan(&colCount); err != nil {
		t.Fatalf("check dropped columns: %v", err)
	}
	if colCount != 0 {
		t.Fatalf("expected identity columns dropped after Down, got count=%d", colCount)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("re-RunMigrations after Down: %v", err)
	}
}
