package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestHandoffsMaintainersConsultAndDraftAnswerMemory(t *testing.T) {
	ctx := context.Background()
	repo := NewMemoryStore()
	runHandoffAndDelegationSuite(t, ctx, repo)
}

func runHandoffAndDelegationSuite(t *testing.T, ctx context.Context, repo Repository) {
	t.Helper()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	dev1 := "dev1-" + suffix
	dev2 := "dev2-" + suffix
	dev3 := "dev3-" + suffix
	dev4 := "dev4-" + suffix
	for _, id := range []string{dev1, dev2, dev3, dev4} {
		if err := repo.UpsertActor(ctx, Actor{
			ID:        id,
			Name:      id,
			Role:      contracts.RoleMember,
			TokenHash: HashToken("tok-" + id),
			Active:    true,
		}); err != nil {
			t.Fatalf("UpsertActor(%s): %v", id, err)
		}
	}

	// 1. DeleteCapabilityMaintainer parity.
	capName := "cap-" + suffix
	if _, err := repo.UpsertCapabilityMaintainer(ctx, capName, dev2); err != nil {
		t.Fatalf("UpsertCapabilityMaintainer: %v", err)
	}
	deleted, err := repo.DeleteCapabilityMaintainer(ctx, capName)
	if err != nil || !deleted {
		t.Fatalf("DeleteCapabilityMaintainer = (%v, %v), want (true, nil)", deleted, err)
	}
	deletedAgain, err := repo.DeleteCapabilityMaintainer(ctx, capName)
	if err != nil || deletedAgain {
		t.Fatalf("DeleteCapabilityMaintainer second = (%v, %v), want (false, nil)", deletedAgain, err)
	}

	task, err := repo.CreateTask(ctx, CreateTaskInput{
		Title:           "Handoff Task " + suffix,
		TicketKey:       "HND-" + suffix[len(suffix)-6:],
		CreatedBy:       dev1,
		AssigneeActorID: dev1,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 2. ContextRefs sanitization blocks traversal & host paths.
	if _, _, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:      task.ID,
		FromActorID: dev1,
		ToActorID:   dev2,
		Summary:     "bad ref",
		ContextRefs: []string{"../secret.env"},
	}); !errors.Is(err, ErrHandoffInput) {
		t.Fatalf("expected ErrHandoffInput for traversal context_ref, got %v", err)
	}

	// 3. Lease held by dev1 -> accept handoff with transfer_lease=true transfers to accepting session.
	wk1 := "repo/feat-handoff-1-" + suffix
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wk1,
		TaskID:      task.ID,
		ActorID:     dev1,
		AgentKind:   "codex",
		SessionID:   "sess-1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	h1, isNew, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:           task.ID,
		FromActorID:      dev1,
		FromExecutorKind: string(contracts.ExecutorAgent),
		FromAgentKind:    "codex",
		FromSessionID:    "sess-1",
		ToActorID:        dev2,
		Capability:       "action-pages",
		WorktreeKey:      wk1,
		TransferLease:    true,
		Summary:          "Take over API wiring",
		ContextRefs:      []string{"internal/api/handoffs.go", "viking://resources/spec"},
		IdempotencyKey:   "idem-1-" + suffix,
	})
	if err != nil || !isNew {
		t.Fatalf("CreateTaskHandoff: (%v, %v)", isNew, err)
	}
	// Idempotent replay with identical canonical payload succeeds.
	h1Replay, isNew2, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:         task.ID,
		FromActorID:    dev1,
		ToActorID:      dev2,
		Capability:     "action-pages",
		WorktreeKey:    wk1,
		TransferLease:  true,
		Summary:        "Take over API wiring",
		ContextRefs:    []string{"internal/api/handoffs.go", "viking://resources/spec"},
		IdempotencyKey: "idem-1-" + suffix,
	})
	if err != nil || isNew2 || h1Replay.ID != h1.ID {
		t.Fatalf("idempotent replay failed: id=%s new=%v err=%v", h1Replay.ID, isNew2, err)
	}
	// Replay with mutated canonical fields under same idempotency key returns ErrConflict.
	if _, _, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:         task.ID,
		FromActorID:    dev1,
		ToActorID:      dev2,
		Summary:        "Take over API wiring",
		IdempotencyKey: "idem-1-" + suffix,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for mutated idempotency replay, got %v", err)
	}

	acc, err := repo.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h1.ID,
		ActingActorID: dev2,
		AgentKind:     "agy",
		SessionID:     "sess-2",
		Note:          "Taking over now",
		LeaseTTL:      2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff: %v", err)
	}
	if acc.Handoff.Status != TaskHandoffStatusAccepted {
		t.Fatalf("status = %s, want accepted", acc.Handoff.Status)
	}
	if acc.Task.AssigneeActorID != dev2 || acc.Task.Revision <= task.Revision {
		t.Fatalf("task assignee/revision not updated atomically: assignee=%s rev=%d", acc.Task.AssigneeActorID, acc.Task.Revision)
	}
	if !acc.LeaseTransferred {
		t.Fatalf("expected LeaseTransferred=true")
	}
	leaseAfter, err := repo.GetAgentLease(ctx, wk1)
	if err != nil || leaseAfter.ActorID != dev2 || leaseAfter.SessionID != "sess-2" {
		t.Fatalf("lease after transfer = (%+v, %v)", leaseAfter, err)
	}
	subsAfterAccept, err := repo.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions after AcceptTaskHandoff: %v", err)
	}
	foundToActorSub := false
	for _, sub := range subsAfterAccept {
		if sub.ActorID == dev2 {
			foundToActorSub = true
			break
		}
	}
	if !foundToActorSub {
		t.Fatalf("expected handoff recipient %q to be subscribed in task_subscriptions, got %+v", dev2, subsAfterAccept)
	}

	// Re-accepting or declining an already accepted handoff must fail with ErrHandoffInvalidTransition.
	if _, err := repo.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{HandoffID: h1.ID, ActingActorID: dev2}); !errors.Is(err, ErrHandoffInvalidTransition) {
		t.Fatalf("expected ErrHandoffInvalidTransition on second accept, got %v", err)
	}
	if _, err := repo.DeclineTaskHandoff(ctx, h1.ID, dev2, "too late"); !errors.Is(err, ErrHandoffInvalidTransition) {
		t.Fatalf("expected ErrHandoffInvalidTransition on decline after accept, got %v", err)
	}

	// Complete accepted handoff.
	comp, err := repo.CompleteTaskHandoff(ctx, h1.ID, dev2, "done")
	if err != nil || comp.Status != TaskHandoffStatusCompleted {
		t.Fatalf("CompleteTaskHandoff = (%+v, %v)", comp, err)
	}

	// 4. Third-party active lease must NOT be stolen by non-admin handoff accept.
	wk3 := "repo/feat-handoff-3-" + suffix
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wk3,
		TaskID:      task.ID,
		ActorID:     dev3,
		AgentKind:   "codex",
		SessionID:   "sess-3",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease third party: %v", err)
	}
	hThird, _, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   dev2,
		ToActorID:     dev1,
		WorktreeKey:   wk3,
		TransferLease: true,
		Summary:       "Third-party lease check",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff third party: %v", err)
	}
	accThird, err := repo.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     hThird.ID,
		ActingActorID: dev1,
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff third party: %v", err)
	}
	if !accThird.LeaseTransferSkipped || accThird.LeaseTransferred || accThird.LeaseReleased {
		t.Fatalf("expected LeaseTransferSkipped=true, got %+v", accThird)
	}
	lease3, _ := repo.GetAgentLease(ctx, wk3)
	if lease3.ActorID != dev3 {
		t.Fatalf("third-party lease was unexpectedly modified: %+v", lease3)
	}

	// 5. Decline keeps assignee & lease intact.
	hDecline, _, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   dev1,
		ToActorID:     dev2,
		WorktreeKey:   wk1,
		TransferLease: true,
		Summary:       "Decline test",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff decline: %v", err)
	}
	dec, err := repo.DeclineTaskHandoff(ctx, hDecline.ID, dev2, "busy")
	if err != nil || dec.Status != TaskHandoffStatusDeclined {
		t.Fatalf("DeclineTaskHandoff = (%+v, %v)", dec, err)
	}
	taskAfterDecline, _ := repo.GetTask(ctx, task.ID)
	if taskAfterDecline.AssigneeActorID != dev1 {
		t.Fatalf("assignee changed after decline: got %s want %s", taskAfterDecline.AssigneeActorID, dev1)
	}

	// 6. Consult: self-consult rejected, hop 1 -> hop 2 allowed, hop 3 rejected, cycle rejected, quota=10 enforced.
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    dev1,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev1,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "self consult",
	}, nil); !errors.Is(err, ErrConsultSelf) {
		t.Fatalf("expected ErrConsultSelf, got %v", err)
	}

	c1, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    dev1,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "hop 1 question",
	}, nil)
	if err != nil || c1.HopCount != 1 {
		t.Fatalf("consult hop 1 = (%+v, %v)", c1, err)
	}

	// Cycle: dev2 tries to consult back to dev1 on c1.
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         c1.ID,
		AuthorActorID:    dev2,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev1,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "cycle back to dev1",
	}, nil); !errors.Is(err, ErrConsultCycle) {
		t.Fatalf("expected ErrConsultCycle, got %v", err)
	}

	// Hop 2: dev2 -> dev3 allowed.
	c2, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         c1.ID,
		AuthorActorID:    dev2,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev3,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "hop 2 question",
	}, nil)
	if err != nil || c2.HopCount != 2 || c2.DelegationRootID != c1.ID {
		t.Fatalf("consult hop 2 = (%+v, %v)", c2, err)
	}

	// Hop 3: dev3 -> dev4 rejected with ErrConsultHopLimit.
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         c2.ID,
		AuthorActorID:    dev3,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev4,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "hop 3 too deep",
	}, nil); !errors.Is(err, ErrConsultHopLimit) {
		t.Fatalf("expected ErrConsultHopLimit, got %v", err)
	}

	// Non-consult intermediate reply on c2 must NOT reset consult hop_count or cycle checks!
	midReply, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         c2.ID,
		AuthorActorID:    dev3,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindReply,
		BodyMarkdown:     "intermediate reply",
	}, nil)
	if err != nil {
		t.Fatalf("intermediate reply: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         midReply.ID,
		AuthorActorID:    dev3,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev4,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "bypass attempt via reply",
	}, nil); !errors.Is(err, ErrConsultHopLimit) {
		t.Fatalf("expected ErrConsultHopLimit even through non-consult parent, got %v", err)
	}
	// Re-targeting an already-consulted recipient (dev2) under c1 must trigger ErrConsultCycle.
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		ParentID:         c1.ID,
		AuthorActorID:    dev3,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "cycle back to recipient dev2",
	}, nil); !errors.Is(err, ErrConsultCycle) {
		t.Fatalf("expected ErrConsultCycle when re-targeting ancestor recipient, got %v", err)
	}

	// Recipient's OWN active lease must NOT be destroyed when accepting handoff with SessionID="".
	wkOwn := "repo/feat-own-" + suffix
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wkOwn,
		TaskID:      task.ID,
		ActorID:     dev2,
		AgentKind:   "agy",
		SessionID:   "sess-dev2-own",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease own: %v", err)
	}
	hOwn, _, err := repo.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   dev1,
		ToActorID:     dev2,
		WorktreeKey:   wkOwn,
		TransferLease: true,
		Summary:       "Preserve recipient own lease",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff own lease: %v", err)
	}
	accOwn, err := repo.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     hOwn.ID,
		ActingActorID: dev2,
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff own lease: %v", err)
	}
	if accOwn.LeaseReleased {
		t.Fatalf("must not release recipient's own active lease")
	}
	ownLeaseAfter, _ := repo.GetAgentLease(ctx, wkOwn)
	if ownLeaseAfter.State != AgentLeaseStateWorking || ownLeaseAfter.SessionID != "sess-dev2-own" {
		t.Fatalf("recipient's own lease was corrupted: %+v", ownLeaseAfter)
	}

	// Consult hourly quota (10/hr): dev1 already sent 1 consult to dev2; 9 more succeed, 11th fails.
	for i := range DefaultAgentConsultHourlyQuota - 1 {
		if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
			TaskID:           task.ID,
			AuthorActorID:    dev1,
			AuthorKind:       TaskMessageAuthorAgent,
			RecipientActorID: dev2,
			Kind:             TaskMessageKindConsult,
			BodyMarkdown:     fmt.Sprintf("quota consult %d", i),
		}, nil); err != nil {
			t.Fatalf("consult %d unexpectedly failed: %v", i+2, err)
		}
	}
	if _, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    dev1,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "over consult quota",
	}, nil); !errors.Is(err, ErrConsultQuotaExceeded) {
		t.Fatalf("expected ErrConsultQuotaExceeded on 11th consult, got %v", err)
	}

	// 7. draft_answer + SetTaskMessageActionPage.
	draft, _, err := repo.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    dev3,
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: dev2,
		Kind:             TaskMessageKindDraftAnswer,
		BodyMarkdown:     "Proposed answer for maintainer signoff",
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage(draft_answer): %v", err)
	}
	page, _, err := repo.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindSignoff,
		GateLevel:        GateLevelL2,
		TaskID:           task.ID,
		CreatedBy:        dev3,
		RecipientActorID: dev2,
		ParentMessageID:  draft.ID,
		Title:            "Sign draft",
		BodyMarkdown:     draft.BodyMarkdown,
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage(signoff): %v", err)
	}
	if err := repo.SetTaskMessageActionPage(ctx, draft.ID, page.ID); err != nil {
		t.Fatalf("SetTaskMessageActionPage: %v", err)
	}
	reloaded, err := repo.GetTaskMessage(ctx, draft.ID)
	if err != nil || reloaded.ActionPageID != page.ID {
		t.Fatalf("reloaded draft ActionPageID = %q, want %q (err=%v)", reloaded.ActionPageID, page.ID, err)
	}
}

