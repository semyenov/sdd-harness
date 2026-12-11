package store

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func seedWave1Actor(t *testing.T, repo Repository, id string, role contracts.Role) {
	t.Helper()
	if err := repo.UpsertActor(context.Background(), Actor{
		ID:        id,
		Name:      id,
		Role:      role,
		TokenHash: HashToken("tok-" + id),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor(%s): %v", id, err)
	}
}

func runSDD101RepositorySuite(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()

	// 1. Persist project_id and derived repo_slug, verify all read methods.
	saved, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:      "org-a/ledger",
		ProjectID:   "payments",
		DisplayName: "Ledger",
		RemoteURLs:  []string{"git@git.internal:org-a/ledger.git"},
	})
	if err != nil {
		t.Fatalf("UpsertRepository(org-a/ledger): %v", err)
	}
	if saved.ProjectID != "payments" || saved.RepoSlug != "ledger" {
		t.Fatalf("UpsertRepository returned project=%q slug=%q, want payments/ledger", saved.ProjectID, saved.RepoSlug)
	}

	got, err := repo.GetRepository(ctx, "org-a/ledger")
	if err != nil || got.ProjectID != "payments" || got.RepoSlug != "ledger" {
		t.Fatalf("GetRepository = (%+v, %v), want payments/ledger", got, err)
	}

	resolved, err := repo.ResolveRepositoryByRemote(ctx, "https://git.internal/org-a/ledger.git")
	if err != nil || resolved.ProjectID != "payments" || resolved.RepoSlug != "ledger" {
		t.Fatalf("ResolveRepositoryByRemote = (%+v, %v), want payments/ledger", resolved, err)
	}

	bySlug, err := repo.GetRepositoryByProjectSlug(ctx, "payments", "ledger")
	if err != nil || bySlug.RepoID != "org-a/ledger" {
		t.Fatalf("GetRepositoryByProjectSlug = (%+v, %v), want org-a/ledger", bySlug, err)
	}

	byProj, err := repo.ListRepositoriesByProject(ctx, "payments")
	if err != nil || len(byProj) != 1 || byProj[0].RepoSlug != "ledger" {
		t.Fatalf("ListRepositoriesByProject = (%+v, %v), want 1 ledger repo", byProj, err)
	}

	// 2. Duplicate (project_id, repo_slug) fails deterministically; explicit override succeeds.
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-a/api",
		ProjectID: "payments",
	}); err != nil {
		t.Fatalf("UpsertRepository(org-a/api): %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-b/api",
		ProjectID: "payments",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate (payments, api) err = %v, want ErrConflict", err)
	}
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-b/api",
		ProjectID: "payments",
		RepoSlug:  "partner-api",
	}); err != nil {
		t.Fatalf("UpsertRepository(org-b/api with explicit slug): %v", err)
	}
	partner, err := repo.GetRepositoryByProjectSlug(ctx, "payments", "partner-api")
	if err != nil || partner.RepoID != "org-b/api" {
		t.Fatalf("GetRepositoryByProjectSlug(payments, partner-api) = (%+v, %v)", partner, err)
	}

	// Idempotent re-upsert of same repo_id with its own slug succeeds.
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:      "org-a/api",
		ProjectID:   "payments",
		RepoSlug:    "api",
		DisplayName: "API Updated",
	}); err != nil {
		t.Fatalf("idempotent re-upsert failed: %v", err)
	}

	// 3. Derived slug matching Level-2 reserved segment is rejected unless explicit slug is supplied.
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-a/tasks",
		ProjectID: "payments",
	}); !errors.Is(err, contracts.ErrReservedRepoSegment) {
		t.Fatalf("reserved derived repo_slug err = %v, want ErrReservedRepoSegment", err)
	}
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-a/tasks",
		ProjectID: "payments",
		RepoSlug:  "tasks-svc",
	}); err != nil {
		t.Fatalf("explicit non-reserved repo_slug failed: %v", err)
	}

	// 4. Reserved project_id is rejected.
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "inbox/svc",
		ProjectID: "inbox",
	}); !errors.Is(err, contracts.ErrReservedProjectSegment) {
		t.Fatalf("reserved project_id err = %v, want ErrReservedProjectSegment", err)
	}

	// 5. Same repo_slug permitted across distinct projects.
	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "org-c/api",
		ProjectID: "billing",
	}); err != nil {
		t.Fatalf("same repo_slug in distinct project failed: %v", err)
	}
	billingAPI, err := repo.GetRepositoryByProjectSlug(ctx, "billing", "api")
	if err != nil || billingAPI.RepoID != "org-c/api" {
		t.Fatalf("GetRepositoryByProjectSlug(billing, api) = (%+v, %v)", billingAPI, err)
	}
}

