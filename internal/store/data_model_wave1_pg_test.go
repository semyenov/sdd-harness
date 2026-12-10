package store

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStoreDataModelWave1IndexesSearchAndSubscriptionACL(t *testing.T) {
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

	// 1. Verify targeted indexes and GIN search_vec indexes exist.
	requiredIndexes := []string{
		"idx_proposals_status_created",
		"idx_action_pages_parent_msg",
		"idx_events_spec_id",
		"idx_task_messages_search_vec",
		"idx_action_pages_search_vec",
	}
	for _, idxName := range requiredIndexes {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if !exists {
			t.Errorf("expected index %q to exist in pg_indexes", idxName)
		}
	}

	// 2. Verify auto-subscription on CreateTask / UpdateTask / CreateActionPage and ACL via task_subscriptions.
	suffix := uuid.NewString()[:8]
	dev1 := "w1-dev1-" + suffix
	dev2 := "w1-dev2-" + suffix
	outsider := "w1-out-" + suffix
	for _, id := range []string{dev1, dev2, outsider} {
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

	task, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:     "Wave1 ACL Task " + suffix,
		CreatedBy: dev1,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Assign dev2 via UpdateTask -> should auto-subscribe dev2.
	updatedTask, err := pg.UpdateTask(ctx, task.ID, UpdateTaskInput{
		ExpectedRevision: task.Revision,
		AssigneeActorID:  &dev2,
	})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	if updatedTask.AssigneeActorID != dev2 {
		t.Fatalf("expected assignee %s, got %s", dev2, updatedTask.AssigneeActorID)
	}

	subs, err := pg.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions: %v", err)
	}
	subActors := map[string]bool{}
	for _, s := range subs {
		subActors[s.ActorID] = true
	}
	if !subActors[dev1] || !subActors[dev2] {
		t.Fatalf("expected dev1 and dev2 to be auto-subscribed, got %+v", subs)
	}

	// Post restricted message and restricted action page.
	msg, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:         task.ID,
		AuthorActorID:  dev1,
		AuthorKind:     TaskMessageAuthorHuman,
		Audience:       AudienceRestricted,
		Kind:           TaskMessageKindQuestion,
		RequirementRef: "REQ-W1-" + suffix,
		BodyMarkdown:   "Уникальный полнотекстовый маркер wave1token_" + suffix,
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}

	page, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:       task.ID,
		CreatedBy:    dev1,
		Audience:     AudienceRestricted,
		Title:        "Wave1 Gate " + suffix,
		BodyMarkdown: "Подтверждение wave1page_" + suffix,
		Mode:         ActionPageModeConfirm,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	// dev2 (assignee, subscribed) sees restricted message and page via FTS query.
	dev2Msgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
		TaskID:        task.ID,
		Query:         "wave1token_" + suffix,
		ViewerActorID: dev2,
		EnforceACL:    true,
	})
	if err != nil || len(dev2Msgs) != 1 || dev2Msgs[0].ID != msg.ID {
		t.Fatalf("expected dev2 to find restricted message via FTS+ACL, got len=%d err=%v", len(dev2Msgs), err)
	}

	dev2Pages, err := pg.ListActionPages(ctx, ActionPageFilter{
		TaskID:        task.ID,
		Query:         "wave1page_" + suffix,
		ViewerActorID: dev2,
		EnforceACL:    true,
	})
	if err != nil || len(dev2Pages) != 1 || dev2Pages[0].ID != page.ID {
		t.Fatalf("expected dev2 to find restricted action page via FTS+ACL, got len=%d err=%v", len(dev2Pages), err)
	}

	// outsider cannot see restricted message or page.
	outMsgs, err := pg.ListTaskMessages(ctx, TaskMessageFilter{
		TaskID:        task.ID,
		ViewerActorID: outsider,
		EnforceACL:    true,
	})
	if err != nil || len(outMsgs) != 0 {
		t.Fatalf("expected outsider to see 0 restricted messages, got len=%d err=%v", len(outMsgs), err)
	}

	outPages, err := pg.ListActionPages(ctx, ActionPageFilter{
		TaskID:        task.ID,
		ViewerActorID: outsider,
		EnforceACL:    true,
	})
	if err != nil || len(outPages) != 0 {
		t.Fatalf("expected outsider to see 0 restricted pages, got len=%d err=%v", len(outPages), err)
	}
}
