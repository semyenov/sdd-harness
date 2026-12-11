package contextpack_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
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
		ProjectID:     "proj-pay",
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
	if resp.TotalBytes > 4096 {
		t.Fatalf("expected TotalBytes <= 4096, got %d", resp.TotalBytes)
	}
}

func TestAssembleExcludesCrossProjectRepoFromC4Overview(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	// Upsert org/payments without explicit ProjectID: MemoryStore derives ProjectID="org".
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "org/payments",
		DisplayName:   "Org Payments Service",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository org/payments: %v", err)
	}
	// Upsert another repo explicitly owned by project "other-proj".
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/ledger",
		ProjectID:     "other-proj",
		DisplayName:   "Other Project Ledger",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository acme/ledger: %v", err)
	}

	respDerived, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID: "proj-pay",
		RepoName:  "org/payments",
		MaxBytes:  4096,
	})
	if err != nil {
		t.Fatalf("Assemble derived mismatch: %v", err)
	}
	if strings.Contains(respDerived.ArchitectureOverview, "org/payments") {
		t.Fatalf("cross-project repo org/payments (ProjectID=org) leaked into proj-pay ArchitectureOverview: %q", respDerived.ArchitectureOverview)
	}

	respExplicit, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID: "proj-pay",
		RepoName:  "acme/ledger",
		MaxBytes:  4096,
	})
	if err != nil {
		t.Fatalf("Assemble explicit mismatch: %v", err)
	}
	if strings.Contains(respExplicit.ArchitectureOverview, "acme/ledger") {
		t.Fatalf("cross-project repo acme/ledger (ProjectID=other-proj) leaked into proj-pay ArchitectureOverview: %q", respExplicit.ArchitectureOverview)
	}
}

type recordingScopedOV struct {
	hits         []openviking.SemanticHit
	capturedURIs []string
}

func (r *recordingScopedOV) Health(context.Context) error { return nil }
func (r *recordingScopedOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (r *recordingScopedOV) Find(context.Context, string, int) ([]openviking.SemanticHit, error) {
	return r.hits, nil
}
func (r *recordingScopedOV) FindScoped(_ context.Context, _ string, opts openviking.FindOptions) ([]openviking.SemanticHit, error) {
	r.capturedURIs = append([]string(nil), opts.TargetURIs...)
	return r.hits, nil
}

func TestAssembleAssignsHybridReason(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	bothURI := "viking://resources/projects/proj-h/repos/org/api/docs/both.md"
	semURI := "viking://resources/projects/proj-h/repos/org/api/docs/sem.md"

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/both.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   bothURI,
		Title:       "Dual Channel Guide",
		BodyText:    "Idempotent settlement token verification rules. " + strings.Repeat("Extra detail. ", 40),
		OverviewL1:  "Idempotent settlement overview.",
		AbstractL0:  "Idempotent settlement abstract.",
	})
	if err != nil {
		t.Fatalf("upsert both: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/sem.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   semURI,
		Title:       "Semantic Only Guide",
		BodyText:    "Unrelated lexical words for vector match.",
		OverviewL1:  "Semantic overview.",
		AbstractL0:  "Semantic abstract.",
	})
	if err != nil {
		t.Fatalf("upsert sem: %v", err)
	}

	ov := &recordingScopedOV{
		hits: []openviking.SemanticHit{
			{URI: bothURI, Score: 0.91},
			{URI: semURI, Score: 0.85},
		},
	}

	resp, err := contextpack.Assemble(ctx, mem, ov, contextpack.Request{
		ProjectID: "proj-h",
		Query:     "idempotent settlement",
		Limit:     8,
		MaxBytes:  1024, // L3 budget = 204 bytes -> forces tier degradation for Dual Channel Guide
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}

	byURI := make(map[string]contextpack.MaterialItem, len(resp.Materials))
	totalMatBytes := 0
	wantTierCounts := make(map[string]int)
	for _, m := range resp.Materials {
		byURI[m.VikingURI] = m
		totalMatBytes += len(m.BodyText)
		if m.Tier != "" {
			wantTierCounts[m.Tier]++
		}
	}
	dual, ok := byURI[bothURI]
	if !ok {
		t.Fatalf("expected dual-channel material in response, got %+v", resp.Materials)
	}
	if dual.Reason != "hybrid" {
		t.Fatalf("dual-channel Reason = %q, want hybrid", dual.Reason)
	}
	if dual.Tier != "l1" && dual.Tier != "l0" {
		t.Fatalf("expected dual-channel material degraded to l1/l0 within L3 budget, got tier=%q len=%d", dual.Tier, len(dual.BodyText))
	}
	if resp.TotalBytes != len(resp.ArchitectureOverview)+totalMatBytes {
		t.Fatalf("TotalBytes=%d, want %d", resp.TotalBytes, len(resp.ArchitectureOverview)+totalMatBytes)
	}
	for tier, cnt := range wantTierCounts {
		if resp.TierCounts[tier] != cnt {
			t.Fatalf("TierCounts[%q]=%d, want %d (full=%+v)", tier, resp.TierCounts[tier], cnt, resp.TierCounts)
		}
	}
}

