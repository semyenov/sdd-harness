package contextpack_test

import (
	"context"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAssemblePopulatesTrustLevel(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/repo:openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/alpha/repos/org/repo/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "Authentication specification for token verification.",
	})
	if err != nil {
		t.Fatalf("upsert spec: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/repo:docs/guide.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/alpha/repos/org/repo/docs/guide.md",
		Title:       "Repo Guide",
		BodyText:    "Token verification guide in repo docs.",
	})
	if err != nil {
		t.Fatalf("upsert doc: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "external:confluence:123",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/alpha/external/confluence/123.md",
		Title:       "Confluence Note",
		BodyText:    "External note about token verification.",
		Provenance:  map[string]any{"kind": "confluence"},
	})
	if err != nil {
		t.Fatalf("upsert external: %v", err)
	}

	resp, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		Query: "token verification",
		Limit: 8,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(resp.Materials) != 3 {
		t.Fatalf("expected 3 materials, got %d", len(resp.Materials))
	}

	byTitle := make(map[string]contextpack.MaterialItem, len(resp.Materials))
	for _, m := range resp.Materials {
		byTitle[m.Title] = m
	}
	if got := byTitle["Auth Spec"].TrustLevel; got != "canonical" {
		t.Fatalf("Auth Spec TrustLevel = %q, want canonical", got)
	}
	if got := byTitle["Repo Guide"].TrustLevel; got != "task_evidence" {
		t.Fatalf("Repo Guide TrustLevel = %q, want task_evidence", got)
	}
	if got := byTitle["Confluence Note"].TrustLevel; got != "external_evidence" {
		t.Fatalf("Confluence Note TrustLevel = %q, want external_evidence", got)
	}
	if resp.Materials[0].Title != "Auth Spec" {
		t.Fatalf("expected canonical Auth Spec at index 0 after U-shaped ordering, got %q", resp.Materials[0].Title)
	}
}

func TestAssembleProjectIsolationAndUnifiedRepoURI(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/repo-a:docs/a.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-a/repos/org/repo-a/docs/a.md",
		Title:       "Proj A Doc",
		BodyText:    "Shared keyword billing ledger for project A.",
	})
	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/repo-b:docs/b.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-b/repos/org/repo-b/docs/b.md",
		Title:       "Proj B Doc",
		BodyText:    "Shared keyword billing ledger for project B.",
	})
	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:proj-b:dec",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/projects/proj-b/repos/org/repo-b/team/dec.md",
		Title:       "Proj B Decision",
		BodyText:    "Project B team decision on billing ledger.",
	})

	resp, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID: "proj-a",
		RepoName:  "org/repo-a",
		Query:     "billing ledger",
		Limit:     8,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(resp.Materials) != 1 {
		t.Fatalf("expected 1 material for proj-a, got %d: %+v", len(resp.Materials), resp.Materials)
	}
	if resp.Materials[0].Title != "Proj A Doc" {
		t.Fatalf("unexpected material: %q", resp.Materials[0].Title)
	}

	hits, _, err := contextpack.HybridSearch(ctx, mem, nil, contextpack.SearchOptions{
		ProjectID: "proj-a",
		RepoName:  "org/repo-a",
		Query:     "billing ledger",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("HybridSearch: %v", err)
	}
	if len(hits) != 1 || hits[0].Title != "Proj A Doc" {
		t.Fatalf("expected only Proj A Doc from HybridSearch, got %+v", hits)
	}
}

func TestAssemblePhasePathScopeLayeredBudgetAndADRs(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "org/payments",
		DisplayName:   "Payments Service",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	_, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-pay",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/payments",
		SourcePath: "docs/adr/0001-idempotency.md",
		Title:      "ADR-0001 Idempotency Keys",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-0001 Idempotency Keys\nUse UUIDv7 idempotency keys for settlement.",
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}

	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/payments:internal/settlement/engine.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-pay/repos/org/payments/docs/settlement.md",
		Title:       "Settlement Engine",
		BodyText:    "Settlement processing with idempotency.",
		Provenance:  map[string]any{"path": "internal/settlement/engine.go"},
	})
	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/payments:docs/other.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-pay/repos/org/payments/docs/other.md",
		Title:       "Other Doc",
		BodyText:    "Settlement notes unrelated to path scope.",
		Provenance:  map[string]any{"path": "docs/other.md"},
	})

	resp, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID:  "proj-pay",
		RepoName:   "org/payments",
		Phase:      "implement",
		PathScopes: []string{"internal/settlement"},
		Query:      "settlement",
		MaxBytes:   4096,
		Limit:      8,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if !strings.Contains(resp.ArchitectureOverview, "org/payments") {
		t.Fatalf("expected C4 ArchitectureOverview reserved in L0, got %q", resp.ArchitectureOverview)
	}
	if len(resp.ADRs) != 1 || resp.ADRs[0].Title != "ADR-0001 Idempotency Keys" {
		t.Fatalf("expected 1 ADR in ContextPack, got %+v", resp.ADRs)
	}
	if len(resp.Materials) < 2 {
		t.Fatalf("expected at least 2 materials, got %d", len(resp.Materials))
	}
	if resp.Materials[0].Title != "Settlement Engine" {
		t.Fatalf("expected path-scoped Settlement Engine ranked first, got %q", resp.Materials[0].Title)
	}
}
