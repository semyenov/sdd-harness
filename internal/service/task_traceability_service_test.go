package service

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func newTestTraceabilityService(t *testing.T) (*TaskTraceabilityService, *store.MemoryStore) {
	t.Helper()
	repo := store.NewMemoryStore()
	ctx := context.Background()
	for _, a := range []store.Actor{
		{ID: "admin", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true},
		{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-dev"), Active: true},
		{ID: "viewer", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-view"), Active: true},
	} {
		if err := repo.UpsertActor(ctx, a); err != nil {
			t.Fatalf("UpsertActor %s: %v", a.ID, err)
		}
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	return NewTaskTraceabilityService(repo, repo, scanner), repo
}

func TestTaskTraceabilityDraftSpecCreationIdempotentAndFailClosed(t *testing.T) {
	svc, repo := newTestTraceabilityService(t)
	ctx := context.Background()

	// 1. Atomic draft spec creation with goal and expected outcome.
	sp1, err := svc.EnsureSpecForNewTask(ctx, EnsureTaskSpecInput{
		ActorID:          "dev-1",
		RepoName:         "org/svc-a",
		SourceProposalID: "a96229cf-1111-2222-3333-444444444444",
		Title:            "Task spec revision graph",
		Goal:             "Link every task to a pinned spec revision",
		ExpectedOutcome:  "Both forward and reverse traceability queries work",
	})
	if err != nil {
		t.Fatalf("EnsureSpecForNewTask first call: %v", err)
	}
	if sp1.Status != contracts.SpecDraft || sp1.RepoName != "org/svc-a" || sp1.Slug != "draft-proposal-a96229cf-111" {
		t.Fatalf("unexpected draft spec: %+v", sp1)
	}

	// 2. Repeating the exact same proposal approval returns the exact same draft spec without duplicates.
	sp2, err := svc.EnsureSpecForNewTask(ctx, EnsureTaskSpecInput{
		ActorID:          "dev-1",
		RepoName:         "org/svc-a",
		SourceProposalID: "a96229cf-1111-2222-3333-444444444444",
		Title:            "Task spec revision graph",
		Goal:             "Link every task to a pinned spec revision",
		ExpectedOutcome:  "Both forward and reverse traceability queries work",
	})
	if err != nil {
		t.Fatalf("EnsureSpecForNewTask second call: %v", err)
	}
	if sp2.ID != sp1.ID || sp2.Slug != sp1.Slug {
		t.Fatalf("expected idempotent draft spec, got %+v vs %+v", sp2, sp1)
	}
	allSpecs, err := repo.ListAllSpecs(ctx)
	if err != nil || len(allSpecs) != 1 {
		t.Fatalf("expected exactly 1 spec, got %d (err=%v)", len(allSpecs), err)
	}

	// 3. Fail-closed secret rejection in draft spec goal.
	_, err = svc.EnsureSpecForNewTask(ctx, EnsureTaskSpecInput{
		ActorID: "dev-1",
		Title:   "Leaky draft",
		Goal:    "api_key=supersecretvalue123456",
	})
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected, got %v", err)
	}

	// 4. Fail-closed when scanner is nil.
	nilScannerSvc := NewTaskTraceabilityService(repo, repo, nil)
	_, err = nilScannerSvc.EnsureSpecForNewTask(ctx, EnsureTaskSpecInput{
		ActorID: "dev-1",
		Title:   "No scanner",
	})
	if !errors.Is(err, ErrScannerUnavailable) {
		t.Fatalf("expected ErrScannerUnavailable, got %v", err)
	}
}

func TestTaskTraceabilityRevisionNonTransferabilityAndReverseProjection(t *testing.T) {
	svc, repo := newTestTraceabilityService(t)
	ctx := context.Background()
	member := store.Actor{ID: "dev-1", Role: contracts.RoleMember}
	viewer := store.Actor{ID: "viewer", Role: contracts.RoleViewer}

	// Two repos share the exact same slug "cross-links".
	mAlpha, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "alpha:spec", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/alpha/specs/cross-links/spec.md",
		Title:     "Cross Links Alpha", BodyText: "# Alpha v1", SourceVersion: "v1",
	})
	sAlpha, _, _ := repo.UpsertSpecForRepo(ctx, "org/alpha", "cross-links", "Cross Links Alpha", mAlpha.ID, mAlpha.BlobSHA256, "internal")

	mBeta, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "beta:spec", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/beta/specs/cross-links/spec.md",
		Title:     "Cross Links Beta", BodyText: "# Beta v1", SourceVersion: "v1",
	})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "org/beta", "cross-links", "Cross Links Beta", mBeta.ID, mBeta.BlobSHA256, "internal")

	t1, _ := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Open link in source repo", CreatedBy: "dev-1", SpecID: sAlpha.ID})
	t2, _ := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Secondary task on same requirement", CreatedBy: "dev-1", SpecID: sAlpha.ID})

	if _, err := svc.UpsertTaskSpecLink(ctx, member, UpsertTaskSpecLinkInput{
		TaskID:          t1.ID,
		SpecID:          sAlpha.ID,
		RequirementRefs: []string{"REQ-CROSS-1"},
		ScenarioIDs:     []string{"links/same-slug", "links/unverified-case"},
		LinkRole:        store.TaskSpecLinkRoleImplements,
	}); err != nil {
		t.Fatalf("UpsertTaskSpecLink t1: %v", err)
	}
	if _, err := svc.UpsertTaskSpecLink(ctx, member, UpsertTaskSpecLinkInput{
		TaskID:          t2.ID,
		SpecID:          sAlpha.ID,
		RequirementRefs: []string{"REQ-CROSS-1"},
		ScenarioIDs:     []string{"links/same-slug"},
	}); err != nil {
		t.Fatalf("UpsertTaskSpecLink t2: %v", err)
	}

	// Viewer cannot record evidence.
	if _, err := svc.RecordScenarioEvidence(ctx, viewer, RecordScenarioEvidenceInput{
		TaskID:       t1.ID,
		SpecID:       sAlpha.ID,
		ScenarioID:   "links/same-slug",
		Status:       store.ScenarioEvidenceStatusPassing,
		EvidenceHash: "ev-rev1",
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for viewer, got %v", err)
	}

	// Record passing evidence on rev 1 + task admission.
	adm, err := repo.RecordAdmission(ctx, contracts.Admission{
		TaskID:       t1.ID,
		SessionID:    "sess-1",
		ActorID:      "dev-1",
		RepoName:     "org/alpha",
		BranchName:   "feat/links",
		CommitSHA:    "c0ffee1",
		SpecID:       sAlpha.ID,
		SpecSHA256:   sAlpha.CurrentSHA256,
		ChecksPassed: true,
	})
	if err != nil {
		t.Fatalf("RecordAdmission: %v", err)
	}
	if _, err := svc.RecordScenarioEvidence(ctx, member, RecordScenarioEvidenceInput{
		TaskID:         t1.ID,
		SpecID:         sAlpha.ID,
		ScenarioID:     "links/same-slug",
		RequirementRef: "REQ-CROSS-1",
		Status:         store.ScenarioEvidenceStatusPassing,
		EvidenceHash:   "ev-rev1",
		SpecRevision:   int(sAlpha.Revision),
		SpecSHA256:     sAlpha.CurrentSHA256,
		CommitSHA:      "c0ffee1",
		AdmissionID:    adm.ID,
	}); err != nil {
		t.Fatalf("RecordScenarioEvidence rev1: %v", err)
	}

	// Ambiguous slug without repo fails with ErrAmbiguousSpec.
	if _, err := svc.GetSpecTraceability(ctx, "", "cross-links"); !errors.Is(err, ErrAmbiguousSpec) {
		t.Fatalf("expected ErrAmbiguousSpec without repo, got %v", err)
	}

	// Reverse traceability for org/alpha shows both t1 and t2, passing scenario, unverified gap, and commit.
	rev1Trace, err := svc.GetSpecTraceability(ctx, "org/alpha", "cross-links")
	if err != nil {
		t.Fatalf("GetSpecTraceability rev1: %v", err)
	}
	if len(rev1Trace.Tasks) != 2 || len(rev1Trace.Scenarios) != 2 {
		t.Fatalf("unexpected rev1 reverse trace: tasks=%d scenarios=%d", len(rev1Trace.Tasks), len(rev1Trace.Scenarios))
	}
	if len(rev1Trace.UnverifiedScenarios) != 1 || rev1Trace.UnverifiedScenarios[0] != "links/unverified-case" {
		t.Fatalf("expected only links/unverified-case unverified, got %+v", rev1Trace.UnverifiedScenarios)
	}

	// Publish rev 2 of sAlpha with a new SHA-256 -> old passing check MUST NOT transfer; becomes stale and stays in history.
	mAlphaV2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "alpha:spec", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/repos/org/alpha/specs/cross-links/spec.md",
		Title:     "Cross Links Alpha", BodyText: "# Alpha v2 updated requirement", SourceVersion: "v2",
	})
	sAlphaV2, _, _ := repo.UpsertSpecForRepo(ctx, "org/alpha", "cross-links", "Cross Links Alpha", mAlphaV2.ID, mAlphaV2.BlobSHA256, "internal")
	if sAlphaV2.Revision != 2 || sAlphaV2.CurrentSHA256 == sAlpha.CurrentSHA256 {
		t.Fatalf("expected sAlpha rev 2 with new sha, got %+v", sAlphaV2)
	}

	taskTraceV2, err := svc.GetTaskTraceability(ctx, t1.ID)
	if err != nil {
		t.Fatalf("GetTaskTraceability v2: %v", err)
	}
	if len(taskTraceV2.SpecLinks) != 1 || !taskTraceV2.SpecLinks[0].RevisionDrifted {
		t.Fatalf("expected revision_drifted=true on v2, got %+v", taskTraceV2.SpecLinks)
	}
	var sameSlugStatus *ScenarioTraceStatus
	for i := range taskTraceV2.SpecLinks[0].Scenarios {
		if taskTraceV2.SpecLinks[0].Scenarios[i].ScenarioID == "links/same-slug" {
			sameSlugStatus = &taskTraceV2.SpecLinks[0].Scenarios[i]
		}
	}
	if sameSlugStatus == nil || sameSlugStatus.CurrentStatus != ScenarioTraceStatusStale || sameSlugStatus.VerifiedOnCurrentRevision {
		t.Fatalf("expected stale status on rev 2, got %+v", sameSlugStatus)
	}
	if len(sameSlugStatus.HistoricalEvidence) != 1 || sameSlugStatus.HistoricalEvidence[0].EvidenceHash != "ev-rev1" {
		t.Fatalf("expected rev1 evidence preserved in historical_evidence, got %+v", sameSlugStatus.HistoricalEvidence)
	}

	rev2Trace, err := svc.GetSpecTraceability(ctx, "org/alpha", "cross-links")
	if err != nil {
		t.Fatalf("GetSpecTraceability rev2: %v", err)
	}
	if len(rev2Trace.UnverifiedScenarios) != 2 {
		t.Fatalf("expected both scenarios unverified/stale on rev 2, got %+v", rev2Trace.UnverifiedScenarios)
	}

	// Recording new evidence on rev 2 transitions scenario back to passing while preserving rev 1 in history.
	if _, err := svc.RecordScenarioEvidence(ctx, member, RecordScenarioEvidenceInput{
		TaskID:       t1.ID,
		SpecID:       sAlphaV2.ID,
		ScenarioID:   "links/same-slug",
		Status:       store.ScenarioEvidenceStatusPassing,
		EvidenceHash: "ev-rev2",
		SpecRevision: int(sAlphaV2.Revision),
		SpecSHA256:   sAlphaV2.CurrentSHA256,
		CommitSHA:    "c0ffee2",
	}); err != nil {
		t.Fatalf("RecordScenarioEvidence rev2: %v", err)
	}

	rev2TraceAfter, err := svc.GetSpecTraceability(ctx, "org/alpha", "cross-links")
	if err != nil {
		t.Fatalf("GetSpecTraceability rev2 after: %v", err)
	}
	if len(rev2TraceAfter.UnverifiedScenarios) != 1 || rev2TraceAfter.UnverifiedScenarios[0] != "links/unverified-case" {
		t.Fatalf("expected links/same-slug verified on rev 2, got unverified=%+v", rev2TraceAfter.UnverifiedScenarios)
	}
	if rev2TraceAfter.Scenarios[0].CurrentEvidence == nil || rev2TraceAfter.Scenarios[0].CurrentEvidence.EvidenceHash != "ev-rev2" || len(rev2TraceAfter.Scenarios[0].HistoricalEvidence) != 1 {
		t.Fatalf("expected rev2 current + rev1 history, got %+v", rev2TraceAfter.Scenarios[0])
	}
}