func seedTestActor(t *testing.T, ctx context.Context, repo Repository, id string, role contracts.Role) {
	t.Helper()
	if err := repo.UpsertActor(ctx, Actor{
		ID:        id,
		Name:      id,
		Role:      role,
		TokenHash: HashToken("tok-" + id),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor(%s): %v", id, err)
	}
}

func hasSubscriberActor(subs []TaskSubscription, actorID string) bool {
	for _, sub := range subs {
		if sub.ActorID == actorID {
			return true
		}
	}
	return false
}

func TestMemoryStoreWave1To3SubscriptionAndACLParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	for _, id := range []string{"dev-1", "dev-2", "dev-3", "sub-manual", "outsider"} {
		seedTestActor(t, ctx, mem, id, contracts.RoleMember)
	}

	task, err := mem.CreateTask(ctx, CreateTaskInput{
		Title:     "Wave parity task",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	subs, err := mem.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions after create: %v", err)
	}
	if !hasSubscriberActor(subs, "dev-1") {
		t.Fatalf("expected creator dev-1 in task_subscriptions, got %+v", subs)
	}

	assignee := "dev-2"
	task, err = mem.UpdateTask(ctx, task.ID, UpdateTaskInput{
		ExpectedRevision: task.Revision,
		AssigneeActorID:  &assignee,
	})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	subs, err = mem.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions after update: %v", err)
	}
	if !hasSubscriberActor(subs, "dev-2") {
		t.Fatalf("expected assignee dev-2 in task_subscriptions, got %+v", subs)
	}

	// WriteWorkflow subscribes assignee and pending reviewer.
	spec := WorkflowVersion{Requirements: map[string]string{"R1": "Check ACL"}}
	ver := digest(spec)
	r1, err := mem.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{Key: "d1", Expected: 0, Action: "draft", Spec: &spec}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow draft: %v", err)
	}
	r2, err := mem.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{Key: "a1", Expected: r1.Revision, Action: "approve", Version: ver}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow approve: %v", err)
	}
	r3, err := mem.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{
		Key: "as1", Expected: r2.Revision, Action: "assign",
		AssignmentID: "A1", Assignee: "dev-2", Requirements: []string{"R1"}, Version: ver, Outcome: "ok", Criterion: "tests",
	}, true)
	if err != nil {
		t.Fatalf("WriteWorkflow assign: %v", err)
	}
	if _, err := mem.WriteWorkflow(ctx, task.ID, "dev-2", WorkflowCommand{
		Key: "sub1", Expected: r3.Revision, Action: "submit",
		AssignmentID: "A1", Version: ver, Result: "done", Check: "ok",
	}, false); err != nil {
		t.Fatalf("WriteWorkflow submit: %v", err)
	}
	wf, err := mem.ReadWorkflow(ctx, task.ID)
	if err != nil {
		t.Fatalf("ReadWorkflow: %v", err)
	}
	if _, err := mem.WriteWorkflow(ctx, task.ID, "dev-1", WorkflowCommand{
		Key: "req1", Expected: wf.Revision, Action: "request",
		Decision: &WorkflowDecision{
			SubmissionID: wf.Assignments["A1"].SubmissionID,
			Reviewer:     "dev-3",
			Action:       "accept",
			Version:      ver,
			Assignment:   "A1",
			Key:          "req1",
		},
	}, true); err != nil {
		t.Fatalf("WriteWorkflow request: %v", err)
	}

	subs, err = mem.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions after workflow: %v", err)
	}
	if !hasSubscriberActor(subs, "dev-3") {
		t.Fatalf("expected workflow reviewer dev-3 in task_subscriptions, got %+v", subs)
	}

	// Manual subscriber should gain restricted visibility via m.taskSubscriptions.
	if _, err := mem.UpsertTaskSubscription(ctx, TaskSubscriptionInput{
		TaskID:            task.ID,
		SubscriberAddress: "sub-manual@human",
		Source:            TaskSubscriptionSourceManual,
	}); err != nil {
		t.Fatalf("UpsertTaskSubscription: %v", err)
	}

	if _, _, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindQuestion,
		Audience:      AudienceRestricted,
		BodyMarkdown:  "restricted body",
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}
	if _, _, err := mem.CreateActionPage(ctx, ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     AudienceRestricted,
		Title:        "Restricted page",
		BodyMarkdown: "Secret",
		Mode:         ActionPageModeConfirm,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	for _, allowed := range []string{"dev-1", "dev-2", "dev-3", "sub-manual"} {
		msgs, err := mem.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, ViewerActorID: allowed, EnforceACL: true})
		if err != nil || len(msgs) != 1 {
			t.Fatalf("expected %s to see restricted message, got len=%d err=%v", allowed, len(msgs), err)
		}
		pages, err := mem.ListActionPages(ctx, ActionPageFilter{TaskID: task.ID, ViewerActorID: allowed, EnforceACL: true})
		if err != nil || len(pages) != 1 {
			t.Fatalf("expected %s to see restricted action page, got len=%d err=%v", allowed, len(pages), err)
		}
	}

	outMsgs, err := mem.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, ViewerActorID: "outsider", EnforceACL: true})
	if err != nil || len(outMsgs) != 0 {
		t.Fatalf("outsider must not see restricted message, got len=%d err=%v", len(outMsgs), err)
	}
	outPages, err := mem.ListActionPages(ctx, ActionPageFilter{TaskID: task.ID, ViewerActorID: "outsider", EnforceACL: true})
	if err != nil || len(outPages) != 0 {
		t.Fatalf("outsider must not see restricted action page, got len=%d err=%v", len(outPages), err)
	}
}

func TestMemoryStoreProposalFKAndPinSyncParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	seedTestActor(t, ctx, mem, "dev-1", contracts.RoleMember)

	pr, err := mem.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Decision 1", "Body")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	matURI := "viking://resources/docs/pin-sync.md"
	mat, _, err := mem.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "docs/pin-sync.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   matURI,
		Title:       "Pin Sync Doc",
		BodyText:    "# Pin Sync",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}

	task, err := mem.CreateTask(ctx, CreateTaskInput{
		Title:            "Task with proposal and pin",
		CreatedBy:        "dev-1",
		SourceProposalID: pr.ID,
		PinnedURIs:       []string{matURI},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	gotProp, err := mem.GetProposal(ctx, pr.ID)
	if err != nil {
		t.Fatalf("GetProposal: %v", err)
	}
	if gotProp.TaskUUID != task.ID {
		t.Fatalf("proposal TaskUUID = %q, want %q", gotProp.TaskUUID, task.ID)
	}
	if task.ProposalsCount != 1 {
		t.Fatalf("task ProposalsCount = %d, want 1", task.ProposalsCount)
	}
	if task.PinsCount != 1 {
		t.Fatalf("task PinsCount = %d, want 1", task.PinsCount)
	}
	pins, err := mem.TaskPins(ctx, task.ID)
	if err != nil || len(pins) != 1 || pins[0].ID != mat.ID {
		t.Fatalf("TaskPins after create = (%+v, %v), want material %s", pins, err, mat.ID)
	}

	emptyURIs := []string{}
	updated, err := mem.UpdateTask(ctx, task.ID, UpdateTaskInput{
		ExpectedRevision: task.Revision,
		PinnedURIs:       &emptyURIs,
	})
	if err != nil {
		t.Fatalf("UpdateTask clear pins: %v", err)
	}
	if updated.PinsCount != 0 {
		t.Fatalf("updated PinsCount = %d, want 0", updated.PinsCount)
	}
	pinsAfter, err := mem.TaskPins(ctx, task.ID)
	if err != nil || len(pinsAfter) != 0 {
		t.Fatalf("TaskPins after clear = (%+v, %v), want empty", pinsAfter, err)
	}
}

func TestMemoryStoreCreateActionPageAutoSubscribes(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	for _, id := range []string{"dev-1", "dev-2", "outsider"} {
		seedTestActor(t, ctx, mem, id, contracts.RoleMember)
	}
	task, err := mem.CreateTask(ctx, CreateTaskInput{Title: "AP sub task", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, _, err := mem.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		Audience:         AudienceRestricted,
		Title:            "Confirm",
		BodyMarkdown:     "Please confirm",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	subs, err := mem.ListTaskSubscriptions(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions: %v", err)
	}
	if !hasSubscriberActor(subs, "dev-1") || !hasSubscriberActor(subs, "dev-2") {
		t.Fatalf("expected dev-1 and dev-2 in task_subscriptions, got %+v", subs)
	}

	// Verify dev-2 can view an unrelated restricted message on the same task via task_subscriptions.
	if _, _, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorHuman,
		Kind:          TaskMessageKindQuestion,
		Audience:      AudienceRestricted,
		BodyMarkdown:  "restricted note for subscribers",
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}
	msgs, err := mem.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID, ViewerActorID: "dev-2", EnforceACL: true})
	if err != nil || len(msgs) != 1 {
		t.Fatalf("expected dev-2 to see restricted message via subscription, got len=%d err=%v", len(msgs), err)
	}

	// Verify CreateActionPage honors injected clock and ResolveProjectTask subscribes actor on existing unbound task.
	fixedT := time.Date(2026, 7, 1, 9, 30, 0, 0, time.UTC)
	mem.SetClock(func() time.Time { return fixedT })
	apClock, _, err := mem.CreateActionPage(ctx, ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Title:        "Clock AP",
		BodyMarkdown: "Clock body",
		Mode:         ActionPageModeConfirm,
		Options:      []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil || !apClock.CreatedAt.Equal(fixedT) {
		t.Fatalf("MemoryStore CreateActionPage CreatedAt = %v, want %v (err=%v)", apClock.CreatedAt, fixedT, err)
	}
	unboundTask, err := mem.CreateTask(ctx, CreateTaskInput{
		TicketKey: "BND-1",
		Title:     "Unbound task",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask unbound: %v", err)
	}
	if _, err := mem.ResolveProjectTask(ctx, ProjectTaskKey{Project: "alpha", Ticket: "BND-1"}, "Unbound task", "dev-2", unboundTask.ID); err != nil {
		t.Fatalf("ResolveProjectTask bind existing: %v", err)
	}
	boundSubs, err := mem.ListTaskSubscriptions(ctx, unboundTask.ID)
	if err != nil || !hasSubscriberActor(boundSubs, "dev-2") {
		t.Fatalf("expected dev-2 subscribed when binding existing task, got (%+v, %v)", boundSubs, err)
	}
}

func TestMemoryStoreMessageActionPageResolutionParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	for _, id := range []string{"dev-1", "dev-2"} {
		seedTestActor(t, ctx, mem, id, contracts.RoleMember)
	}
	task, err := mem.CreateTask(ctx, CreateTaskInput{Title: "Msg AP link", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	msg1, _, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:         task.ID,
		AuthorActorID:  "dev-1",
		AuthorKind:     TaskMessageAuthorAgent,
		Kind:           TaskMessageKindDraftAnswer,
		BodyMarkdown:   "Draft 1",
		IdempotencyKey: "msg-ap-1",
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage msg1: %v", err)
	}
	// Link purely via CreateActionPage(ParentMessageID) without calling SetTaskMessageActionPage.
	ap1, _, err := mem.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindSignoff,
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		ParentMessageID:  msg1.ID,
		Title:            "Signoff 1",
		BodyMarkdown:     "Draft 1",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage ap1: %v", err)
	}
	gotMsg1, err := mem.GetTaskMessage(ctx, msg1.ID)
	if err != nil || gotMsg1.ActionPageID != ap1.ID {
		t.Fatalf("GetTaskMessage(msg1).ActionPageID = %q, want %q (err=%v)", gotMsg1.ActionPageID, ap1.ID, err)
	}
	listed, err := mem.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID})
	if err != nil || len(listed) != 1 || listed[0].ActionPageID != ap1.ID {
		t.Fatalf("ListTaskMessages ActionPageID = %+v (err=%v), want %q", listed, err, ap1.ID)
	}
	replayed, isNew, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:         task.ID,
		AuthorActorID:  "dev-1",
		AuthorKind:     TaskMessageAuthorAgent,
		Kind:           TaskMessageKindDraftAnswer,
		BodyMarkdown:   "Draft 1",
		IdempotencyKey: "msg-ap-1",
	}, nil)
	if err != nil || isNew || replayed.ActionPageID != ap1.ID {
		t.Fatalf("idempotent replay ActionPageID = %q (isNew=%v, err=%v), want %q", replayed.ActionPageID, isNew, err, ap1.ID)
	}

	// Link via SetTaskMessageActionPage must set actionPages[id].ParentMessageID.
	msg2, _, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorAgent,
		Kind:          TaskMessageKindDraftAnswer,
		BodyMarkdown:  "Draft 2",
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage msg2: %v", err)
	}
	ap2, _, err := mem.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindSignoff,
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		Title:            "Signoff 2",
		BodyMarkdown:     "Draft 2",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage ap2: %v", err)
	}
	if err := mem.SetTaskMessageActionPage(ctx, msg2.ID, ap2.ID); err != nil {
		t.Fatalf("SetTaskMessageActionPage: %v", err)
	}
	gotAP2, err := mem.GetActionPage(ctx, ap2.ID)
	if err != nil || gotAP2.ParentMessageID != msg2.ID {
		t.Fatalf("GetActionPage(ap2).ParentMessageID = %q, want %q (err=%v)", gotAP2.ParentMessageID, msg2.ID, err)
	}

	// Re-linking ap1 from msg1 to msg2 must clear stale ActionPageID on msg1 across Get, List, and replay.
	if err := mem.SetTaskMessageActionPage(ctx, msg2.ID, ap1.ID); err != nil {
		t.Fatalf("re-link ap1 to msg2: %v", err)
	}
	gotMsg1After, err := mem.GetTaskMessage(ctx, msg1.ID)
	if err != nil || gotMsg1After.ActionPageID != "" {
		t.Fatalf("expected stale ActionPageID cleared on msg1 after re-link, got %q (err=%v)", gotMsg1After.ActionPageID, err)
	}
	replayedAfter, isNewAfter, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:         task.ID,
		AuthorActorID:  "dev-1",
		AuthorKind:     TaskMessageAuthorAgent,
		Kind:           TaskMessageKindDraftAnswer,
		BodyMarkdown:   "Draft 1",
		IdempotencyKey: "msg-ap-1",
	}, nil)
	if err != nil || isNewAfter || replayedAfter.ActionPageID != "" {
		t.Fatalf("expected empty ActionPageID on msg1 replay after re-link, got %q (isNew=%v, err=%v)", replayedAfter.ActionPageID, isNewAfter, err)
	}
	listedAfter, err := mem.ListTaskMessages(ctx, TaskMessageFilter{TaskID: task.ID})
	if err != nil || len(listedAfter) != 2 || listedAfter[0].ActionPageID != "" {
		t.Fatalf("expected msg1 ActionPageID cleared in ListTaskMessages, got %+v (err=%v)", listedAfter, err)
	}

	// PostTaskMessage with non-empty ActionPageID must set actionPages[id].ParentMessageID.
	ap3, _, err := mem.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindSignoff,
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		Title:            "Signoff 3",
		BodyMarkdown:     "Draft 3",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage ap3: %v", err)
	}
	msg3, _, err := mem.PostTaskMessage(ctx, TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    TaskMessageAuthorAgent,
		Kind:          TaskMessageKindDraftAnswer,
		ActionPageID:  ap3.ID,
		BodyMarkdown:  "Draft 3",
	}, nil)
	if err != nil {
		t.Fatalf("PostTaskMessage msg3: %v", err)
	}
	gotAP3, err := mem.GetActionPage(ctx, ap3.ID)
	if err != nil || gotAP3.ParentMessageID != msg3.ID {
		t.Fatalf("GetActionPage(ap3).ParentMessageID = %q, want %q (err=%v)", gotAP3.ParentMessageID, msg3.ID, err)
	}
}

func TestMemoryStoreMyProjectAssignmentsParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	seedTestActor(t, ctx, mem, "dev-1", contracts.RoleMember)

	// Create task directly with ProjectKey (not via ResolveProjectTask).
	task, err := mem.CreateTask(ctx, CreateTaskInput{
		ProjectKey: "alpha",
		TicketKey:  "ALP-1",
		Title:      "Direct project task",
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	raw, err := json.Marshal(workflowRecord{
		Workflow: Workflow{
			Revision: 1,
			Assignments: map[string]Assignment{
				"A_PENDING":  {ID: "A_PENDING", Assignee: "dev-1", Requirements: []string{"R1"}, Status: "pending", Coverage: map[string]int64{"R1": 1}},
				"A_LEGACY":   {ID: "A_LEGACY", Assignee: "dev-1", Requirements: []string{"R2"}, Status: "accepted"},
				"A_COVERED":  {ID: "A_COVERED", Assignee: "dev-1", Requirements: []string{"R3"}, Status: "accepted", Coverage: map[string]int64{"R3": 1}},
				"A_WITHDRAW": {ID: "A_WITHDRAW", Assignee: "dev-1", Requirements: []string{"R4"}, Status: "withdrawn"},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal workflow: %v", err)
	}
	mem.mu.Lock()
	if mem.workflows == nil {
		mem.workflows = make(map[string][]byte)
	}
	mem.workflows[task.ID] = raw
	mem.mu.Unlock()

	items, err := mem.MyProjectAssignments(ctx, "ALPHA", "dev-1")
	if err != nil {
		t.Fatalf("MyProjectAssignments: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("MyProjectAssignments len = %d, want 2: %+v", len(items), items)
	}
	if items[0].Assignment.ID != "A_LEGACY" || items[0].Assignment.Status != "revisit" || items[0].Assignment.Revisit["R2"] != "unknown_coverage" {
		t.Fatalf("unexpected legacy assignment: %+v", items[0])
	}
	if items[1].Assignment.ID != "A_PENDING" || items[1].Ticket != "ALP-1" {
		t.Fatalf("unexpected pending assignment: %+v", items[1])
	}
}

func TestMemoryStoreAcceptHandoffSessionConflictAtomic(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	seedTestActor(t, ctx, mem, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, mem, "dev-2", contracts.RoleMember)

	task, err := mem.CreateTask(ctx, CreateTaskInput{
		ProjectKey:      "alpha",
		Title:           "Handoff session conflict",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	wk := "repo/feat-session-conflict"
	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, AgentLease{
		WorktreeKey: wk,
		TaskID:      task.ID,
		ActorID:     "dev-1",
		AgentKind:   "codex",
		SessionID:   "sess-dev1",
		Phase:       contracts.PhaseImplement,
		State:       AgentLeaseStateWorking,
	}, 2*time.Minute, false, false); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}

	h, _, err := mem.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:        task.ID,
		FromActorID:   "dev-1",
		ToActorID:     "dev-2",
		WorktreeKey:   wk,
		TransferLease: true,
		Summary:       "Transfer lease",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff: %v", err)
	}

	// dev-2 attempts to accept using dev-1's existing session -> must return ErrConflict atomically.
	if _, err := mem.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "dev-2",
		AgentKind:     "agy",
		SessionID:     "sess-dev1",
		LeaseTTL:      2 * time.Minute,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for cross-actor session hijack, got %v", err)
	}

	gotH, err := mem.GetTaskHandoff(ctx, h.ID)
	if err != nil || gotH.Status != TaskHandoffStatusOpen {
		t.Fatalf("handoff mutated after ErrConflict: %+v (err=%v)", gotH, err)
	}
	gotT, err := mem.GetTask(ctx, task.ID)
	if err != nil || gotT.AssigneeActorID != "dev-1" || gotT.Revision != task.Revision {
		t.Fatalf("task mutated after ErrConflict: %+v (err=%v)", gotT, err)
	}
	gotLease, err := mem.GetAgentLease(ctx, wk)
	if err != nil || gotLease.ActorID != "dev-1" || gotLease.SessionID != "sess-dev1" {
		t.Fatalf("lease mutated after ErrConflict: %+v (err=%v)", gotLease, err)
	}
	subsAfterConflict, err := mem.ListTaskSubscriptions(ctx, task.ID)
	if err != nil || hasSubscriberActor(subsAfterConflict, "dev-2") {
		t.Fatalf("dev-2 must not be subscribed after rejected ErrConflict accept: %+v (err=%v)", subsAfterConflict, err)
	}

	// Accepting with dev-2's own session creates/updates agent_sessions for dev-2.
	acc, err := mem.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "dev-2",
		AgentKind:     "agy",
		SessionID:     "sess-dev2",
		LeaseTTL:      2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff with own session: %v", err)
	}
	if !acc.LeaseTransferred || acc.Task.ProjectKey != "alpha" {
		t.Fatalf("unexpected accept result: %+v", acc)
	}
	sess, err := mem.GetAgentSession(ctx, "sess-dev2")
	if err != nil || sess.ActorID != "dev-2" || sess.Status != AgentSessionStatusActive {
		t.Fatalf("expected active agent session for dev-2, got (%+v, %v)", sess, err)
	}
}

func TestPGStoreCreateTaskAtomicRollback(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, pg, "dev-2", contracts.RoleMember)

	matURI := "viking://resources/docs/tx-atomic.md"
	if _, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "docs/tx-atomic.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   matURI,
		Title:       "TX Doc",
		BodyText:    "# TX",
	}); err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}
	p1, err := pg.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "P1", "Body 1")
	if err != nil {
		t.Fatalf("CreateProposal P1: %v", err)
	}
	p2, err := pg.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "P2", "Body 2")
	if err != nil {
		t.Fatalf("CreateProposal P2: %v", err)
	}
	if _, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:            "Owner Task",
		CreatedBy:        "dev-1",
		SourceProposalID: p1.ID,
	}); err != nil {
		t.Fatalf("CreateTask T0: %v", err)
	}

	assertNoRows := func(taskID string) {
		t.Helper()
		for _, q := range []string{
			`SELECT COUNT(*) FROM tasks WHERE id = $1`,
			`SELECT COUNT(*) FROM task_material_pins WHERE task_id = $1`,
			`SELECT COUNT(*) FROM task_subscriptions WHERE task_id = $1`,
		} {
			var n int
			if err := pool.QueryRow(ctx, q, taskID).Scan(&n); err != nil {
				t.Fatalf("count query %s: %v", q, err)
			}
			if n != 0 {
				t.Fatalf("expected 0 rows for aborted task %s in %s, got %d", taskID, q, n)
			}
		}
	}

	// Already-linked proposal -> ErrConflict with full rollback.
	abortedConflictID := uuid.NewString()
	if _, err := pg.CreateTask(ctx, CreateTaskInput{
		ID:               abortedConflictID,
		Title:            "Aborted Conflict",
		CreatedBy:        "dev-1",
		AssigneeActorID:  "dev-2",
		SourceProposalID: p1.ID,
		PinnedURIs:       []string{matURI},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for already-linked proposal, got %v", err)
	}
	assertNoRows(abortedConflictID)

	// Missing proposal -> ErrNotFound with full rollback.
	abortedMissingID := uuid.NewString()
	if _, err := pg.CreateTask(ctx, CreateTaskInput{
		ID:               abortedMissingID,
		Title:            "Aborted Missing",
		CreatedBy:        "dev-1",
		AssigneeActorID:  "dev-2",
		SourceProposalID: "nonexistent-proposal-id",
		PinnedURIs:       []string{matURI},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing proposal, got %v", err)
	}
	assertNoRows(abortedMissingID)

	// Positive atomic commit.
	created, err := pg.CreateTask(ctx, CreateTaskInput{
		Title:            "Committed Task",
		CreatedBy:        "dev-1",
		AssigneeActorID:  "dev-2",
		SourceProposalID: p2.ID,
		PinnedURIs:       []string{matURI},
	})
	if err != nil {
		t.Fatalf("CreateTask committed: %v", err)
	}
	if created.SourceProposalID != p2.ID || created.PinsCount != 1 || len(created.PinnedURIs) != 1 {
		t.Fatalf("unexpected committed task: %+v", created)
	}
	subs, err := pg.ListTaskSubscriptions(ctx, created.ID)
	if err != nil || !hasSubscriberActor(subs, "dev-1") || !hasSubscriberActor(subs, "dev-2") {
		t.Fatalf("expected dev-1 and dev-2 subscribed, got (%+v, %v)", subs, err)
	}
}

func TestPGStoreCreateRecoverySnapshotCursorAndMarshalErrors(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleAdmin)

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := pg.CreateRecoverySnapshot(canceledCtx, "dev-1", "all", 50, time.Minute, 5*time.Minute); err == nil {
		t.Fatalf("expected error on canceled context")
	}
	for _, table := range []string{"recovery_snapshots", "recovery_leases", "recovery_snapshot_items"} {
		var count int
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("expected 0 rows in %s after failed snapshot, got %d", table, count)
		}
	}

	if _, err := marshalRecoveryItemValue(RecoveryItem{
		Kind:  "context",
		URI:   "viking://resources/bad",
		State: "present",
		Value: map[string]any{"bad": func() {}},
	}); err == nil {
		t.Fatalf("expected json.Marshal error for unmarshalable recovery item")
	}

	meta, err := pg.CreateRecoverySnapshot(ctx, "dev-1", "all", 50, time.Minute, 5*time.Minute)
	if err != nil || meta == nil || meta.SnapshotID == "" {
		t.Fatalf("CreateRecoverySnapshot positive: meta=%+v err=%v", meta, err)
	}
}

