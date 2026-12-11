package contextpack

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubDegradedScopedOV struct {
	hits []openviking.SemanticHit
}

func (s *stubDegradedScopedOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (s *stubDegradedScopedOV) PutSkill(context.Context, string, string) error { return nil }
func (s *stubDegradedScopedOV) Health(context.Context) error                   { return nil }
func (s *stubDegradedScopedOV) FindScoped(context.Context, string, openviking.FindOptions) ([]openviking.SemanticHit, error) {
	return s.hits, nil
}

func TestContextPackStrictRepoSpecNoFallbackPinnedURIsAndProjectArch(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	// Seed spec ONLY in org/repo-b.
	matSpecB, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/repo-b:openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-b/repos/org/repo-b/specs/auth/spec.md",
		Title:       "Repo B Auth Spec",
		BodyText:    "Repo B secret spec body",
		Provenance:  map[string]any{"project_id": "proj-b", "repo_id": "org/repo-b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "org/repo-b", "auth", "Repo B Auth Spec", matSpecB.ID, matSpecB.BlobSHA256, "internal"); err != nil {
		t.Fatal(err)
	}

	// Seed materials in proj-a and proj-b.
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:proj-a:org/repo-a:doc.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-a/repos/org/repo-a/docs/guide.md",
		Title:       "Proj A Guide",
		BodyText:    "Guide for project A",
		Provenance:  map[string]any{"project_id": "proj-a", "repo_id": "org/repo-a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:proj-b:org/repo-b:doc.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-b/repos/org/repo-b/docs/secret.md",
		Title:       "Proj B Secret Doc",
		BodyText:    "Confidential project B doc",
		Provenance:  map[string]any{"project_id": "proj-b", "repo_id": "org/repo-b"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Seed repositories in proj-a and proj-b.
	_, err = mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:    "proj-a/svc-a",
		ProjectID: "proj-a",
		Kind:      "service",
		Stack:     "go",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:    "proj-b/svc-b",
		ProjectID: "proj-b",
		Kind:      "service",
		Stack:     "go",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Spec lookup for org/repo-a must NOT fall back to org/repo-b's spec.
	// 2. PinnedURIs (both prefix "viking://resources/" and direct cross-project URI) must NOT leak proj-b.
	// 3. ArchitectureOverview with ProjectID="proj-a" must exclude proj-b/svc-b.
	pack, err := Assemble(ctx, mem, nil, Request{
		ProjectID: "proj-a",
		RepoName:  "org/repo-a",
		SpecSlug:  "auth",
		PinnedURIs: []string{
			"viking://resources/",
			"viking://resources/projects/proj-b/repos/org/repo-b/docs/secret.md",
		},
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if pack.Spec != nil {
		t.Fatalf("expected pack.Spec == nil when repo_name=org/repo-a lacks slug 'auth', got %+v", pack.Spec)
	}
	for _, m := range pack.Materials {
		if strings.Contains(m.VikingURI, "proj-b") || strings.Contains(m.VikingURI, "repo-b") {
			t.Fatalf("cross-project/cross-repo material leaked via PinnedURIs: %s", m.VikingURI)
		}
	}
	if len(pack.Materials) != 1 || pack.Materials[0].Title != "Proj A Guide" {
		t.Fatalf("expected only Proj A Guide in pinned materials, got %+v", pack.Materials)
	}

	// Check ProjectID-only ArchitectureOverview filtering (empty RepoName).
	packProjOnly, err := Assemble(ctx, mem, nil, Request{
		ProjectID: "proj-a",
	})
	if err != nil {
		t.Fatalf("Assemble proj only: %v", err)
	}
	if !strings.Contains(packProjOnly.ArchitectureOverview, "proj-a/svc-a") {
		t.Fatalf("expected proj-a/svc-a in ArchitectureOverview, got:\n%s", packProjOnly.ArchitectureOverview)
	}
	if strings.Contains(packProjOnly.ArchitectureOverview, "proj-b/svc-b") {
		t.Fatalf("expected proj-b/svc-b to be excluded from ArchitectureOverview for proj-a, got:\n%s", packProjOnly.ArchitectureOverview)
	}
}

func TestApplyLayeredBudgetUTF8SafeArchTruncation(t *testing.T) {
	// L0 budget for total=100 is 15 bytes; 2-byte Cyrillic runes straddle byte 15 (odd boundary).
	arch := strings.Repeat("Б", 30)
	res := ApplyLayeredBudget(100, arch, nil, nil, nil, nil)
	if len(res.ArchitectureOverview) > 15 || len(res.ArchitectureOverview) != 14 {
		t.Fatalf("ArchitectureOverview length = %d, want 14 (rune boundary <= 15)", len(res.ArchitectureOverview))
	}
	if !utf8.ValidString(res.ArchitectureOverview) {
		t.Fatalf("ArchitectureOverview is invalid UTF-8: %x", []byte(res.ArchitectureOverview))
	}
}

func TestDegradedBM25HitsExemptFromCosineThreshold(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs/degraded.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/docs/degraded.md",
		Title:       "Degraded Match",
		BodyText:    "Content matched via BM25 fallback.",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs/low-sem.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/docs/low-sem.md",
		Title:       "Low Semantic Match",
		BodyText:    "Content with low non-degraded cosine score.",
	})
	if err != nil {
		t.Fatal(err)
	}

	ov := &stubDegradedScopedOV{
		hits: []openviking.SemanticHit{
			{URI: "viking://resources/docs/degraded.md", Score: 0.18, Degraded: true},
			{URI: "viking://resources/docs/low-sem.md", Score: 0.18, Degraded: false},
		},
	}

	// 1. HybridSearch keeps degraded BM25 hit (0.18 < 0.35) and drops non-degraded low cosine hit (0.18 < 0.35).
	hits, semUsed, err := HybridSearch(ctx, mem, ov, SearchOptions{
		Query:          "unrelatedtokenxyz",
		Mode:           "semantic",
		ScoreThreshold: 0.35,
		Limit:          10,
	})
	if err != nil {
		t.Fatalf("HybridSearch: %v", err)
	}
	if !semUsed {
		t.Fatalf("expected semUsed=true")
	}
	if len(hits) != 1 || hits[0].VikingURI != "viking://resources/docs/degraded.md" {
		t.Fatalf("expected only degraded BM25 hit in HybridSearch, got %+v", hits)
	}

	// 2. Assemble keeps degraded BM25 hit (0.18 < 0.35) and drops non-degraded low cosine hit.
	pack, err := Assemble(ctx, mem, ov, Request{
		Query:          "unrelatedtokenxyz",
		ScoreThreshold: 0.35,
		Limit:          10,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(pack.Materials) != 1 || pack.Materials[0].VikingURI != "viking://resources/docs/degraded.md" {
		t.Fatalf("expected only degraded BM25 hit in Assemble, got %+v", pack.Materials)
	}
}
