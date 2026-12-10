package contextpack

import (
	"context"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAssembleRepoScopingExcludesOtherReposAndResolvesSpec(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	matA, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-a/docs/api.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-a/docs/api.md",
		Title:       "Service A API",
		BodyText:    "Service A API endpoints and auth flow.",
	})
	if err != nil {
		t.Fatalf("upsert matA: %v", err)
	}
	matB, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-b/docs/api.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-b/docs/api.md",
		Title:       "Service B API",
		BodyText:    "Service B API endpoints and auth flow.",
	})
	if err != nil {
		t.Fatalf("upsert matB: %v", err)
	}

	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-a", "billing", "Billing A", matA.ID, matA.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert spec A: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-b", "billing", "Billing B", matB.ID, matB.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert spec B: %v", err)
	}

	// Scenario: Assemble with RepoName="service-a" excludes service-b material.
	packA, err := Assemble(ctx, mem, nil, Request{
		Query:    "api",
		RepoName: "service-a",
	})
	if err != nil {
		t.Fatalf("Assemble(service-a) error: %v", err)
	}
	var gotA, gotB bool
	for _, m := range packA.Materials {
		if m.VikingURI == matA.VikingURI {
			gotA = true
		}
		if m.VikingURI == matB.VikingURI {
			gotB = true
		}
	}
	if !gotA {
		t.Fatalf("expected service-a material in packA")
	}
	if gotB {
		t.Fatalf("expected service-b material to be excluded from packA")
	}

	// Scenario: Assemble with SpecSlug="billing" and RepoName="service-b" resolves service-b spec.
	packB, err := Assemble(ctx, mem, nil, Request{
		SpecSlug: "billing",
		RepoName: "service-b",
	})
	if err != nil {
		t.Fatalf("Assemble(service-b, billing) error: %v", err)
	}
	if packB.Spec == nil || packB.Spec.RepoName != "service-b" || packB.Spec.Title != "Billing B" {
		t.Fatalf("got spec %+v, want Billing B for service-b", packB.Spec)
	}

	// Scenario: Empty RepoName keeps backward compatibility and returns both repos.
	packAll, err := Assemble(ctx, mem, nil, Request{
		Query: "api",
	})
	if err != nil {
		t.Fatalf("Assemble(all) error: %v", err)
	}
	if len(packAll.Materials) < 2 {
		t.Fatalf("expected at least 2 materials without repo filter, got %d", len(packAll.Materials))
	}

	// HybridSearch also respects RepoName.
	hits, _, err := HybridSearch(ctx, mem, nil, SearchOptions{
		Query:    "api",
		RepoName: "service-a",
	})
	if err != nil {
		t.Fatalf("HybridSearch error: %v", err)
	}
	for _, h := range hits {
		if h.VikingURI == matB.VikingURI {
			t.Fatalf("HybridSearch leaked service-b material when RepoName=service-a")
		}
	}
}

func TestAssembleC4ArchitectureOverviewScopedByRepo(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	archA := `{"version":1,"repo_id":"service-a","containers":[{"id":"api-a","kind":"service","stack":"go"}],"components":[{"id":"core-a","packages":["internal/a"]}]}`
	archB := `{"version":1,"repo_id":"service-b","containers":[{"id":"api-b","kind":"service","stack":"go"}],"components":[{"id":"core-b","packages":["internal/b"]}]}`
	archC := `{"version":1,"repo_id":"service-c","containers":[{"id":"api-c","kind":"service","stack":"go"}],"components":[{"id":"core-c","packages":["internal/c"]}]}`

	for _, r := range []store.RepositoryRecord{
		{RepoID: "service-a", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archA)},
		{RepoID: "service-b", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archB)},
		{RepoID: "service-c", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archC)},
	} {
		if _, err := mem.UpsertRepository(ctx, r); err != nil {
			t.Fatalf("upsert repo %s: %v", r.RepoID, err)
		}
	}
	if err := mem.ReplaceRepoDependencies(ctx, "service-a", []store.RepoDependency{
		{ConsumerRepoID: "service-a", ProviderRepoID: "service-b", ContractSlug: "payments"},
	}); err != nil {
		t.Fatalf("replace deps: %v", err)
	}

	pack, err := Assemble(ctx, mem, nil, Request{
		RepoName: "service-a",
	})
	if err != nil {
		t.Fatalf("Assemble error: %v", err)
	}
	ov := pack.ArchitectureOverview
	if !strings.Contains(ov, "Repo: service-a") || !strings.Contains(ov, "api-a") || !strings.Contains(ov, "core-a") {
		t.Fatalf("expected full C2/C3 details for service-a, got:\n%s", ov)
	}
	if !strings.Contains(ov, "Repo: service-b") {
		t.Fatalf("expected compact 1-hop L1 entry for service-b, got:\n%s", ov)
	}
	if strings.Contains(ov, "core-b") {
		t.Fatalf("expected service-b C3 components to be omitted, got:\n%s", ov)
	}
	if strings.Contains(ov, "service-c") || strings.Contains(ov, "core-c") {
		t.Fatalf("expected unrelated service-c to be excluded, got:\n%s", ov)
	}
}