func TestPGStoreCommitSourceVersionDedupErrorPropagation(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()

	uri := "viking://resources/docs/dedup-err.md"
	tKey := "k-dedup-err"
	first, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		SpecRepoName:  "repo-a",
		SpecSlug:      "spec-a",
		SpecTitle:     "Spec A",
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	})
	if err != nil || first.Deduplicated {
		t.Fatalf("first CommitSourceVersion: res=%+v err=%v", first, err)
	}

	// Positive deduplicated replay returns populated Material, Spec, Ownership, and Event.
	dedupOK, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		SpecRepoName:  "repo-a",
		SpecSlug:      "spec-a",
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	})
	if err != nil || dedupOK == nil || !dedupOK.Deduplicated || dedupOK.Material == nil || dedupOK.Spec == nil || dedupOK.Ownership == nil || dedupOK.Event == nil {
		t.Fatalf("positive dedup replay: res=%+v err=%v", dedupOK, err)
	}

	// Whitespace-only SpecSlug on dedup replay must skip spec lookup and return Deduplicated=true, Spec=nil.
	dedupWhitespace, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		SpecRepoName:  "repo-a",
		SpecSlug:      "   ",
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	})
	if err != nil || dedupWhitespace == nil || !dedupWhitespace.Deduplicated || dedupWhitespace.Spec != nil || dedupWhitespace.Material == nil {
		t.Fatalf("whitespace SpecSlug dedup replay: res=%+v err=%v", dedupWhitespace, err)
	}

	// Missing requested spec during dedup replay must propagate ErrNotFound instead of returning nil Spec.
	if res, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		SpecRepoName:  "repo-a",
		SpecSlug:      "nonexistent-spec",
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	}); !errors.Is(err, ErrNotFound) || res != nil {
		t.Fatalf("expected (nil, ErrNotFound) when dedup spec missing, got (%+v, %v)", res, err)
	}

	// Unmarshalable event payload during dedup replay must propagate error.
	if _, err := pool.Exec(ctx, `UPDATE events SET payload_json = '[]'::jsonb WHERE transition_key = $1`, tKey); err != nil {
		t.Fatalf("corrupt event payload_json: %v", err)
	}
	if res, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	}); err == nil || res != nil {
		t.Fatalf("expected error when dedup event payload_json fails unmarshal, got (%+v, %v)", res, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE events SET payload_json = '{}'::jsonb WHERE transition_key = $1`, tKey); err != nil {
		t.Fatalf("restore event payload_json: %v", err)
	}

	// Missing uri_ownership row during dedup replay (without cascade deleting the intent) must propagate ErrNotFound.
	if _, err := pool.Exec(ctx, `ALTER TABLE publication_intents DROP CONSTRAINT publication_intents_viking_uri_fkey`); err != nil {
		t.Fatalf("drop uri_ownership fk in isolated schema: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM uri_ownership WHERE viking_uri = $1`, uri); err != nil {
		t.Fatalf("delete uri_ownership: %v", err)
	}
	if res, err := pg.CommitSourceVersion(ctx, AtomicIngestInput{
		TransitionKey: tKey,
		Material: UpsertMaterialInput{
			ExternalKey: "docs/dedup-err.md",
			Zone:        contracts.ZoneTeam,
			VikingURI:   uri,
			Title:       "Dedup Doc",
			BodyText:    "# Dedup",
		},
	}); !errors.Is(err, ErrNotFound) || res != nil {
		t.Fatalf("expected (nil, ErrNotFound) when dedup uri_ownership missing, got (%+v, %v)", res, err)
	}
}

