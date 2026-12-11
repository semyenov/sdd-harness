package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func seedContinuityActors(t *testing.T, repo *store.MemoryStore) {
	t.Helper()
	ctx := context.Background()
	for _, a := range []store.Actor{
		{ID: "dev-1", Name: "Developer One", Role: contracts.RoleMember, Active: true},
		{ID: "reviewer-1", Name: "Reviewer One", Role: contracts.RoleAdmin, Active: true},
		{ID: "viewer-1", Name: "Viewer One", Role: contracts.RoleViewer, Active: true},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatalf("UpsertActor(%s): %v", a.ID, err)
		}
	}
}

func TestTaskContinuity_SnapshotSupersessionAndOpenPageB(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	seedContinuityActors(t, repo)

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "SDD-77",
		Title:           "Snapshot transition test",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	t0 := time.Now().UTC().Add(-20 * time.Minute)
	pageA, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL2,
		TargetSHA256:     "snap-aaaa11112222",
		VersionRef:       "snap-aaaa11112222",
		CreatedBy:        "dev-1",
		RecipientActorID: "reviewer-1",
		Audience:         store.AudienceTeam,
		Title:            "Review snapshot A",
		BodyMarkdown:     "Checkpoint for snapshot A",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Утвердить", Style: "primary"},
			{ID: "B", Label: "На доработку", Style: "danger"},
		},
		Status:    store.ActionPageStatusOpen,
		CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("CreateActionPage A: %v", err)
	}
	if _, err := repo.RecordActionPageResponse(ctx, pageA.ID, pageA.ContentSHA256, store.ActionPageResponse{
		ActorID:     "reviewer-1",
		ActorName:   "Reviewer One",
		SelectedIDs: []string{"A"},
		PageSHA256:  pageA.ContentSHA256,
		RespondedAt: t0.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordActionPageResponse A: %v", err)
	}

	// Snapshot B appears with an open review page.
	pageB, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL2,
		TargetSHA256:     "snap-bbbb33334444",
		VersionRef:       "snap-bbbb33334444",
		CreatedBy:        "dev-1",
		RecipientActorID: "reviewer-1",
		Audience:         store.AudienceTeam,
		Title:            "Review snapshot B",
		BodyMarkdown:     "Checkpoint for snapshot B",
		Mode:             store.ActionPageModeSingle,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Утвердить", Style: "primary"},
		},
		Status:    store.ActionPageStatusOpen,
		CreatedAt: t0.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateActionPage B: %v", err)
	}

	svc := NewTaskContinuityService(repo)
	summary, err := svc.BuildSummary(ctx, task.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary: %v", err)
	}

	if summary.CurrentSnapshot == nil || summary.CurrentSnapshot.SnapshotRef != "snap-bbbb33334444" {
		t.Fatalf("expected current snapshot B, got %+v", summary.CurrentSnapshot)
	}
	if summary.ActiveDecision != nil {
		t.Fatalf("expected no active decision for unreviewed snapshot B, got %+v", summary.ActiveDecision)
	}
	if summary.HistoricalDecision == nil || summary.HistoricalDecision.SnapshotRef != "snap-aaaa11112222" || summary.HistoricalDecision.Status != "historical" {
		t.Fatalf("expected historical decision on snapshot A, got %+v", summary.HistoricalDecision)
	}
	if summary.HistoricalDecision.URLPath != "/pages/"+pageA.ID {
		t.Fatalf("expected historical decision link to page A, got %q", summary.HistoricalDecision.URLPath)
	}
	if summary.State != ContinuityStateReviewRequired {
		t.Fatalf("expected state review_required, got %q", summary.State)
	}
	if summary.NextStep.ActionURL != "/pages/"+pageB.ID {
		t.Fatalf("expected next step link directly to open page B %q, got %q", "/pages/"+pageB.ID, summary.NextStep.ActionURL)
	}
	if len(summary.EligibleActors) == 0 || summary.EligibleActors[0].ActorID != "reviewer-1" {
		t.Fatalf("expected reviewer-1 in eligible actors, got %+v", summary.EligibleActors)
	}
}