func TestSemanticSidecarHitsDoNotDoubleBoostRRF(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	docAURI := "viking://resources/projects/proj-rrf/repos/org/api/docs/a/doc.md"
	docBURI := "viking://resources/projects/proj-rrf/repos/org/api/docs/b/doc.md"
	docCURI := "viking://resources/projects/proj-rrf/repos/org/api/docs/c/doc.md"

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/a/doc.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   docAURI,
		Title:       "Doc A",
		BodyText:    "Alpha content without query term.",
	})
	if err != nil {
		t.Fatalf("upsert A: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/b/doc.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   docBURI,
		Title:       "Doc B",
		BodyText:    "Beta content without query term.",
	})
	if err != nil {
		t.Fatalf("upsert B: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/c/doc.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   docCURI,
		Title:       "Doc C",
		BodyText:    "Gamma content resolved only via sidecar.",
	})
	if err != nil {
		t.Fatalf("upsert C: %v", err)
	}

	// Doc B appears first (rank 0). Doc A appears at rank 1 AND via sidecars at ranks 2 & 3.
	// Doc C appears ONLY via sidecar at rank 4 (proving sidecar resolution works while dedup blocks double-boost).
	ov := &recordingScopedOV{
		hits: []openviking.SemanticHit{
			{URI: docBURI, Score: 0.92},
			{URI: docAURI, Score: 0.88},
			{URI: "viking://resources/projects/proj-rrf/repos/org/api/docs/a/.abstract.md", Score: 0.87},
			{URI: "viking://resources/projects/proj-rrf/repos/org/api/docs/a/.overview.md", Score: 0.86},
			{URI: "viking://resources/projects/proj-rrf/repos/org/api/docs/c/.abstract.md", Score: 0.85},
		},
	}

	hits, semUsed, err := contextpack.HybridSearch(ctx, mem, ov, contextpack.SearchOptions{
		ProjectID: "proj-rrf",
		Query:     "unmatchedlexicaltoken",
		Mode:      "semantic",
		Limit:     10,
	})
	if err != nil || !semUsed {
		t.Fatalf("HybridSearch: semUsed=%v err=%v", semUsed, err)
	}
	if len(hits) != 3 {
		t.Fatalf("expected 3 hits, got %d: %+v", len(hits), hits)
	}
	wantScoreB := 1.0 / 61.0
	wantScoreA := 1.0 / 62.0
	wantScoreC := 1.0 / 65.0
	if hits[0].VikingURI != docBURI || math.Abs(hits[0].Score-wantScoreB) > 1e-9 {
		t.Fatalf("expected Doc B ranked first with score %.6f, got %+v", wantScoreB, hits[0])
	}
	if hits[1].VikingURI != docAURI || math.Abs(hits[1].Score-wantScoreA) > 1e-9 {
		t.Fatalf("expected Doc A ranked second with single RRF score %.6f, got %+v", wantScoreA, hits[1])
	}
	if hits[2].VikingURI != docCURI || math.Abs(hits[2].Score-wantScoreC) > 1e-9 {
		t.Fatalf("expected Doc C resolved via sidecar with score %.6f, got %+v", wantScoreC, hits[2])
	}

	resp, err := contextpack.Assemble(ctx, mem, ov, contextpack.Request{
		ProjectID: "proj-rrf",
		Query:     "unmatchedlexicaltoken",
		Limit:     8,
		MaxBytes:  4096,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(resp.Materials) != 3 {
		t.Fatalf("expected 3 materials, got %d", len(resp.Materials))
	}
	scoreByURI := make(map[string]float64, len(resp.Materials))
	for _, m := range resp.Materials {
		scoreByURI[m.VikingURI] = m.Score
	}
	if math.Abs(scoreByURI[docBURI]-wantScoreB) > 1e-9 {
		t.Fatalf("Assemble Doc B score = %.6f, want %.6f", scoreByURI[docBURI], wantScoreB)
	}
	if math.Abs(scoreByURI[docAURI]-wantScoreA) > 1e-9 {
		t.Fatalf("Assemble Doc A score = %.6f, want %.6f (must not double-boost via sidecars)", scoreByURI[docAURI], wantScoreA)
	}
	if math.Abs(scoreByURI[docCURI]-wantScoreC) > 1e-9 {
		t.Fatalf("Assemble Doc C score = %.6f, want %.6f (sidecar resolution)", scoreByURI[docCURI], wantScoreC)
	}
}

func TestAssembleADRByteAccountingAndTruncation(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/pay:docs/guide.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-adr/repos/org/pay/docs/guide.md",
		Title:       "Settlement Guide",
		BodyText:    "Compact settlement note.",
	})
	if err != nil {
		t.Fatalf("upsert material: %v", err)
	}
	_, _, err = mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-adr",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/pay",
		SourcePath: "docs/adr/0001-large.md",
		Title:      "ADR-0001 Large Decision",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Settlement " + strings.Repeat("Ж", 700),
	})
	if err != nil {
		t.Fatalf("UpsertADR 1: %v", err)
	}
	_, _, err = mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-adr",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/pay",
		SourcePath: "docs/adr/0002-overflow.md",
		Title:      "ADR-0002 Second Decision",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Settlement " + strings.Repeat("Д", 700),
	})
	if err != nil {
		t.Fatalf("UpsertADR 2: %v", err)
	}

	const maxBytes = 1024
	resp, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID: "proj-adr",
		RepoName:  "org/pay",
		Query:     "settlement",
		MaxBytes:  maxBytes,
		Limit:     8,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if resp.TotalBytes > maxBytes {
		t.Fatalf("expected TotalBytes <= %d, got %d", maxBytes, resp.TotalBytes)
	}
	if len(resp.ADRs) == 0 {
		t.Fatalf("expected at least 1 truncated ADR within budget")
	}

	expectedBytes := len(resp.ArchitectureOverview)
	for _, m := range resp.Materials {
		expectedBytes += len(m.BodyText)
	}
	for _, a := range resp.ADRs {
		if !utf8.ValidString(a.BodyMD) {
			t.Fatalf("expected valid UTF-8 in ADR BodyMD")
		}
		expectedBytes += len(a.Title) + len(a.BodyMD)
	}
	if resp.TotalBytes != expectedBytes {
		t.Fatalf("TotalBytes=%d, want exact sum %d (arch + materials + ADRs)", resp.TotalBytes, expectedBytes)
	}

	// Tight budget where no ADR can fit (remaining < len(Title) + 128).
	tightResp, err := contextpack.Assemble(ctx, mem, nil, contextpack.Request{
		ProjectID: "proj-adr",
		RepoName:  "org/pay",
		Query:     "settlement",
		MaxBytes:  160,
		Limit:     8,
	})
	if err != nil {
		t.Fatalf("Assemble tight: %v", err)
	}
	if tightResp.TotalBytes > 160 {
		t.Fatalf("expected tight TotalBytes <= 160, got %d", tightResp.TotalBytes)
	}
	if len(tightResp.ADRs) != 0 {
		t.Fatalf("expected ADRs omitted when remaining budget < len(Title)+128, got %d", len(tightResp.ADRs))
	}
}

