package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPeerSessionConsultPostgresMigrationAndAntiPingPong(t *testing.T) {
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
	dev1 := "pg-peer-dev1-" + suffix
	dev2 := "pg-peer-dev2-" + suffix
	for _, id := range []string{dev1, dev2} {
		if err := pg.UpsertActor(ctx, Actor{ID: id, Name: id, Role: contracts.RoleMember, TokenHash: HashToken(id), Active: true}); err != nil {
			t.Fatalf("UpsertActor %s: %v", id, err)
		}
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "PG Peer Consult " + suffix, TicketKey: "PGP-" + suffix, CreatedBy: dev1})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 1. Self-consult той же сессии -> ErrConsultSelf.
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:               task.ID,
		AuthorActorID:        dev1,
		AuthorKind:           TaskMessageAuthorAgent,
		AuthorSession:        "pg-sess-a-" + suffix,
		RecipientActorID:     dev1,
		RecipientSessionID:   "pg-sess-a-" + suffix,
		RecipientWorktreeKey: "repo/feat/a",
		Kind:                 TaskMessageKindConsult,
		BodyMarkdown:         "self consult",
	}, nil); !errors.Is(err, ErrConsultSelf) {
		t.Fatalf("expected ErrConsultSelf, got %v", err)
	}

	// 2. Межсессионный consult одного актора сохраняет recipient_session_id и recipient_worktree_key.
	m1, isNew, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:               task.ID,
		AuthorActorID:        dev1,
		AuthorKind:           TaskMessageAuthorAgent,
		AuthorSession:        "pg-sess-a-" + suffix,
		RecipientActorID:     dev1,
		RecipientSessionID:   "pg-sess-b-" + suffix,
		RecipientWorktreeKey: "repo/feat/b",
		Kind:                 TaskMessageKindConsult,
		BodyMarkdown:         "PG turn 1",
	}, nil)
	if err != nil || !isNew {
		t.Fatalf("PG peer consult failed: isNew=%v err=%v", isNew, err)
	}
	if m1.RecipientSessionID != "pg-sess-b-"+suffix || m1.RecipientWorktreeKey != "repo/feat/b" {
		t.Fatalf("unexpected persisted recipient fields: %+v", m1)
	}

	// 3. Anti-ping-pong: 4 хода проходят, 5-й -> ErrPeerConsultTurnLimit, ответ человека сбрасывает.
	parentID := m1.ID
	for turn := 2; turn <= 4; turn++ {
		fromSess, toSess := "pg-sess-b-"+suffix, "pg-sess-a-"+suffix
		if turn%2 == 1 {
			fromSess, toSess = "pg-sess-a-"+suffix, "pg-sess-b-"+suffix
		}
		m, _, err := pg.PostTaskMessage(ctx, TaskMessage{
			TaskID:             task.ID,
			ParentID:           parentID,
			AuthorActorID:      dev1,
			AuthorKind:         TaskMessageAuthorAgent,
			AuthorSession:      fromSess,
			RecipientActorID:   dev1,
			RecipientSessionID: toSess,
			Kind:               TaskMessageKindReply,
			BodyMarkdown:       "PG turn reply",
		}, nil)
		if err != nil {
			t.Fatalf("PG turn %d failed: %v", turn, err)
		}
		parentID = m.ID
	}
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           parentID,
		AuthorActorID:      dev1,
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "pg-sess-a-" + suffix,
		RecipientActorID:   dev1,
		RecipientSessionID: "pg-sess-b-" + suffix,
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "PG turn 5 blocked",
	}, nil); !errors.Is(err, ErrPeerConsultTurnLimit) {
		t.Fatalf("expected ErrPeerConsultTurnLimit on 5th PG turn, got %v", err)
	}

	humanMsg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		ParentID:      parentID,
		AuthorActorID: dev1,
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindReply,
		BodyMarkdown:  "PG human reset",
	}, nil)
	if err != nil {
		t.Fatalf("PG human reply failed: %v", err)
	}
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           humanMsg.ID,
		AuthorActorID:      dev1,
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "pg-sess-a-" + suffix,
		RecipientActorID:   dev1,
		RecipientSessionID: "pg-sess-b-" + suffix,
		Kind:               TaskMessageKindReply,
		BodyMarkdown:       "PG turn after human reset",
	}, nil); err != nil {
		t.Fatalf("expected PG agent turn after human reset to succeed, got %v", err)
	}

	// 4. Смешанный цикл actor-level (dev1 -> dev2 без сессий) -> session-level (dev2/sess -> dev1/sess) -> ErrConsultCycle.
	actorRoot, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    dev1,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "Actor-level consult dev1 -> dev2",
	}, nil)
	if err != nil {
		t.Fatalf("actor-level consult failed: %v", err)
	}
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:             task.ID,
		ParentID:           actorRoot.ID,
		AuthorActorID:      dev2,
		AuthorKind:         TaskMessageAuthorAgent,
		AuthorSession:      "pg-sess-dev2-" + suffix,
		RecipientActorID:   dev1,
		RecipientSessionID: "pg-sess-dev1-" + suffix,
		Kind:               TaskMessageKindConsult,
		BodyMarkdown:       "Mixed cycle back to dev1",
	}, nil); !errors.Is(err, ErrConsultCycle) {
		t.Fatalf("expected ErrConsultCycle on mixed actor->session cycle in PG, got %v", err)
	}
}