func TestTaskContinuity_CompletedTaskAndLegacyMissingConfirmations(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	seedContinuityActors(t, repo)

	doneTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "SDD-80",
		Title:           "Completed task",
		Status:          contracts.TaskStatusDone,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask done: %v", err)
	}
	reportBody := contracts.FormatExecutionReportMarkdown(contracts.ExecutionReport{
		CommitSHA:    "abc1234deadbeef",
		Summary:      "Implemented feature",
		ChecksPassed: []string{"go test -race ./..."},
	})
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        doneTask.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  reportBody,
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}

	legacyTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "SDD-81",
		Title:           "Legacy task without snapshot",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask legacy: %v", err)
	}

	svc := NewTaskContinuityService(repo)

	doneSummary, err := svc.BuildSummary(ctx, doneTask.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary done: %v", err)
	}
	if doneSummary.State != ContinuityStateCompleted {
		t.Fatalf("expected completed state, got %q", doneSummary.State)
	}
	if doneSummary.FinalCommit == nil || doneSummary.FinalCommit.CommitSHA != "abc1234deadbeef" {
		t.Fatalf("expected final commit abc1234deadbeef, got %+v", doneSummary.FinalCommit)
	}
	if doneSummary.Verification == nil || !doneSummary.Verification.ChecksPassed || doneSummary.Verification.PassedCount != 1 {
		t.Fatalf("expected verification parsed from execution report, got %+v", doneSummary.Verification)
	}

	legacySummary, err := svc.BuildSummary(ctx, legacyTask.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary legacy: %v", err)
	}
	if legacySummary.State != ContinuityStateMissingEvidence {
		t.Fatalf("expected missing_evidence state, got %q", legacySummary.State)
	}
	wantCodes := map[string]bool{"snapshot_ref": false, "review_decision": false, "verification_admission": false}
	for _, m := range legacySummary.MissingConfirmations {
		wantCodes[m.Code] = true
	}
	for code, seen := range wantCodes {
		if !seen {
			t.Fatalf("expected missing confirmation code %q, got %+v", code, legacySummary.MissingConfirmations)
		}
	}
}

func TestCompletionFacts_VersionAndRepoIsolationAndQueuedState(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	seedContinuityActors(t, repo)

	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/payments",
		ProjectID:     "acme",
		RepoSlug:      "payments",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository acme/payments: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/billing",
		ProjectID:     "acme",
		RepoSlug:      "billing",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository acme/billing: %v", err)
	}

	// Commit version 1 of spec in acme/payments and confirm it in OpenViking.
	paymentsURI := "viking://resources/git/acme/payments/openspec/specs/payments-api/spec.md"
	ingestV1, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:acme/payments:v1",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-payments",
			ExternalKey:   "git:acme/payments:openspec/specs/payments-api/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     paymentsURI,
			Title:         "Payments API",
			BodyText:      "# Payments API v1\n",
			SourceVersion: "rev-v1",
		},
		SpecRepoName: "acme/payments",
		SpecSlug:     "payments-api",
		SpecTitle:    "Payments API",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "v1",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion v1: %v", err)
	}
	if err := repo.MarkPublicationIntentResult(ctx, ingestV1.Intent.ID, store.PublicationConfirmed, ""); err != nil {
		t.Fatalf("MarkPublicationIntentResult v1: %v", err)
	}

	// Now commit version 2 (target version for task) -- OpenViking has NOT confirmed v2 yet (queued).
	ingestV2, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:acme/payments:v2",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-payments",
			ExternalKey:   "git:acme/payments:openspec/specs/payments-api/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     paymentsURI,
			Title:         "Payments API",
			BodyText:      "# Payments API v2 with new checks\n",
			SourceVersion: "rev-v2",
		},
		SpecRepoName: "acme/payments",
		SpecSlug:     "payments-api",
		SpecTitle:    "Payments API",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "v2",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion v2: %v", err)
	}

	// Confirm an unrelated repository (acme/billing) with identical body SHA -- must NOT close acme/payments waiting.
	billingIngest, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "sync:acme/billing:v2",
		Material: store.UpsertMaterialInput{
			SourceID:      "src-billing",
			ExternalKey:   "git:acme/billing:openspec/specs/payments-api/spec.md",
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     "viking://resources/git/acme/billing/openspec/specs/payments-api/spec.md",
			Title:         "Payments API (Billing)",
			BodyText:      "# Payments API v2 with new checks\n",
			SourceVersion: "rev-billing",
		},
		SpecRepoName: "acme/billing",
		SpecSlug:     "payments-api",
		SpecTitle:    "Payments API (Billing)",
		EventKind:    contracts.EventSpecUpdated,
		EventSummary: "billing v2",
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion billing: %v", err)
	}
	if err := repo.MarkPublicationIntentResult(ctx, billingIngest.Intent.ID, store.PublicationConfirmed, ""); err != nil {
		t.Fatalf("MarkPublicationIntentResult billing: %v", err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:      "acme",
		PrimaryRepoID:   "acme/payments",
		TicketKey:       "SDD-42",
		Title:           "Payments API v2",
		Status:          contracts.TaskStatusDone,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
		SpecID:          ingestV2.Spec.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{{TaskID: task.ID, RepoID: "acme/payments", Role: "primary"}}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown: contracts.FormatExecutionReportMarkdown(contracts.ExecutionReport{
			CommitSHA: "deadbeef1234567",
			Summary:   "Closed task",
		}),
	}, nil); err != nil {
		t.Fatalf("PostTaskMessage: %v", err)
	}

	svc := NewTaskContinuityService(repo)
	summary, err := svc.BuildSummary(ctx, task.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary before v2 confirmation: %v", err)
	}

	facts := summary.CompletionFacts
	if facts.AcceptanceStatus != "accepted" {
		t.Fatalf("expected acceptance_status=accepted independent of search index, got %q", facts.AcceptanceStatus)
	}
	if facts.GitCommit.Status != FactStatusConfirmed || facts.GitCommit.CommitSHA != "deadbeef1234567" {
		t.Fatalf("expected confirmed git_commit, got %+v", facts.GitCommit)
	}
	if facts.HubSpecPublication.Status != FactStatusConfirmed || facts.HubSpecPublication.SHA256 != ingestV2.Spec.CurrentSHA256 {
		t.Fatalf("expected confirmed hub_spec_publication for v2, got %+v", facts.HubSpecPublication)
	}
	// Because v2 has a pending intent while only v1 was confirmed, search_index MUST be queued (NOT confirmed!).
	if facts.SearchIndex.Status != FactStatusQueued {
		t.Fatalf("expected search_index=queued while v2 intent is pending (v1 confirmed, billing confirmed), got %+v", facts.SearchIndex)
	}
	if facts.SearchAvailability != "queued" || !facts.Retryable {
		t.Fatalf("expected search_availability=queued and retryable=true, got %+v", facts)
	}
	if facts.SearchIndex.IndexedSHA256 != ingestV1.Spec.CurrentSHA256 {
		t.Fatalf("expected stale indexed_sha256 to point to v1 %q, got %q", ingestV1.Spec.CurrentSHA256, facts.SearchIndex.IndexedSHA256)
	}

	// Simulate degraded OpenViking error with token leak attempt -> sanitized failed state.
	if err := repo.MarkPublicationIntentResult(ctx, ingestV2.Intent.ID, store.PublicationDegraded, "503 upstream bearer secret-token-value"); err != nil {
		t.Fatalf("MarkPublicationIntentResult degraded: %v", err)
	}
	degradedSummary, err := svc.BuildSummary(ctx, task.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary degraded: %v", err)
	}
	if degradedSummary.CompletionFacts.SearchIndex.Status != FactStatusFailed {
		t.Fatalf("expected search_index=failed on degraded ownership, got %+v", degradedSummary.CompletionFacts.SearchIndex)
	}
	if strings.Contains(degradedSummary.CompletionFacts.SearchIndex.LastError, "secret-token-value") {
		t.Fatalf("expected bearer token redacted in last_error, got %q", degradedSummary.CompletionFacts.SearchIndex.LastError)
	}

	// Now confirm exact v2 intent in acme/payments -> transitions to confirmed/ready.
	if err := repo.MarkPublicationIntentResult(ctx, ingestV2.Intent.ID, store.PublicationConfirmed, ""); err != nil {
		t.Fatalf("MarkPublicationIntentResult v2 confirmed: %v", err)
	}
	confirmedSummary, err := svc.BuildSummary(ctx, task.ID, "dev-1", false)
	if err != nil {
		t.Fatalf("BuildSummary confirmed: %v", err)
	}
	if confirmedSummary.CompletionFacts.SearchIndex.Status != FactStatusConfirmed || confirmedSummary.CompletionFacts.SearchAvailability != "ready" {
		t.Fatalf("expected search_index=confirmed and search_availability=ready, got %+v", confirmedSummary.CompletionFacts)
	}
	if confirmedSummary.CompletionFacts.Retryable {
		t.Fatalf("expected retryable=false once target version is indexed")
	}
}

