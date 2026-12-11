package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMultiRepoSpecIsolation(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	// Same slug across legacy (""), riskint/ri-schemas, and riskint/ri-platform.
	sLegacy, changed, err := st.UpsertSpec(ctx, "auth-contract", "Legacy Auth", "", "sha-legacy")
	if err != nil || !changed {
		t.Fatalf("UpsertSpec legacy: err=%v changed=%v", err, changed)
	}
	sSchemas, changed, err := st.UpsertSpecForRepo(ctx, "riskint/ri-schemas", "auth-contract", "Schemas Auth", "", "sha-schemas", "contract")
	if err != nil || !changed {
		t.Fatalf("UpsertSpecForRepo schemas: err=%v changed=%v", err, changed)
	}
	sPlatform, changed, err := st.UpsertSpecForRepo(ctx, "riskint/ri-platform", "auth-contract", "Platform Auth", "", "sha-platform", "internal")
	if err != nil || !changed {
		t.Fatalf("UpsertSpecForRepo platform: err=%v changed=%v", err, changed)
	}

	// Approve only riskint/ri-schemas.
	approved, err := st.ApproveSpecForRepo(ctx, "riskint/ri-schemas", "auth-contract", "sha-schemas", sSchemas.Revision, "alice")
	if err != nil {
		t.Fatalf("ApproveSpecForRepo: %v", err)
	}
	if approved.Status != contracts.SpecApproved || approved.ApprovedSHA256 != "sha-schemas" {
		t.Fatalf("unexpected approved spec: %+v", approved)
	}

	// Verify legacy ("") and riskint/ri-platform remain draft and untouched.
	gotLegacy, err := st.GetSpecBySlug(ctx, "auth-contract")
	if err != nil {
		t.Fatalf("GetSpecBySlug: %v", err)
	}
	if gotLegacy.Status != contracts.SpecDraft || gotLegacy.CurrentSHA256 != sLegacy.CurrentSHA256 {
		t.Fatalf("legacy spec must remain draft: %+v", gotLegacy)
	}
	gotPlatform, err := st.GetSpecByRepoSlug(ctx, "riskint/ri-platform", "auth-contract")
	if err != nil {
		t.Fatalf("GetSpecByRepoSlug platform: %v", err)
	}
	if gotPlatform.Status != contracts.SpecDraft || gotPlatform.CurrentSHA256 != sPlatform.CurrentSHA256 {
		t.Fatalf("platform spec must remain draft: %+v", gotPlatform)
	}

	// Legacy ListSpecs must strictly return repo_name = "".
	legacyList, err := st.ListSpecs(ctx)
	if err != nil {
		t.Fatalf("ListSpecs: %v", err)
	}
	if len(legacyList) != 1 || legacyList[0].RepoName != "" {
		t.Fatalf("ListSpecs must only return repo_name='', got %+v", legacyList)
	}
}