func TestTaskTraceabilityLegacyGapAndNonAutoSuggestions(t *testing.T) {
	svc, repo := newTestTraceabilityService(t)
	ctx := context.Background()
	member := store.Actor{ID: "dev-1", Role: contracts.RoleMember}

	m, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec:oauth", Zone: contracts.ZoneConfirmed,
		VikingURI: "viking://resources/specs/oauth-refresh/spec.md",
		Title:     "OAuth Token Refresh", BodyText: "# OAuth", SourceVersion: "v1",
	})
	sp, _, _ := repo.UpsertSpecForRepo(ctx, "org/auth", "oauth-refresh", "OAuth Token Refresh", m.ID, m.BlobSHA256, "internal")

	legacyTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "OAuth token refresh rotation",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask legacy: %v", err)
	}

	view, err := svc.ListTaskSpecLinks(ctx, legacyTask.ID)
	if err != nil {
		t.Fatalf("ListTaskSpecLinks legacy: %v", err)
	}
	if !view.MissingSpecLink || len(view.Links) != 0 || len(view.Suggestions) != 1 || view.Suggestions[0].SpecID != sp.ID || view.Suggestions[0].MatchReason != "title_suggestion" {
		t.Fatalf("unexpected legacy gap view: %+v", view)
	}

	// Verify read-only: suggestions MUST NOT have been auto-persisted into task_spec_links.
	rawLinks, err := repo.ListTaskSpecLinks(ctx, legacyTask.ID)
	if err != nil || len(rawLinks) != 0 {
		t.Fatalf("expected 0 auto-bound links, got %d (err=%v)", len(rawLinks), err)
	}

	// Explicit manual link resolves the gap.
	if _, err := svc.UpsertTaskSpecLink(ctx, member, UpsertTaskSpecLinkInput{
		TaskID:      legacyTask.ID,
		SpecID:      sp.ID,
		ScenarioIDs: []string{"auth/refresh"},
	}); err != nil {
		t.Fatalf("manual UpsertTaskSpecLink: %v", err)
	}
	after, err := svc.GetTaskTraceability(ctx, legacyTask.ID)
	if err != nil {
		t.Fatalf("GetTaskTraceability after manual link: %v", err)
	}
	if after.MissingSpecLink || len(after.Suggestions) != 0 || len(after.SpecLinks) != 1 {
		t.Fatalf("expected gap cleared after manual link, got %+v", after)
	}
}
