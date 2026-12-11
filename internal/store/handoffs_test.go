package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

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