func TestRepositoryRegistryAndContractDrift(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	// Register provider + two consumers.
	_, err := st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:             "riskint/ri-schemas",
		DisplayName:        "RI Schemas",
		DefaultBranch:      "develop",
		Kind:               "schemas",
		Stack:              "jvm",
		RemoteURLs:         []string{"git@git.example.local:riskint/ri-schemas.git", "https://git.example.local/riskint/ri-schemas.git"},
		ArchitectureJSON:   json.RawMessage(`{"schema_version":"v1","repo_id":"riskint/ri-schemas"}`),
		ArchitectureSHA256: "arch-sha-1",
	})
	if err != nil {
		t.Fatalf("UpsertRepository schemas: %v", err)
	}
	_, err = st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:        "riskint/ri-adapter-bki-formats",
		DefaultBranch: "develop",
		Kind:          "service",
		Stack:         "jvm",
	})
	if err != nil {
		t.Fatalf("UpsertRepository adapter: %v", err)
	}
	_, err = st.UpsertRepository(ctx, RepositoryRecord{
		RepoID:        "riskint/ri-platform",
		DefaultBranch: "develop",
		Kind:          "service",
		Stack:         "jvm",
	})
	if err != nil {
		t.Fatalf("UpsertRepository platform: %v", err)
	}

	// ResolveRepositoryByRemote across SSH and HTTPS aliases.
	for _, remote := range []string{
		"git@git.example.local:riskint/ri-schemas.git",
		"https://git.example.local/RiskInt/RI-Schemas/",
		"ssh://git@git.example.local:7999/riskint/ri-schemas.git",
	} {
		rec, err := st.ResolveRepositoryByRemote(ctx, remote)
		if err != nil {
			t.Fatalf("ResolveRepositoryByRemote(%q): %v", remote, err)
		}
		if rec.RepoID != "riskint/ri-schemas" {
			t.Fatalf("ResolveRepositoryByRemote(%q) = %q, want riskint/ri-schemas", remote, rec.RepoID)
		}
	}

	// Pin dependencies: adapter has old SHA, platform has new SHA.
	if err := st.ReplaceRepoDependencies(ctx, "riskint/ri-adapter-bki-formats", []RepoDependency{
		{ProviderRepoID: "riskint/ri-schemas", ContractSlug: "bki-event", PinnedSHA256: "sha-v1"},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies adapter: %v", err)
	}
	if err := st.ReplaceRepoDependencies(ctx, "riskint/ri-platform", []RepoDependency{
		{ProviderRepoID: "riskint/ri-schemas", ContractSlug: "bki-event", PinnedSHA256: "sha-v2"},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies platform: %v", err)
	}

	affected, err := st.MarkContractDrift(ctx, "riskint/ri-schemas", "bki-event", "sha-v2")
	if err != nil {
		t.Fatalf("MarkContractDrift: %v", err)
	}
	if len(affected) != 2 {
		t.Fatalf("expected 2 affected dependencies, got %d", len(affected))
	}
	byConsumer := map[string]bool{}
	for _, d := range affected {
		byConsumer[d.ConsumerRepoID] = d.Drifted
	}
	if !byConsumer["riskint/ri-adapter-bki-formats"] {
		t.Fatalf("expected stale consumer adapter to be drifted=true")
	}
	if byConsumer["riskint/ri-platform"] {
		t.Fatalf("expected up-to-date consumer platform to remain drifted=false")
	}

	// Task repositories M:N.
	if err := st.UpsertActor(ctx, Actor{ID: "alice", Name: "Alice", Role: contracts.RoleMember, Active: true}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	task, err := st.CreateTask(ctx, CreateTaskInput{
		Title:     "Upgrade BKI schema",
		CreatedBy: "alice",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := st.SetTaskRepositories(ctx, task.ID, []TaskRepositoryLink{
		{RepoID: "riskint/ri-schemas", Role: "provider"},
		{RepoID: "riskint/ri-adapter-bki-formats", Role: "consumer"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	links, err := st.ListTaskRepositories(ctx, task.ID)
	if err != nil {
		t.Fatalf("ListTaskRepositories: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("expected 2 task repo links, got %d", len(links))
	}
}

func TestMemoryStoreAtomicIngestUsesDefaultSpecKey(t *testing.T) {
	ctx := t.Context()
	st := NewMemoryStore()
	const slug = "auth-contract"
	const repoName = "team/service"
	namedMaterial, _, err := st.UpsertMaterial(ctx, UpsertMaterialInput{
		ExternalKey: "repo-auth",
		VikingURI:   "viking://resources/git/team/service/auth-contract.md",
		BodyText:    "named repo revision",
	})
	if err != nil {
		t.Fatal(err)
	}
	named, _, err := st.UpsertSpecForRepo(ctx, repoName, slug, "Repo auth", namedMaterial.ID, namedMaterial.BlobSHA256, "contract")
	if err != nil {
		t.Fatal(err)
	}
	in := AtomicIngestInput{
		TransitionKey: "import-auth-first",
		SpecSlug:      slug,
		SpecTitle:     "Default auth",
		Material: UpsertMaterialInput{
			SourceID:    "git",
			ExternalKey: "openspec/specs/auth-contract/spec.md",
			VikingURI:   "viking://resources/specs/auth-contract/spec.md",
			BodyText:    "first revision",
		},
	}
	first, err := st.CommitSourceVersion(ctx, in)
	if err != nil || first.Spec == nil || first.Spec.Revision != 1 {
		t.Fatalf("first import: result=%+v err=%v", first, err)
	}

	in.TransitionKey = "import-auth-second"
	in.Material.BodyText = "second revision"
	second, err := st.CommitSourceVersion(ctx, in)
	if err != nil || second.Spec == nil || second.Spec.Revision != 2 || second.Spec.ID != first.Spec.ID {
		t.Fatalf("updated import: result=%+v err=%v", second, err)
	}

	got, err := st.GetSpecBySlug(ctx, slug)
	if err != nil || got.ID != first.Spec.ID || got.Revision != 2 || got.BodyText != in.Material.BodyText {
		t.Fatalf("default spec after update: spec=%+v err=%v", got, err)
	}
	same, changed, err := st.UpsertSpec(ctx, slug, got.Title, got.SourceMaterialID, got.CurrentSHA256)
	if err != nil || changed || same.ID != got.ID || same.Revision != got.Revision {
		t.Fatalf("same-SHA upsert after import: spec=%+v changed=%v err=%v", same, changed, err)
	}
	other, err := st.GetSpecByRepoSlug(ctx, repoName, slug)
	if err != nil || other.ID != named.ID || other.Revision != named.Revision || other.CurrentSHA256 != named.CurrentSHA256 || other.BodyText != namedMaterial.BodyText {
		t.Fatalf("named repo spec after default import: spec=%+v err=%v", other, err)
	}

	repeated, err := st.CommitSourceVersion(ctx, in)
	if err != nil || !repeated.Deduplicated || repeated.Spec == nil || repeated.Spec.ID != got.ID || repeated.Spec.Revision != got.Revision {
		t.Fatalf("repeated import: result=%+v err=%v", repeated, err)
	}
}

func TestRepositoryProjectSlugPersistenceAndLookup(t *testing.T) {
	runSDD101RepositorySuite(t, NewMemoryStore())
}

func TestRepositorySlugCollisionAndExplicitOverride(t *testing.T) {
	runSDD101RepositorySuite(t, NewMemoryStore())
}

func TestRepositoryReservedSlugRejected(t *testing.T) {
	mem := NewMemoryStore()
	if _, err := mem.UpsertRepository(context.Background(), RepositoryRecord{
		RepoID:    "org-a/specs",
		ProjectID: "payments",
	}); !errors.Is(err, contracts.ErrReservedRepoSegment) {
		t.Fatalf("expected ErrReservedRepoSegment, got %v", err)
	}
}

func TestRepositorySameSlugDifferentProjects(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	if _, err := mem.UpsertRepository(ctx, RepositoryRecord{RepoID: "org-a/api", ProjectID: "proj-a"}); err != nil {
		t.Fatalf("proj-a/api: %v", err)
	}
	if _, err := mem.UpsertRepository(ctx, RepositoryRecord{RepoID: "org-b/api", ProjectID: "proj-b"}); err != nil {
		t.Fatalf("proj-b/api: %v", err)
	}
	a, err := mem.GetRepositoryByProjectSlug(ctx, "proj-a", "api")
	if err != nil || a.RepoID != "org-a/api" {
		t.Fatalf("GetRepositoryByProjectSlug(proj-a, api) = (%+v, %v)", a, err)
	}
	b, err := mem.GetRepositoryByProjectSlug(ctx, "proj-b", "api")
	if err != nil || b.RepoID != "org-b/api" {
		t.Fatalf("GetRepositoryByProjectSlug(proj-b, api) = (%+v, %v)", b, err)
	}
}

func TestSpecRevisionsLifecycleParity(t *testing.T) {
	runSDD101SpecRevisionsSuite(t, NewMemoryStore())
}

func TestSpecProjectAndRepoScopingParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	if _, err := mem.UpsertRepository(ctx, RepositoryRecord{RepoID: "org-a/ledger", ProjectID: "finance"}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	sp, _, err := mem.UpsertSpecForRepo(ctx, "org-a/ledger", "ledger-api", "Ledger API", "", "sha-1", "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	if sp.ProjectID != "finance" || sp.RepoID != "org-a/ledger" {
		t.Fatalf("unexpected spec scoping: %+v", sp)
	}
}

func TestTaskProjectKeyInheritanceParity(t *testing.T) {
	runSDD101TasksProjectKeySuite(t, NewMemoryStore())
}

func TestTaskTicketKeyCaseInsensitiveCollisionParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	seedWave1Actor(t, mem, "dev-1", contracts.RoleMember)
	if _, err := mem.CreateTask(ctx, CreateTaskInput{ProjectKey: "finance", TicketKey: "SDD-101", Title: "A", CreatedBy: "dev-1"}); err != nil {
		t.Fatalf("first CreateTask: %v", err)
	}
	if _, err := mem.CreateTask(ctx, CreateTaskInput{ProjectKey: "finance", TicketKey: "sdd-101", Title: "B", CreatedBy: "dev-1"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second CreateTask err = %v, want ErrConflict", err)
	}
}

func TestTaskTicketKeyCrossProjectAndLookupParity(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryStore()
	seedWave1Actor(t, mem, "dev-1", contracts.RoleMember)
	t1, err := mem.CreateTask(ctx, CreateTaskInput{ProjectKey: "proj-a", TicketKey: "SDD-101", Title: "A", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("t1: %v", err)
	}
	t2, err := mem.CreateTask(ctx, CreateTaskInput{ProjectKey: "proj-b", TicketKey: "SDD-101", Title: "B", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatalf("t2: %v", err)
	}
	got1, err := mem.GetTaskByProjectTicket(ctx, "PROJ-A", "sdd-101")
	if err != nil || got1.ID != t1.ID {
		t.Fatalf("lookup proj-a = (%+v, %v)", got1, err)
	}
	got2, err := mem.GetTaskByProjectTicket(ctx, "proj-b", "SDD-101")
	if err != nil || got2.ID != t2.ID {
		t.Fatalf("lookup proj-b = (%+v, %v)", got2, err)
	}
}

func TestStoreAuditURLCollisionsParity(t *testing.T) {
	runSDD101AuditSuite(t, NewMemoryStore())
}