func TestPGStoreResolveProjectTaskSubscribesActor(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)

	taskID, err := pg.ResolveProjectTask(ctx, ProjectTaskKey{Project: "alpha", Ticket: "ALP-10"}, "Project task", "dev-1", "")
	if err != nil {
		t.Fatalf("ResolveProjectTask: %v", err)
	}
	subs, err := pg.ListTaskSubscriptions(ctx, taskID)
	if err != nil {
		t.Fatalf("ListTaskSubscriptions: %v", err)
	}
	if !hasSubscriberActor(subs, "dev-1") {
		t.Fatalf("expected dev-1 subscribed by ResolveProjectTask, got %+v", subs)
	}
}

func TestPGStoreLinkProposalTaskNotFoundVsConflict(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)

	t1, err := pg.CreateTask(ctx, CreateTaskInput{Title: "T1", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask T1: %v", err)
	}
	t2, err := pg.CreateTask(ctx, CreateTaskInput{Title: "T2", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask T2: %v", err)
	}
	p1, err := pg.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "P1", "Body")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	if err := pg.LinkProposalTask(ctx, "missing-proposal", t1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing proposal, got %v", err)
	}
	if err := pg.LinkProposalTask(ctx, p1.ID, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing task, got %v", err)
	}
	if err := pg.LinkProposalTask(ctx, p1.ID, t1.ID); err != nil {
		t.Fatalf("LinkProposalTask valid: %v", err)
	}
	if err := pg.LinkProposalTask(ctx, p1.ID, t2.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for already-linked proposal, got %v", err)
	}
}

