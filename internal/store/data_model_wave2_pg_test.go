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

func TestPGStoreDataModelWave2ProjectKeyAndAssignments(t *testing.T) {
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

	// 1. Verify Wave 2 schema objects: tasks.project_key, uq_tasks_project_ticket_key,
	//    task_assignments + indexes, and project_task_keys dropped.
	for _, idxName := range []string{
		"uq_tasks_project_ticket_key",
		"idx_task_assignments_assignee",
		"idx_task_assignments_reviewer",
	} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if !exists {
			t.Errorf("expected index %q to exist in pg_indexes", idxName)
		}
	}
	var legacyTableExists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'project_task_keys')`).Scan(&legacyTableExists); err != nil {
		t.Fatalf("check project_task_keys: %v", err)
	}
	if legacyTableExists {
		t.Fatalf("expected project_task_keys table to be dropped in Wave 2")
	}

	// 2. Seed actors and resolve a project task using tasks.project_key.
	suffix := uuid.NewString()[:8]
	owner := "w2-owner-" + suffix
	assignee := "w2-dev-" + suffix
	reviewer := "w2-rev-" + suffix
	outsider := "w2-out-" + suffix
	for _, id := range []string{owner, assignee, reviewer, outsider} {
		if err := pg.UpsertActor(ctx, Actor{
			ID:        id,
			Name:      id,
			Role:      contracts.RoleMember,
			TokenHash: HashToken("tok-" + id),
			Active:    true,
		}); err != nil {
			t.Fatalf("UpsertActor %s: %v", id, err)
		}
	}

	project := "proj-" + suffix
	ticket := "W2-" + suffix
	taskID, err := pg.ResolveProjectTask(ctx, ProjectTaskKey{Project: project, Ticket: ticket}, "Wave2 Task "+suffix, owner, "")
	if err != nil {
		t.Fatalf("ResolveProjectTask: %v", err)
	}
	lookedUp, err := pg.LookupProjectTask(ctx, ProjectTaskKey{Project: project, Ticket: ticket})
	if err != nil || lookedUp != taskID {
		t.Fatalf("LookupProjectTask: got (%q, %v), want %q", lookedUp, err, taskID)
	}

	// Changing ticket_key on a project-bound task must return ErrConflict.
	taskObj, err := pg.GetTask(ctx, taskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	newTicket := "W2-OTHER-" + suffix
	if _, err := pg.UpdateTask(ctx, taskID, UpdateTaskInput{
		ExpectedRevision: taskObj.Revision,
		TicketKey:        &newTicket,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict when changing ticket_key on project-bound task, got %v", err)
	}

	// 3. Write workflow draft -> approve -> assign -> submit -> request review and verify task_assignments + MyProjectAssignments + ACL.
	spec := WorkflowVersion{
		Requirements: map[string]string{"R1": "Implement Wave 2"},
	}
	version := digest(spec)
	r1, err := pg.WriteWorkflow(ctx, taskID, owner, WorkflowCommand{
		Key:      "draft-1",
		Expected: 0,
		Action:   "draft",
		Spec:     &spec,
	}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow draft: %v", err)
	}
	r2, err := pg.WriteWorkflow(ctx, taskID, owner, WorkflowCommand{
		Key:      "approve-1",
		Expected: r1.Revision,
		Action:   "approve",
		Version:  version,
	}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow approve: %v", err)
	}
	r3, err := pg.WriteWorkflow(ctx, taskID, owner, WorkflowCommand{
		Key:          "assign-1",
		Expected:     r2.Revision,
		Action:       "assign",
		AssignmentID: "A1",
		Assignee:     assignee,
		Requirements: []string{"R1"},
		Version:      version,
		Outcome:      "Done",
		Criterion:    "Tests pass",
	}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow assign: %v", err)
	}
	if _, err := pg.WriteWorkflow(ctx, taskID, assignee, WorkflowCommand{
		Key:          "submit-1",
		Expected:     r3.Revision,
		Action:       "submit",
		AssignmentID: "A1",
		Version:      version,
		Result:       "Implemented",
		Check:        "go test",
	}, false); err != nil {
		t.Fatalf("WriteWorkflow submit: %v", err)
	}
	w, err := pg.ReadWorkflow(ctx, taskID)
	if err != nil {
		t.Fatalf("ReadWorkflow: %v", err)
	}
	if _, err := pg.WriteWorkflow(ctx, taskID, owner, WorkflowCommand{
		Key:      "req-1",
		Expected: w.Revision,
		Action:   "request",
		Decision: &WorkflowDecision{
			SubmissionID: w.Assignments["A1"].SubmissionID,
			Reviewer:     reviewer,
			Action:       "accept",
			Version:      version,
			Assignment:   "A1",
			Key:          "req-1",
		},
	}, true); err != nil {
		t.Fatalf("WriteWorkflow request: %v", err)
	}

	// Verify normalized task_assignments row.
	var gotAssignee, gotReviewer, gotStatus string
	if err := pool.QueryRow(ctx, `
		SELECT assignee_actor_id, reviewer_actor_id, status
		FROM task_assignments
		WHERE task_id = $1 AND requirement_ref = 'A1'
	`, taskID).Scan(&gotAssignee, &gotReviewer, &gotStatus); err != nil {
		t.Fatalf("query task_assignments: %v", err)
	}
	if gotAssignee != assignee || gotReviewer != reviewer || gotStatus != "review" {
		t.Fatalf("unexpected task_assignments row: assignee=%q reviewer=%q status=%q", gotAssignee, gotReviewer, gotStatus)
	}

	// Verify MyProjectAssignments returns A1 for assignee without jsonb_each.
	mine, err := pg.MyProjectAssignments(ctx, project, assignee)
	if err != nil {
		t.Fatalf("MyProjectAssignments: %v", err)
	}
	if len(mine) != 1 || mine[0].TaskID != taskID || mine[0].Assignment.ID != "A1" {
		t.Fatalf("unexpected MyProjectAssignments: %+v", mine)
	}

	// Verify restricted message & action page ACL for assignee, reviewer, and outsider.
	msg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:        taskID,
		AuthorActorID: owner,
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindQuestion,
		Audience:      AudienceRestricted,
		BodyMarkdown:  "Wave2 secret note " + suffix,
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}
	ap, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:       taskID,
		CreatedBy:    owner,
		Audience:     AudienceRestricted,
		Title:        "Wave2 confirm " + suffix,
		BodyMarkdown: "Body " + suffix,
		Mode:         ActionPageModeConfirm,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	for _, allowed := range []string{assignee, reviewer} {
		msgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
			TaskID:        taskID,
			ViewerActorID: allowed,
			EnforceACL:    true,
		})
		if err != nil || len(msgs) != 1 || msgs[0].ID != msg.ID {
			t.Fatalf("expected %s to see restricted message, got (%d, %v)", allowed, len(msgs), err)
		}
		pages, err := pg.ListActionPages(ctx, ActionPageFilter{
			TaskID:        taskID,
			ViewerActorID: allowed,
			EnforceACL:    true,
		})
		if err != nil || len(pages) != 1 || pages[0].ID != ap.ID {
			t.Fatalf("expected %s to see restricted action page, got (%d, %v)", allowed, len(pages), err)
		}
	}

	outMsgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
		TaskID:        taskID,
		ViewerActorID: outsider,
		EnforceACL:    true,
	})
	if err != nil || len(outMsgs) != 0 {
		t.Fatalf("expected outsider to see 0 restricted messages, got (%d, %v)", len(outMsgs), err)
	}
	outPages, err := pg.ListActionPages(ctx, ActionPageFilter{
		TaskID:        taskID,
		ViewerActorID: outsider,
		EnforceACL:    true,
	})
	if err != nil || len(outPages) != 0 {
		t.Fatalf("expected outsider to see 0 restricted action pages, got (%d, %v)", len(outPages), err)
	}
}
