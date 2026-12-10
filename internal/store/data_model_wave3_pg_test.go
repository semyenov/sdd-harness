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

func TestPGStoreDataModelWave3(t *testing.T) {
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

	// 1. Verify dropped columns and index are gone.
	droppedCols := [][2]string{
		{"tasks", "source_proposal_id"},
		{"tasks", "pinned_uris_json"},
		{"task_messages", "action_page_id"},
	}
	for _, tc := range droppedCols {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2
			)
		`, tc[0], tc[1]).Scan(&exists); err != nil {
			t.Fatalf("check dropped column %s.%s: %v", tc[0], tc[1], err)
		}
		if exists {
			t.Errorf("expected column %s.%s to be dropped", tc[0], tc[1])
		}
	}

	var droppedIdx bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'uq_tasks_source_proposal_id')
	`).Scan(&droppedIdx); err != nil {
		t.Fatalf("check uq_tasks_source_proposal_id: %v", err)
	}
	if droppedIdx {
		t.Errorf("expected uq_tasks_source_proposal_id to be dropped")
	}

	for _, idxName := range []string{"idx_proposals_task_uuid", "idx_action_pages_parent_msg"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)
		`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if !exists {
			t.Errorf("expected index %q to exist", idxName)
		}
	}

	// 2. Seed actors, proposals, and materials for behavioral checks.
	suffix := uuid.NewString()[:8]
	actorID := "w3-actor-" + suffix
	if err := pg.UpsertActor(ctx, Actor{
		ID:        actorID,
		Name:      "Wave 3 Actor",
		Role:      contracts.RoleMember,
		TokenHash: HashToken("tok-" + actorID),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	pr1, err := pg.CreateProposal(ctx, "", actorID, contracts.ProposalDecision, "Wave 3 Proposal 1", "Body 1")
	if err != nil {
		t.Fatalf("CreateProposal 1: %v", err)
	}
	pr2, err := pg.CreateProposal(ctx, "", actorID, contracts.ProposalDecision, "Wave 3 Proposal 2", "Body 2")
	if err != nil {
		t.Fatalf("CreateProposal 2: %v", err)
	}

	matURI := "viking://resources/docs/wave3-" + suffix + ".md"
	mat, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "docs/wave3-" + suffix + ".md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   matURI,
		Title:       "Wave 3 Doc",
		BodyText:    "Wave 3 body",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}

	// 3. CreateTask with SourceProposalID and PinnedURIs -> backed by proposals.task_uuid and task_material_pins.
	task1, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:            "Wave 3 Task 1",
		CreatedBy:        actorID,
		SourceProposalID: pr1.ID,
		PinnedURIs:       []string{mat.VikingURI},
	})
	if err != nil {
		t.Fatalf("CreateTask 1: %v", err)
	}
	if task1.SourceProposalID != pr1.ID {
		t.Fatalf("expected task1.SourceProposalID=%s, got %q", pr1.ID, task1.SourceProposalID)
	}
	if len(task1.PinnedURIs) != 1 || task1.PinnedURIs[0] != matURI {
		t.Fatalf("expected task1.PinnedURIs=[%s], got %v", matURI, task1.PinnedURIs)
	}

	// Verify 1:1 conflict on proposals.task_uuid.
	if err := pg.LinkProposalTask(ctx, pr2.ID, task1.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict linking second proposal to task1, got %v", err)
	}

	// Verify UpdateTask clears PinnedURIs via task_material_pins.
	empty := []string{}
	updated, err := pg.UpdateTask(ctx, task1.ID, UpdateTaskInput{
		ExpectedRevision: task1.Revision,
		PinnedURIs:       &empty,
	})
	if err != nil {
		t.Fatalf("UpdateTask clear pins: %v", err)
	}
	if len(updated.PinnedURIs) != 0 {
		t.Fatalf("expected empty PinnedURIs after clear, got %v", updated.PinnedURIs)
	}

	// 4. TaskMessage <-> ActionPage link via action_pages.parent_message_id.
	msg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task1.ID,
		AuthorActorID: actorID,
		AuthorKind:    TaskMessageAuthorHuman,
		Audience:      AudienceTeam,
		Kind:          TaskMessageKindQuestion,
		BodyMarkdown:  "Wave 3 question",
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}
	page, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task1.ID,
		Kind:             ActionPageKindSignoff,
		Audience:         AudienceTeam,
		Title:            "Wave 3 Page",
		BodyMarkdown:     "Summary",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
		CreatedBy:        actorID,
		RecipientActorID: actorID,
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	if err := pg.SetTaskMessageActionPage(ctx, msg.ID, page.ID); err != nil {
		t.Fatalf("SetTaskMessageActionPage: %v", err)
	}
	gotMsg, err := pg.GetTaskMessage(ctx, msg.ID)
	if err != nil {
		t.Fatalf("GetTaskMessage: %v", err)
	}
	if gotMsg.ActionPageID != page.ID {
		t.Fatalf("expected gotMsg.ActionPageID=%s, got %q", page.ID, gotMsg.ActionPageID)
	}
	msgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task1.ID})
	if err != nil {
		t.Fatalf("ListTaskMessages: %v", err)
	}
	found := false
	for _, m := range msgs {
		if m.ID == msg.ID && m.ActionPageID == page.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected ListTaskMessages to include msg %s with ActionPageID %s", msg.ID, page.ID)
	}
}