func TestPGStoreMyProjectAssignmentsParity(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)

	task, err := pg.CreateTask(ctx, CreateTaskInput{
		ProjectKey: "alpha",
		TicketKey:  "ALP-2",
		Title:      "PG direct project task",
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	raw, err := json.Marshal(workflowRecord{
		Workflow: Workflow{
			Revision: 1,
			Assignments: map[string]Assignment{
				"A_PENDING":  {ID: "A_PENDING", Assignee: "dev-1", Requirements: []string{"R1"}, Status: "pending", Coverage: map[string]int64{"R1": 1}},
				"A_LEGACY":   {ID: "A_LEGACY", Assignee: "dev-1", Requirements: []string{"R2"}, Status: "accepted"},
				"A_COVERED":  {ID: "A_COVERED", Assignee: "dev-1", Requirements: []string{"R3"}, Status: "accepted", Coverage: map[string]int64{"R3": 1}},
				"A_WITHDRAW": {ID: "A_WITHDRAW", Assignee: "dev-1", Requirements: []string{"R4"}, Status: "withdrawn"},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal workflow: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO task_workflows(task_id, record) VALUES($1, $2)`, task.ID, raw); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("insert task_workflows: %v", err)
	}
	if err := syncTaskAssignmentsTx(ctx, tx, task.ID, raw); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("syncTaskAssignmentsTx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	items, err := pg.MyProjectAssignments(ctx, "ALPHA", "dev-1")
	if err != nil {
		t.Fatalf("MyProjectAssignments: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("MyProjectAssignments len = %d, want 2: %+v", len(items), items)
	}
	if items[0].Assignment.ID != "A_LEGACY" || items[0].Assignment.Status != "revisit" || items[0].Assignment.Revisit["R2"] != "unknown_coverage" {
		t.Fatalf("unexpected legacy assignment: %+v", items[0])
	}
	if items[1].Assignment.ID != "A_PENDING" || items[1].Ticket != "ALP-2" {
		t.Fatalf("unexpected pending assignment: %+v", items[1])
	}
}

func TestPGStoreCreateActionPageAtomicAndDedup(t *testing.T) {
	pg, pool := openIsolatedPostgresStoreWithPool(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, pg, "dev-2", contracts.RoleMember)

	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "AP tx task", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Nonexistent recipient fails FK and must leave zero action_pages / subscriptions for ghost.
	if _, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "ghost-actor",
		Title:            "Bad recipient",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing recipient, got %v", err)
	}
	var ghostSubs int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM task_subscriptions WHERE task_id = $1 AND actor_id = 'ghost-actor'`, task.ID).Scan(&ghostSubs); err != nil || ghostSubs != 0 {
		t.Fatalf("expected 0 ghost subscriptions, got (%d, %v)", ghostSubs, err)
	}

	// Valid create + atomic subscription + idempotent replay.
	ap, isNew, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		IdempotencyKey:   "ap-tx-idem-1",
		Title:            "Confirm tx",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil || !isNew {
		t.Fatalf("CreateActionPage: (%v, %v)", isNew, err)
	}
	subs, err := pg.ListTaskSubscriptions(ctx, task.ID)
	if err != nil || !hasSubscriberActor(subs, "dev-1") || !hasSubscriberActor(subs, "dev-2") {
		t.Fatalf("expected dev-1 and dev-2 subscribed, got (%+v, %v)", subs, err)
	}

	replay, isNew2, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		IdempotencyKey:   "ap-tx-idem-1",
		Title:            "Confirm tx",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil || isNew2 || replay.ID != ap.ID {
		t.Fatalf("CreateActionPage replay = (id=%s, isNew=%v, err=%v), want id=%s", replay.ID, isNew2, err, ap.ID)
	}

	if _, _, err := pg.CreateActionPage(ctx, ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		IdempotencyKey:   "ap-tx-idem-1",
		Title:            "Mutated title",
		BodyMarkdown:     "Body",
		Mode:             ActionPageModeConfirm,
		Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on mutated idempotent replay, got %v", err)
	}

	// Concurrent CreateActionPage racing on the same idempotency key exercises 23505 rollback + dedup fallback.
	const workers = 6
	type concResult struct {
		id    string
		isNew bool
		err   error
	}
	results := make([]concResult, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			p, created, cErr := pg.CreateActionPage(ctx, ActionPage{
				TaskID:           task.ID,
				CreatedBy:        "dev-1",
				RecipientActorID: "dev-2",
				IdempotencyKey:   "ap-tx-concurrent-1",
				VersionRef:       "v-conc",
				Title:            "Concurrent confirm",
				BodyMarkdown:     "Concurrent body",
				Mode:             ActionPageModeConfirm,
				Options:          []ActionPageOption{{ID: "ok", Label: "OK"}},
			})
			results[i] = concResult{id: p.ID, isNew: created, err: cErr}
		})
	}
	close(start)
	wg.Wait()

	var createdCount int
	var sharedID string
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("concurrent CreateActionPage[%d] failed: %v", i, r.err)
		}
		if r.id == "" {
			t.Fatalf("concurrent CreateActionPage[%d] returned empty ID", i)
		}
		if sharedID == "" {
			sharedID = r.id
		} else if r.id != sharedID {
			t.Fatalf("concurrent CreateActionPage[%d] ID=%s, want %s", i, r.id, sharedID)
		}
		if r.isNew {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("expected exactly 1 concurrent winner with isNew=true, got %d", createdCount)
	}
}

func TestPGStorePostTaskMessageIdempotentReplayActionPageID(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, pg, "dev-2", contracts.RoleMember)

	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "Replay AP link", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	msgInput := TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: "dev-2",
		Kind:             TaskMessageKindDraftAnswer,
		BodyMarkdown:     "Draft replay body",
		IdempotencyKey:   "pg-replay-ap-1",
	}
	msg, isNew, err := pg.PostTaskMessage(ctx, msgInput, nil)
	if err != nil || !isNew {
		t.Fatalf("PostTaskMessage initial: (%v, %v)", isNew, err)
	}
	ap, _, err := pg.CreateActionPage(ctx, ActionPage{
		Kind:             ActionPageKindSignoff,
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		ParentMessageID:  msg.ID,
		Title:            "Signoff replay",
		BodyMarkdown:     "Draft replay body",
		Mode:             ActionPageModeSingle,
		Options:          []ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	replayed, isNew2, err := pg.PostTaskMessage(ctx, msgInput, nil)
	if err != nil || isNew2 {
		t.Fatalf("PostTaskMessage replay: (%v, %v)", isNew2, err)
	}
	if replayed.ActionPageID != ap.ID {
		t.Fatalf("replayed ActionPageID = %q, want %q", replayed.ActionPageID, ap.ID)
	}
}

func TestPGStoreAcceptHandoffReloadsFullTask(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, pg, "dev-2", contracts.RoleMember)

	spec, _, err := pg.UpsertSpec(ctx, "auth-handoff", "Auth Handoff Spec", "", HashBytes([]byte("spec body")))
	if err != nil {
		t.Fatalf("UpsertSpec: %v", err)
	}
	matURI := "viking://resources/docs/handoff-pin.md"
	if _, _, err := pg.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "docs/handoff-pin.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   matURI,
		Title:       "Handoff Pin",
		BodyText:    "# Pin",
	}); err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}
	pr, err := pg.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Handoff Proposal", "Body")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	task, err := pg.CreateTask(ctx, CreateTaskInput{
		ProjectKey:       "alpha",
		Title:            "Full reload handoff task",
		CreatedBy:        "dev-1",
		AssigneeActorID:  "dev-1",
		SpecID:           spec.ID,
		SourceProposalID: pr.ID,
		PinnedURIs:       []string{matURI},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	h, _, err := pg.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:      task.ID,
		FromActorID: "dev-1",
		ToActorID:   "dev-2",
		Summary:     "Reload all fields",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff: %v", err)
	}
	acc, err := pg.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{
		HandoffID:     h.ID,
		ActingActorID: "dev-2",
	})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff: %v", err)
	}
	if acc.Task.ProjectKey != "alpha" ||
		acc.Task.SpecID != spec.ID ||
		acc.Task.SpecSlug != "auth-handoff" ||
		acc.Task.SourceProposalID != pr.ID ||
		len(acc.Task.PinnedURIs) != 1 || acc.Task.PinnedURIs[0] != matURI ||
		acc.Task.PinsCount != 1 ||
		acc.Task.ProposalsCount != 1 {
		t.Fatalf("AcceptTaskHandoff returned incomplete task metadata: %+v", acc.Task)
	}
}