func TestAssembleAndHybridSearchFallbackWhenTargetURIsOnlyTraversal(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	safeURI := "viking://resources/projects/proj-safe/repos/org/api/docs/spec.md"
	otherURI := "viking://resources/projects/proj-other/repos/org/api/docs/secret.md"

	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   safeURI,
		Title:       "Safe Project Spec",
		BodyText:    "Idempotent settlement gateway rules.",
	})
	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/other:docs/secret.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   otherURI,
		Title:       "Other Project Secret",
		BodyText:    "Idempotent settlement gateway secret.",
	})

	traversalURI := "viking://resources/projects/proj-safe/../proj-other/repos/org/api/docs/secret.md"
	ov := &recordingScopedOV{
		hits: []openviking.SemanticHit{
			{URI: safeURI, Score: 0.90},
			{URI: otherURI, Score: 0.95},
		},
	}

	resp, err := contextpack.Assemble(ctx, mem, ov, contextpack.Request{
		ProjectID:  "proj-safe",
		Query:      "idempotent settlement",
		TargetURIs: []string{traversalURI},
		Limit:      8,
		MaxBytes:   4096,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	wantPrefix := "viking://resources/projects/proj-safe/"
	if len(ov.capturedURIs) != 1 || ov.capturedURIs[0] != wantPrefix {
		t.Fatalf("Assemble FindScoped TargetURIs = %+v, want [%s]", ov.capturedURIs, wantPrefix)
	}
	if len(resp.Materials) != 1 || resp.Materials[0].VikingURI != safeURI {
		t.Fatalf("expected safe project material to survive fallback filtering in Assemble, got %+v", resp.Materials)
	}

	ov.capturedURIs = nil
	hits, semUsed, err := contextpack.HybridSearch(ctx, mem, ov, contextpack.SearchOptions{
		ProjectID: "proj-safe",
		Query:     "idempotent settlement",
		TargetURI: traversalURI,
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("HybridSearch: %v", err)
	}
	if !semUsed {
		t.Fatalf("expected semUsed=true")
	}
	if len(ov.capturedURIs) != 1 || ov.capturedURIs[0] != wantPrefix {
		t.Fatalf("HybridSearch FindScoped TargetURIs = %+v, want [%s]", ov.capturedURIs, wantPrefix)
	}
	if len(hits) != 1 || hits[0].VikingURI != safeURI {
		t.Fatalf("expected safe project hit to survive fallback filtering in HybridSearch, got %+v", hits)
	}
}

func TestHybridSearchRejectsTrailingControlCharInTargetURI(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	safeURI := "viking://resources/projects/proj-safe/repos/org/api/docs/spec.md"
	otherURI := "viking://resources/projects/proj-other/repos/org/api/docs/secret.md"

	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/api:docs/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   safeURI,
		Title:       "Safe Project Spec",
		BodyText:    "Idempotent settlement gateway rules.",
	})
	_, _, _ = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/other:docs/secret.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   otherURI,
		Title:       "Other Project Secret",
		BodyText:    "Idempotent settlement gateway secret.",
	})

	ov := &recordingScopedOV{
		hits: []openviking.SemanticHit{
			{URI: safeURI, Score: 0.90},
			{URI: otherURI, Score: 0.95},
		},
	}

	hits, semUsed, err := contextpack.HybridSearch(ctx, mem, ov, contextpack.SearchOptions{
		ProjectID: "proj-safe",
		Query:     "idempotent settlement",
		TargetURI: safeURI + "\t",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("HybridSearch: %v", err)
	}
	if !semUsed {
		t.Fatalf("expected semUsed=true")
	}
	wantPrefix := "viking://resources/projects/proj-safe/"
	if len(ov.capturedURIs) != 1 || ov.capturedURIs[0] != wantPrefix {
		t.Fatalf("HybridSearch FindScoped TargetURIs = %+v, want fallback [%s] for trailing tab", ov.capturedURIs, wantPrefix)
	}
	if len(hits) != 1 || hits[0].VikingURI != safeURI {
		t.Fatalf("expected safe project hit to survive trailing-tab fallback, got %+v", hits)
	}
}

