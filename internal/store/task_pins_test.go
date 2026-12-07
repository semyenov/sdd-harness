package store_test

import (
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"os"
	"testing"
)

func TestTaskCollaborationPostgres(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = store.RunMigrations(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	s := store.NewPGStore(pool)
	ctx := t.Context()
	actor := store.Actor{ID: uuid.NewString(), Name: "reviewer", Role: contracts.RoleAdmin, TokenHash: uuid.NewString(), Active: true}
	if err = s.UpsertActor(ctx, actor); err != nil {
		t.Fatal(err)
	}
	createdTask, err := s.CreateTask(ctx, store.CreateTaskInput{
		ChangeSlug: "collab-" + uuid.NewString()[:8],
		Title:      "Collaboration PG task",
		Status:     contracts.TaskStatusInProgress,
		Phase:      contracts.PhaseSpec,
		CreatedBy:  actor.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := createdTask.ID
	in := store.UpsertMaterialInput{Title: "Pin", ExternalKey: task, Zone: contracts.ZoneTeam, VikingURI: "viking://resources/team/" + task, BodyText: "first"}
	r, _, err := s.UpsertMaterial(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetTaskPin(ctx, uuid.NewString(), r.ID, "", r.BlobSHA256); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing task pin, got %v", err)
	}
	if _, err = s.CreateProposal(ctx, "", actor.ID, contracts.ProposalDecision, "missing-task", "body", uuid.NewString()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing task proposal, got %v", err)
	}
	if err = s.SetTaskPin(ctx, task, r.ID, "", r.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	in.BodyText = "second"
	next, _, err := s.UpsertMaterial(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	pins, err := s.TaskPins(ctx, task)
	if err != nil || len(pins) != 1 || pins[0].Body != "first" {
		t.Fatalf("pins %v: %v", pins, err)
	}
	if err = s.SetTaskPin(ctx, task, r.ID, "", next.BlobSHA256); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	p, err := s.CreateProposal(ctx, "", actor.ID, contracts.ProposalDecision, "title", "body", task)
	if err != nil || p.TaskUUID != task {
		t.Fatalf("proposal %v: %v", p, err)
	}
	if _, err = s.BeginPublication(ctx, p.ID, p.BlobSHA256, actor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RejectProposal(ctx, p.ID, p.BlobSHA256, actor.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.BeginPublication(ctx, p.ID, p.BlobSHA256, actor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApproveProposal(ctx, p.ID, p.BlobSHA256, actor.ID, r.ID); err != nil {
		t.Fatal(err)
	}
}