func runSDD101SpecRevisionsSuite(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()
	seedWave1Actor(t, repo, "admin-1", contracts.RoleAdmin)

	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "acme/payments",
		ProjectID: "core",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	matV1, _, err := repo.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "spec:acme/payments:checkout",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/acme/payments/specs/checkout/spec.md",
		Title:       "Checkout v1",
		BodyText:    "v1 body",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial v1: %v", err)
	}
	sp1, changed, err := repo.UpsertSpecForRepo(ctx, "acme/payments", "checkout", "Checkout v1", matV1.ID, matV1.BlobSHA256, "contract")
	if err != nil || !changed {
		t.Fatalf("UpsertSpecForRepo v1: (%+v, %v, %v)", sp1, changed, err)
	}
	if sp1.ProjectID != "core" || sp1.RepoID != "acme/payments" || sp1.Revision != 1 {
		t.Fatalf("unexpected sp1 metadata: %+v", sp1)
	}

	// Unchanged upsert must not create a new revision.
	spUnchanged, changed, err := repo.UpsertSpecForRepo(ctx, "acme/payments", "checkout", "Checkout v1", matV1.ID, matV1.BlobSHA256, "contract")
	if err != nil || changed || spUnchanged.Revision != 1 {
		t.Fatalf("unchanged upsert: (%+v, %v, %v)", spUnchanged, changed, err)
	}

	matV2, _, err := repo.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "spec:acme/payments:checkout",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/acme/payments/specs/checkout/spec.md",
		Title:       "Checkout v2",
		BodyText:    "v2 body",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial v2: %v", err)
	}
	sp2, changed, err := repo.UpsertSpecForRepo(ctx, "acme/payments", "checkout", "Checkout v2", matV2.ID, matV2.BlobSHA256, "contract")
	if err != nil || !changed || sp2.Revision != 2 {
		t.Fatalf("UpsertSpecForRepo v2: (%+v, %v, %v)", sp2, changed, err)
	}

	sp3, err := repo.ApproveSpecForRepo(ctx, "acme/payments", "checkout", sp2.CurrentSHA256, sp2.Revision, "admin-1")
	if err != nil || sp3.Revision != 3 || sp3.Status != contracts.SpecApproved {
		t.Fatalf("ApproveSpecForRepo: (%+v, %v)", sp3, err)
	}

	matV3, _, err := repo.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "spec:acme/payments:checkout",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/acme/payments/specs/checkout/spec.md",
		Title:       "Checkout v3",
		BodyText:    "v3 body",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial v3: %v", err)
	}
	sp4, changed, err := repo.UpsertSpecForRepo(ctx, "acme/payments", "checkout", "Checkout v3", matV3.ID, matV3.BlobSHA256, "contract")
	if err != nil || !changed || sp4.Revision != 4 || sp4.Status != contracts.SpecDraft {
		t.Fatalf("UpsertSpecForRepo v3: (%+v, %v, %v)", sp4, changed, err)
	}

	revs, err := repo.ListSpecRevisions(ctx, sp1.ID)
	if err != nil || len(revs) != 4 {
		t.Fatalf("ListSpecRevisions = (%d, %v), want 4", len(revs), err)
	}
	if revs[0].Revision != 4 || revs[1].Revision != 3 || revs[2].Revision != 2 || revs[3].Revision != 1 {
		t.Fatalf("unexpected revision ordering: %+v", revs)
	}

	rev1, err := repo.GetSpecRevision(ctx, sp1.ID, 1)
	if err != nil || rev1.BodyMarkdown != "v1 body" || rev1.Status != contracts.SpecDraft {
		t.Fatalf("GetSpecRevision(1) = (%+v, %v)", rev1, err)
	}
	rev3, err := repo.GetSpecRevision(ctx, sp1.ID, 3)
	if err != nil || rev3.BodyMarkdown != "v2 body" || rev3.Status != contracts.SpecApproved || rev3.ApprovedBy != "admin-1" || rev3.ApprovedAt == nil {
		t.Fatalf("GetSpecRevision(3) = (%+v, %v)", rev3, err)
	}
	if _, err := repo.GetSpecRevision(ctx, sp1.ID, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSpecRevision(99) err = %v, want ErrNotFound", err)
	}

	// Verify ListSpecsByRepo and ListAllSpecs expose ProjectID and RepoID.
	byRepo, err := repo.ListSpecsByRepo(ctx, "acme/payments")
	if err != nil || len(byRepo) != 1 || byRepo[0].ProjectID != "core" || byRepo[0].RepoID != "acme/payments" {
		t.Fatalf("ListSpecsByRepo = (%+v, %v)", byRepo, err)
	}
	allSpecs, err := repo.ListAllSpecs(ctx)
	if err != nil || len(allSpecs) == 0 || allSpecs[0].ProjectID != "core" || allSpecs[0].RepoID != "acme/payments" {
		t.Fatalf("ListAllSpecs = (%+v, %v)", allSpecs, err)
	}
}