func TestAssembleAndHybridSearchPreserveLegacyURIWithProjectProvenance(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	legacyURI := "viking://resources/git/legacy-pay/settlement.md"
	otherLegacyURI := "viking://resources/git/other-proj/settlement.md"

	_, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/legacy-pay:docs/settlement.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   legacyURI,
		Title:       "Legacy Project Settlement",
		BodyText:    "Legacy URI settlement architecture matched via provenance project_id.",
		Provenance:  map[string]any{"project_id": "proj-legacy"},
	})
	if err != nil {
		t.Fatalf("upsert legacy: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:org/other:docs/settlement.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   otherLegacyURI,
		Title:       "Other Project Legacy Settlement",
		BodyText:    "Other project settlement architecture.",
		Provenance:  map[string]any{"project_id": "proj-other"},
	})
	if err != nil {
		t.Fatalf("upsert other legacy: %v", err)
	}

	ov := &recordingScopedOV{
		hits: []openviking.SemanticHit{
			{URI: legacyURI, Score: 0.88},
			{URI: otherLegacyURI, Score: 0.95},
		},
	}

	resp, err := contextpack.Assemble(ctx, mem, ov, contextpack.Request{
		ProjectID: "proj-legacy",
		Query:     "settlement architecture",
		Limit:     8,
		MaxBytes:  4096,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	wantPrefix := "viking://resources/projects/proj-legacy/"
	if len(ov.capturedURIs) != 1 || ov.capturedURIs[0] != wantPrefix {
		t.Fatalf("Assemble FindScoped TargetURIs = %+v, want [%s]", ov.capturedURIs, wantPrefix)
	}
	if len(resp.Materials) != 1 || resp.Materials[0].VikingURI != legacyURI {
		t.Fatalf("expected legacy-URI proj-legacy material preserved in Assemble, got %+v", resp.Materials)
	}

	ov.capturedURIs = nil
	hits, semUsed, err := contextpack.HybridSearch(ctx, mem, ov, contextpack.SearchOptions{
		ProjectID: "proj-legacy",
		Query:     "settlement architecture",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("HybridSearch: %v", err)
	}
	if !semUsed {
		t.Fatalf("expected semUsed=true")
	}
	if len(ov.capturedURIs) != 1 || ov.capturedURIs[0] != wantPrefix {
		t.Fatalf("HybridSearch FindScoped TargetURIs = %+v, want [%s]", ov.capturedURIs, wantPrefix)
	}
	if len(hits) != 1 || hits[0].VikingURI != legacyURI {
		t.Fatalf("expected legacy-URI proj-legacy hit preserved in HybridSearch, got %+v", hits)
	}
}