func TestPGStoreHandoffAndMailInjectableClock(t *testing.T) {
	pg := openIsolatedPostgresStore(t)
	ctx := context.Background()
	seedTestActor(t, ctx, pg, "dev-1", contracts.RoleMember)
	seedTestActor(t, ctx, pg, "dev-2", contracts.RoleMember)

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cur := t0
	pg.SetClock(func() time.Time { return cur })

	task, err := pg.CreateTask(ctx, CreateTaskInput{Title: "Clock task", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	h, _, err := pg.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:      task.ID,
		FromActorID: "dev-1",
		ToActorID:   "dev-2",
		Summary:     "Clock handoff",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff: %v", err)
	}
	if !h.CreatedAt.Equal(t0) {
		t.Fatalf("handoff CreatedAt = %v, want %v", h.CreatedAt, t0)
	}

	cur = t0.Add(5 * time.Minute)
	acc, err := pg.AcceptTaskHandoff(ctx, AcceptTaskHandoffInput{HandoffID: h.ID, ActingActorID: "dev-2"})
	if err != nil {
		t.Fatalf("AcceptTaskHandoff: %v", err)
	}
	if acc.Handoff.AcceptedAt == nil || !acc.Handoff.AcceptedAt.Equal(cur) {
		t.Fatalf("handoff AcceptedAt = %v, want %v", acc.Handoff.AcceptedAt, cur)
	}

	cur = t0.Add(10 * time.Minute)
	comp, err := pg.CompleteTaskHandoff(ctx, h.ID, "dev-2", "done")
	if err != nil {
		t.Fatalf("CompleteTaskHandoff: %v", err)
	}
	if comp.ResolvedAt == nil || !comp.ResolvedAt.Equal(cur) {
		t.Fatalf("handoff ResolvedAt = %v, want %v", comp.ResolvedAt, cur)
	}

	hDecline, _, err := pg.CreateTaskHandoff(ctx, TaskHandoff{
		TaskID:      task.ID,
		FromActorID: "dev-2",
		ToActorID:   "dev-1",
		Summary:     "Clock decline handoff",
	})
	if err != nil {
		t.Fatalf("CreateTaskHandoff for decline: %v", err)
	}
	cur = t0.Add(15 * time.Minute)
	declined, err := pg.DeclineTaskHandoff(ctx, hDecline.ID, "dev-1", "busy")
	if err != nil {
		t.Fatalf("DeclineTaskHandoff: %v", err)
	}
	if declined.ResolvedAt == nil || !declined.ResolvedAt.Equal(cur) {
		t.Fatalf("declined handoff ResolvedAt = %v, want %v", declined.ResolvedAt, cur)
	}

	maint, err := pg.UpsertCapabilityMaintainer(ctx, "clock-cap", "dev-2")
	if err != nil {
		t.Fatalf("UpsertCapabilityMaintainer: %v", err)
	}
	if !maint.UpdatedAt.Equal(cur) {
		t.Fatalf("maintainer UpdatedAt = %v, want %v", maint.UpdatedAt, cur)
	}

	// Post 10 consult messages at cur, confirm 11th hits quota, advance clock 61m, confirm 11th succeeds.
	for i := range DefaultAgentConsultHourlyQuota {
		m, _, err := pg.PostTaskMessage(ctx, TaskMessage{
			TaskID:           task.ID,
			AuthorActorID:    "dev-1",
			AuthorKind:       TaskMessageAuthorAgent,
			RecipientActorID: "dev-2",
			Kind:             TaskMessageKindConsult,
			BodyMarkdown:     fmt.Sprintf("clock consult %d", i),
		}, nil)
		if err != nil {
			t.Fatalf("consult %d: %v", i, err)
		}
		if !m.CreatedAt.Equal(cur) {
			t.Fatalf("message CreatedAt = %v, want %v", m.CreatedAt, cur)
		}
	}
	if _, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: "dev-2",
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "over quota at t0",
	}, nil); !errors.Is(err, ErrConsultQuotaExceeded) {
		t.Fatalf("expected ErrConsultQuotaExceeded before clock advance, got %v", err)
	}

	cur = cur.Add(61 * time.Minute)
	mAfter, _, err := pg.PostTaskMessage(ctx, TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       TaskMessageAuthorAgent,
		RecipientActorID: "dev-2",
		Kind:             TaskMessageKindConsult,
		BodyMarkdown:     "after window",
	}, nil)
	if err != nil || !mAfter.CreatedAt.Equal(cur) {
		t.Fatalf("consult after clock advance = (%+v, %v), want CreatedAt=%v", mAfter, err, cur)
	}
}