func TestTaskContinuity_EnforcesViewerACLOnRestrictedPages(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	seedContinuityActors(t, repo)

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "SDD-88",
		Title:           "ACL continuity test",
		Status:          contracts.TaskStatusInReview,
		Phase:           contracts.PhaseReview,
		AssigneeActorID: "dev-1",
		CreatedBy:       "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	restrictedPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		TargetSHA256:     "secret-snap-12345",
		CreatedBy:        "reviewer-1",
		RecipientActorID: "reviewer-1",
		Audience:         store.AudienceRestricted,
		Title:            "Admin-only review",
		BodyMarkdown:     "Restricted checkpoint",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
		Status:           store.ActionPageStatusOpen,
	})
	if err != nil {
		t.Fatalf("CreateActionPage restricted: %v", err)
	}

	svc := NewTaskContinuityService(repo)
	viewerSum, err := svc.BuildSummary(ctx, task.ID, "viewer-1", false)
	if err != nil {
		t.Fatalf("BuildSummary viewer: %v", err)
	}
	if viewerSum.CurrentSnapshot != nil || viewerSum.NextStep.PageID == restrictedPage.ID {
		t.Fatalf("restricted page leaked to viewer: %+v", viewerSum)
	}

	adminSum, err := svc.BuildSummary(ctx, task.ID, "reviewer-1", true)
	if err != nil {
		t.Fatalf("BuildSummary admin: %v", err)
	}
	if adminSum.NextStep.PageID != restrictedPage.ID {
		t.Fatalf("expected admin to see restricted page, got %+v", adminSum.NextStep)
	}
}