func runSDD101TasksProjectKeySuite(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()
	seedWave1Actor(t, repo, "dev-1", contracts.RoleMember)

	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "acme/ledger",
		ProjectID: "finance",
	}); err != nil {
		t.Fatalf("UpsertRepository(acme/ledger): %v", err)
	}

	// 1. Inherit project_key from PrimaryRepoID.
	t1, err := repo.CreateTask(ctx, CreateTaskInput{
		PrimaryRepoID: "acme/ledger",
		TicketKey:     "SDD-101",
		Title:         "Inherited project key",
		CreatedBy:     "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask(t1): %v", err)
	}
	if t1.ProjectKey != "finance" {
		t.Fatalf("t1.ProjectKey = %q, want finance", t1.ProjectKey)
	}

	// 2. Explicit mixed-case ProjectKey is normalized to lowercase.
	t2, err := repo.CreateTask(ctx, CreateTaskInput{
		ProjectKey: "Payments",
		TicketKey:  "SDD-101",
		Title:      "Explicit project key",
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask(t2): %v", err)
	}
	if t2.ProjectKey != "payments" {
		t.Fatalf("t2.ProjectKey = %q, want payments", t2.ProjectKey)
	}

	// 3. Case-insensitive collision within same project_key is rejected.
	if _, err := repo.CreateTask(ctx, CreateTaskInput{
		ProjectKey: "finance",
		TicketKey:  "sdd-101",
		Title:      "Duplicate casing",
		CreatedBy:  "dev-1",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("case-insensitive duplicate ticket err = %v, want ErrConflict", err)
	}

	// 4. Reserved project_key is rejected fail-closed.
	if _, err := repo.CreateTask(ctx, CreateTaskInput{
		ProjectKey: "inbox",
		TicketKey:  "SDD-102",
		Title:      "Reserved project",
		CreatedBy:  "dev-1",
	}); !errors.Is(err, contracts.ErrReservedProjectSegment) {
		t.Fatalf("reserved project_key err = %v, want ErrReservedProjectSegment", err)
	}

	// 5. Case-insensitive lookup by (project_key, ticket_key) resolves distinct projects.
	got1, err := repo.GetTaskByProjectTicket(ctx, "FINANCE", "sdd-101")
	if err != nil || got1.ID != t1.ID {
		t.Fatalf("GetTaskByProjectTicket(FINANCE, sdd-101) = (%+v, %v), want %s", got1, err, t1.ID)
	}
	got2, err := repo.GetTaskByProjectTicket(ctx, "payments", "SDD-101")
	if err != nil || got2.ID != t2.ID {
		t.Fatalf("GetTaskByProjectTicket(payments, SDD-101) = (%+v, %v), want %s", got2, err, t2.ID)
	}

	// 6. SetTaskRepositories backfills empty project_key from primary repo.
	t3, err := repo.CreateTask(ctx, CreateTaskInput{
		TicketKey: "SDD-200",
		Title:     "Unscoped initially",
		CreatedBy: "dev-1",
	})
	if err != nil || t3.ProjectKey != "" {
		t.Fatalf("CreateTask(t3) = (%+v, %v)", t3, err)
	}
	if err := repo.SetTaskRepositories(ctx, t3.ID, []TaskRepositoryLink{
		{RepoID: "acme/ledger", Role: "primary"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories(t3): %v", err)
	}
	t3After, err := repo.GetTask(ctx, t3.ID)
	if err != nil || t3After.ProjectKey != "finance" {
		t.Fatalf("t3 after SetTaskRepositories = (%+v, %v), want project_key=finance", t3After, err)
	}

	// 7. ListTasks filters by ProjectKey.
	finTasks, err := repo.ListTasks(ctx, TaskFilter{ProjectKey: "FINANCE"})
	if err != nil || len(finTasks) != 2 {
		t.Fatalf("ListTasks(ProjectKey=FINANCE) = (%d, %v), want 2", len(finTasks), err)
	}
}

func runSDD101AuditSuite(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()
	seedWave1Actor(t, repo, "dev-1", contracts.RoleMember)

	if _, err := repo.UpsertRepository(ctx, RepositoryRecord{
		RepoID:    "acme/ledger",
		ProjectID: "finance",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	if _, err := repo.CreateTask(ctx, CreateTaskInput{
		PrimaryRepoID: "acme/ledger",
		TicketKey:     "SDD-301",
		Title:         "Clean task",
		CreatedBy:     "dev-1",
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, _, err := repo.UpsertSpecForRepo(ctx, "acme/ledger", "ledger-api", "Ledger API", "", "sha-1", "contract"); err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	if _, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "finance",
		Scope:      contracts.ADRScopeService,
		RepoName:   "acme/ledger",
		SourcePath: "docs/adr/0001.md",
		Title:      "Use PG17",
		Status:     contracts.ADRStatusAccepted,
	}); err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}

	cleanReport, err := repo.AuditURLCollisions(ctx)
	if err != nil {
		t.Fatalf("AuditURLCollisions(clean): %v", err)
	}
	if cleanReport.HasBlocking || len(cleanReport.Findings) != 0 {
		t.Fatalf("expected clean audit report, got %+v", cleanReport)
	}

	// Introduce an orphan service ADR and an invalid spec slug.
	if _, _, err := repo.UpsertSpecForRepo(ctx, "unregistered/svc", "bad..slug", "Bad", "", "sha-2", "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo(orphan): %v", err)
	}
	if _, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "finance",
		Scope:      contracts.ADRScopeService,
		RepoName:   "unregistered/svc",
		SourcePath: "docs/adr/0002.md",
		Title:      "Orphan ADR",
		Status:     contracts.ADRStatusDraft,
	}); err != nil {
		t.Fatalf("UpsertADR(orphan): %v", err)
	}

	dirtyReport, err := repo.AuditURLCollisions(ctx)
	if err != nil {
		t.Fatalf("AuditURLCollisions(dirty): %v", err)
	}
	if !dirtyReport.HasBlocking {
		t.Fatalf("expected HasBlocking=true on dirty store")
	}
	if dirtyReport.Counts[contracts.URLAuditCodeInvalidSpecSlug] == 0 {
		t.Errorf("expected invalid_spec_slug finding, got %+v", dirtyReport.Counts)
	}
	if dirtyReport.Counts[contracts.URLAuditCodeOrphanRepoReference] < 2 {
		t.Errorf("expected >= 2 orphan_repo_reference findings, got %+v", dirtyReport.Counts)
	}
}
