package store

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStoreTaskSubscriptionsAndLinkProposalTask(t *testing.T) {
	ctx := context.Background()
	st := openIsolatedPostgresStore(t)
	if err := st.UpsertActor(ctx, Actor{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: HashToken("sub-admin-tok"), Active: true}); err != nil {
		t.Fatalf("upsert admin: %v", err)
	}
	if err := st.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("sub-dev1-tok"), Active: true}); err != nil {
		t.Fatalf("upsert dev-1: %v", err)
	}

	task, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Subscription test task",
		CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// Reject non-human/non-agent addresses.
	if _, err := st.UpsertTaskSubscription(ctx, TaskSubscriptionInput{
		TaskID:            task.ID,
		SubscriberAddress: contracts.MailAddressTeamAll,
		ActorID:           "admin",
	}); !errors.Is(err, contracts.ErrInvalidMailAddress) {
		t.Fatalf("expected ErrInvalidMailAddress for team@all, got %v", err)
	}

	// Upsert human and agent subscriptions idempotently.
	sub1, err := st.UpsertTaskSubscription(ctx, TaskSubscriptionInput{
		TaskID:            task.ID,
		SubscriberAddress: "admin@human",
		ActorID:           "admin",
		Source:            TaskSubscriptionSourceAuto,
	})
	if err != nil {
		t.Fatalf("upsert human sub: %v", err)
	}
	if sub1.SubscriberKind != contracts.MailRecipientHuman || sub1.Source != TaskSubscriptionSourceAuto {
		t.Fatalf("unexpected human sub: %+v", sub1)
	}
	sub2, err := st.UpsertTaskSubscription(ctx, TaskSubscriptionInput{
		TaskID:            task.ID,
		SubscriberAddress: "agy@sdd-harness/feat-sub",
		ActorID:           "dev-1",
		SessionID:         "sess-1",
		WorktreeKey:       "sdd-harness/feat-sub",
		Source:            TaskSubscriptionSourceManual,
	})
	if err != nil {
		t.Fatalf("upsert agent sub: %v", err)
	}
	if sub2.SubscriberKind != contracts.MailRecipientAgent || sub2.SessionID != "sess-1" {
		t.Fatalf("unexpected agent sub: %+v", sub2)
	}

	subs, err := st.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("list subs: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("expected 2 subscriptions, got %d", len(subs))
	}

	ids, err := st.ListSubscribedTaskIDs(ctx, "agy@sdd-harness/feat-sub")
	if err != nil {
		t.Fatalf("list subscribed task ids: %v", err)
	}
	if len(ids) != 1 || ids[0] != task.ID {
		t.Fatalf("expected [%s], got %v", task.ID, ids)
	}

	if err := st.DeleteTaskSubscription(ctx, task.ID, "agy@sdd-harness/feat-sub"); err != nil {
		t.Fatalf("delete sub: %v", err)
	}
	subs, err = st.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("list subs after delete: %v", err)
	}
	if len(subs) != 1 || subs[0].SubscriberAddress != "admin@human" {
		t.Fatalf("unexpected subs after delete: %+v", subs)
	}

	// LinkProposalTask idempotency.
	pr, err := st.CreateProposal(ctx, "", "dev-1", contracts.ProposalSpecDelta, "Prop 1", "Body 1")
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}
	if err := st.LinkProposalTask(ctx, pr.ID, task.ID); err != nil {
		t.Fatalf("link proposal task: %v", err)
	}
	if err := st.LinkProposalTask(ctx, pr.ID, task.ID); err != nil {
		t.Fatalf("repeat link proposal task should be idempotent: %v", err)
	}
	gotPr, err := st.GetProposal(ctx, pr.ID)
	if err != nil || gotPr.TaskUUID != task.ID {
		t.Fatalf("expected proposal.TaskUUID=%s, got %+v err=%v", task.ID, gotPr, err)
	}
	gotTask, err := st.GetTask(ctx, task.ID)
	if err != nil || gotTask.SourceProposalID != pr.ID {
		t.Fatalf("expected task.SourceProposalID=%s, got %+v err=%v", pr.ID, gotTask, err)
	}
}
