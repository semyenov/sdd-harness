package contextpack_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeSemanticOV struct {
	hits   []openviking.SemanticHit
	err    error
	onFind func()
}

func (f fakeSemanticOV) Health(context.Context) error { return nil }
func (f fakeSemanticOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (f fakeSemanticOV) Find(context.Context, string, int) ([]openviking.SemanticHit, error) {
	if f.onFind != nil {
		f.onFind()
	}
	return f.hits, f.err
}

func TestAssembleMergesPinnedTeamFTSAndSemanticWithBudget(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs:pinned.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/pinned.md",
		Title:       "Pinned Architecture Guide",
		BodyText:    "Core architecture invariants.",
	})
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:proposal:1",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/team/decisions/adr-01.md",
		Title:       "ADR-01 Use Go 1.26",
		BodyText:    "Team standardized on Go.",
	})
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:analytics:RISKINT-168.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/analytics/RISKINT-168.md",
		Title:       "RISKINT-168 BKI Contract",
		BodyText:    "Exact ticket match for RISKINT-168.",
	})
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:ri:semantic.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/ri/semantic.md",
		Title:       "Credit Bureau Retry Policy",
		BodyText:    strings.Repeat("Semantic policy detail. ", 40),
	})

	ov := fakeSemanticOV{
		hits: []openviking.SemanticHit{
			{URI: "viking://resources/git/ri/semantic.md", Score: 0.88},
			{URI: "viking://resources/git/analytics/RISKINT-168.md", Score: 0.75}, // дубликат из FTS
		},
	}

	pack, err := contextpack.Assemble(ctx, repo, ov, contextpack.Request{
		Query:      "RISKINT-168",
		PinnedURIs: []string{"viking://resources/git/docs/pinned.md"},
		Limit:      8,
		MaxBytes:   2048,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if !pack.SemanticUsed {
		t.Fatal("expected SemanticUsed=true")
	}
	type materialSummary struct {
		Title  string
		URI    string
		Reason string
	}
	got := make([]materialSummary, 0, len(pack.Materials))
	for _, material := range pack.Materials {
		got = append(got, materialSummary{
			Title:  material.Title,
			URI:    material.VikingURI,
			Reason: material.Reason,
		})
	}
	// U-shaped ordering places top-1 (pinned) at start, top-2 (hybrid) at end,
	// and lower-priority items (semantic) in the middle; unrelated team_decision
	// is excluded when a non-empty query is provided.
	want := []materialSummary{
		{Title: "Pinned Architecture Guide", URI: "viking://resources/git/docs/pinned.md", Reason: "pinned"},
		{Title: "Credit Bureau Retry Policy", URI: "viking://resources/git/ri/semantic.md", Reason: "semantic"},
		{Title: "RISKINT-168 BKI Contract", URI: "viking://resources/git/analytics/RISKINT-168.md", Reason: "hybrid"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("assembled materials (-want +got):\n%s", diff)
	}
	if pack.TotalBytes > 2100 {
		t.Fatalf("expected byte budget respected, got %d", pack.TotalBytes)
	}
}

func TestAssembleDegradesCleanlyWhenSemanticFails(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:analytics:RISKINT-168.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/analytics/RISKINT-168.md",
		Title:       "RISKINT-168 Spec",
		BodyText:    "Exact FTS match.",
	})

	findCalls := 0
	ov := fakeSemanticOV{err: errors.New("openviking unavailable"), onFind: func() { findCalls++ }}
	pack, err := contextpack.Assemble(ctx, repo, ov, contextpack.Request{
		Query: "RISKINT-168",
	})
	if err != nil {
		t.Fatalf("Assemble should degrade gracefully, got error: %v", err)
	}
	if pack.SemanticUsed {
		t.Fatal("expected SemanticUsed=false on OpenViking error")
	}
	if len(pack.Materials) != 1 || pack.Materials[0].Reason != "fts" {
		t.Fatalf("expected FTS fallback material, got %+v", pack.Materials)
	}

	findCalls = 0
	hits, semanticUsed, err := contextpack.HybridSearch(ctx, repo, ov, contextpack.SearchOptions{
		Query: "RISKINT-168",
		Mode:  "hybrid",
	})
	if err != nil || semanticUsed || len(hits) != 1 || hits[0].VikingURI != "viking://resources/git/analytics/RISKINT-168.md" {
		t.Fatalf("HybridSearch FTS fallback: hits=%+v semantic=%v err=%v", hits, semanticUsed, err)
	}
	if findCalls != 1 {
		t.Fatalf("expected one OpenViking call during hybrid search, got %d", findCalls)
	}
}

func TestAssembleByTaskIDIncludesPinsSpecAndBudget(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok"),
		Active:    true,
	})
	matSpec, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "Auth spec body.",
	})
	sp, _, _ := repo.UpsertSpec(ctx, "auth", "Auth Spec", matSpec.ID, matSpec.BlobSHA256)

	matPin, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs:pin.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/pin.md",
		Title:       "Pinned Task Material",
		BodyText:    "Detailed pinned material for task.",
	})
	matURI, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs:guide.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/guide.md",
		Title:       "Pinned URI Guide",
		BodyText:    strings.Repeat("Guide content. ", 80),
	})

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:  "RISKINT-301",
		Title:      "Auth Web UI",
		CreatedBy:  "dev-1",
		SpecID:     sp.ID,
		PinnedURIs: []string{matURI.VikingURI},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskPin(ctx, task.ID, matPin.ID, "", matPin.BlobSHA256); err != nil {
		t.Fatalf("SetTaskPin: %v", err)
	}

	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		TaskID:   task.ID,
		MaxBytes: 1024,
	})
	if err != nil {
		t.Fatalf("Assemble by task_id: %v", err)
	}
	if pack.Spec == nil || pack.Spec.Slug != "auth" {
		t.Fatalf("expected linked spec auth, got %+v", pack.Spec)
	}
	if len(pack.Materials) < 2 {
		t.Fatalf("expected at least 2 pinned materials, got %+v", pack.Materials)
	}
	if pack.Materials[0].MaterialID != matPin.ID || pack.Materials[0].Reason != "pinned" {
		t.Fatalf("expected task_material_pin first, got %+v", pack.Materials[0])
	}
	if pack.Materials[1].MaterialID != matURI.ID || pack.Materials[1].Reason != "pinned" {
		t.Fatalf("expected task pinned_uri second, got %+v", pack.Materials[1])
	}
	if pack.TotalBytes > 1024 {
		t.Fatalf("expected TotalBytes <= 1024, got %d", pack.TotalBytes)
	}

	// Несуществующий task_id возвращает store.ErrNotFound.
	if _, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		TaskID: "00000000-0000-0000-0000-000000000099",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown task_id, got %v", err)
	}
}

func TestAssembleKeepsPinnedRevisionAndValidUTF8Truncation(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok"),
		Active:    true,
	})
	v1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "git:docs:cyrillic.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/git/docs/cyrillic.md",
		Title:         "Кириллица",
		BodyText:      "ВЕРСИЯ_1: " + strings.Repeat("Привет мир! ", 60),
		SourceVersion: "v1",
	})
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "UTF-8 и пин v1",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskPin(ctx, task.ID, v1.ID, "", v1.BlobSHA256); err != nil {
		t.Fatalf("SetTaskPin: %v", err)
	}
	// Обновляем материал до v2 после закрепления.
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "git:docs:cyrillic.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/git/docs/cyrillic.md",
		Title:         "Кириллица v2",
		BodyText:      "ВЕРСИЯ_2: " + strings.Repeat("Новый текст! ", 60),
		SourceVersion: "v2",
	})

	// Проверяем нечетный бюджет байт: должна вернуться именно закрепленная ВЕРСИЯ_1 и валидный UTF-8.
	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		TaskID:   task.ID,
		MaxBytes: 575,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(pack.Materials) != 1 {
		t.Fatalf("expected 1 material, got %d", len(pack.Materials))
	}
	got := pack.Materials[0]
	if !strings.HasPrefix(got.BodyText, "ВЕРСИЯ_1:") || got.BlobSHA256 != v1.BlobSHA256 {
		t.Fatalf("expected pinned v1 revision, got sha=%s body=%q", got.BlobSHA256, got.BodyText[:30])
	}
	if !utf8.ValidString(got.BodyText) {
		t.Fatalf("expected valid UTF-8 after truncation, got invalid bytes")
	}
	if pack.TotalBytes > 575 {
		t.Fatalf("expected TotalBytes <= 575, got %d", pack.TotalBytes)
	}
}

type fakeTieredRelOV struct {
	fakeSemanticOV
	relations map[string][]openviking.Relation
}

func (f *fakeTieredRelOV) Relations(_ context.Context, uri string) ([]openviking.Relation, error) {
	return f.relations[uri], nil
}
func (f *fakeTieredRelOV) Link(_ context.Context, _, _, _ string) error { return nil }
func (f *fakeTieredRelOV) Unlink(_ context.Context, _, _ string) error  { return nil }

func TestAssembleProgressiveTiersRRFRelationsAndPostFilter(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	// Активная спецификация + связанное решение + большой документ + отозванный документ.
	specMat, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repo:openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "# Auth Spec\n\nAuthentication specification.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "auth", "Auth Spec", specMat.ID, specMat.BlobSHA256)

	relDoc, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs/adr-auth.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/adr-auth.md",
		Title:       "ADR Auth",
		BodyText:    "# ADR Auth\n\nShort ADR body.\n\n" + strings.Repeat("Detailed ADR notes. ", 120),
		AbstractL0:  "ADR Auth: short L0 summary",
		OverviewL1:  "# ADR Auth\n\nConcise L1 overview.",
	})
	bigDoc, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs/big-guide.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/big-guide.md",
		Title:       "Big Guide",
		BodyText:    "# Big Guide\n\nAuthentication big guide.\n\n" + strings.Repeat("Long paragraph text. ", 250),
		AbstractL0:  "Big Guide: L0 summary for auth",
		OverviewL1:  "# Big Guide\n\nL1 structured overview for auth.",
	})
	revokedDoc, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:docs/revoked.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/docs/revoked.md",
		Title:       "Revoked Secret",
		BodyText:    "REVOKED_CONTENT_MUST_NOT_APPEAR",
	})
	_ = repo.RevokeMaterial(ctx, revokedDoc.ID)

	ov := &fakeTieredRelOV{
		fakeSemanticOV: fakeSemanticOV{
			hits: []openviking.SemanticHit{
				{URI: revokedDoc.VikingURI, Score: 0.99, Abstract: "REVOKED_ABSTRACT_LEAK"},
				{URI: bigDoc.VikingURI, Score: 0.85},
				{URI: "viking://resources/git/docs/.abstract.md", Score: 0.70},
			},
		},
		relations: map[string][]openviking.Relation{
			specMat.VikingURI: {
				{URI: relDoc.VikingURI, Reason: "spec-adr"},
				{URI: revokedDoc.VikingURI, Reason: "revoked-link"},
			},
		},
	}

	// 1. Assemble с ограниченным бюджетом: деградация в L1/L0, 1-hop Relations и post-filter revoked.
	pack, err := contextpack.Assemble(ctx, repo, ov, contextpack.Request{
		SpecSlug: "auth",
		Query:    "authentication",
		MaxBytes: 600,
		Tier:     "auto",
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if !pack.SemanticUsed || !pack.RelationsUsed {
		t.Fatalf("expected semantic_used=true and relations_used=true, got %+v", pack)
	}
	if pack.TotalBytes > 600 {
		t.Fatalf("expected TotalBytes <= 600, got %d", pack.TotalBytes)
	}
	var sawRelated, sawBig bool
	for _, m := range pack.Materials {
		if m.VikingURI == revokedDoc.VikingURI || strings.Contains(m.BodyText, "REVOKED") || strings.Contains(m.Abstract, "REVOKED") {
			t.Fatalf("revoked material leaked into context pack: %+v", m)
		}
		if m.VikingURI == relDoc.VikingURI && m.Reason == "related" && m.Tier == "l1" {
			sawRelated = true
		}
		if m.VikingURI == bigDoc.VikingURI && (m.Tier == "l1" || m.Tier == "l0") {
			sawBig = true
		}
	}
	if !sawRelated || !sawBig {
		t.Fatalf("expected related(l1) and degraded bigDoc(l1/l0), got materials=%+v", pack.Materials)
	}

	// 2. HybridSearch объединяет FTS + semantic, отбрасывает revoked и возвращает AbstractL0.
	hits, semUsed, err := contextpack.HybridSearch(ctx, repo, ov, contextpack.SearchOptions{
		Query: "authentication",
		Mode:  "hybrid",
		Limit: 10,
	})
	if err != nil || !semUsed || len(hits) == 0 {
		t.Fatalf("HybridSearch: hits=%d semUsed=%v err=%v", len(hits), semUsed, err)
	}
	for _, h := range hits {
		if h.VikingURI == revokedDoc.VikingURI {
			t.Fatalf("HybridSearch leaked revoked URI")
		}
		if h.VikingURI == bigDoc.VikingURI && h.AbstractL0 == "" {
			t.Fatalf("HybridSearch missing AbstractL0 for bigDoc")
		}
	}
}

type spyScopedOV struct {
	fakeSemanticOV
	lastOpts openviking.FindOptions
	calls    int
}

func (s *spyScopedOV) FindScoped(_ context.Context, _ string, opts openviking.FindOptions) ([]openviking.SemanticHit, error) {
	s.calls++
	s.lastOpts = opts
	return s.hits, nil
}

func TestScopedSearcherForwardingInAssembleAndHybridSearch(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	activeMat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:repo:openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "Auth requirements and token validation.",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial active: %v", err)
	}
	revokedMat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:repo:openspec/specs/auth/revoked.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/revoked.md",
		Title:       "Revoked Auth",
		BodyText:    "REVOKED secret doc.",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial revoked: %v", err)
	}
	_ = repo.RevokeMaterial(ctx, revokedMat.ID)

	ov := &spyScopedOV{
		fakeSemanticOV: fakeSemanticOV{
			hits: []openviking.SemanticHit{
				{URI: activeMat.VikingURI, Score: 0.82},
				{URI: revokedMat.VikingURI, Score: 0.99},
			},
		},
	}

	// 1. Assemble forwards TargetURIs and ScoreThreshold via ScopedSearcher and filters revoked.
	pack, err := contextpack.Assemble(ctx, repo, ov, contextpack.Request{
		Query:          "auth",
		TargetURIs:     []string{"viking://resources/specs"},
		ScoreThreshold: 0.45,
		Limit:          5,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if ov.calls != 1 || len(ov.lastOpts.TargetURIs) != 1 || ov.lastOpts.TargetURIs[0] != "viking://resources/specs" || ov.lastOpts.ScoreThreshold != 0.45 {
		t.Fatalf("unexpected FindScoped opts in Assemble: calls=%d opts=%+v", ov.calls, ov.lastOpts)
	}
	for _, m := range pack.Materials {
		if m.VikingURI == revokedMat.VikingURI {
			t.Fatalf("revoked material leaked into Assemble result")
		}
	}

	// 2. HybridSearch forwards TargetURI and ScoreThreshold via ScopedSearcher and filters revoked.
	hits, semUsed, err := contextpack.HybridSearch(ctx, repo, ov, contextpack.SearchOptions{
		Query:          "auth",
		Mode:           "semantic",
		TargetURI:      "viking://resources/specs",
		ScoreThreshold: 0.5,
		Limit:          5,
	})
	if err != nil || !semUsed {
		t.Fatalf("HybridSearch: semUsed=%v err=%v", semUsed, err)
	}
	if ov.calls != 2 || len(ov.lastOpts.TargetURIs) != 1 || ov.lastOpts.TargetURIs[0] != "viking://resources/specs" || ov.lastOpts.ScoreThreshold != 0.5 {
		t.Fatalf("unexpected FindScoped opts in HybridSearch: calls=%d opts=%+v", ov.calls, ov.lastOpts)
	}
	for _, h := range hits {
		if h.VikingURI == revokedMat.VikingURI {
			t.Fatalf("revoked material leaked into HybridSearch result")
		}
	}
}

func TestOrderUShaped(t *testing.T) {
	items := []contextpack.MaterialItem{
		{MaterialID: "l0-summary", Reason: "fts", Tier: "l0", Score: 0.02},
		{MaterialID: "top1-pinned", Reason: "pinned", Tier: "l2", Score: 100.0},
		{MaterialID: "mid-related", Reason: "related", Tier: "l1", Score: 30.0},
		{MaterialID: "top2-team", Reason: "team_decision", Tier: "l2", Score: 50.0},
		{MaterialID: "fts-l1", Reason: "fts", Tier: "l1", Score: 0.03},
	}

	got := contextpack.OrderUShaped(items)
	if len(got) != len(items) {
		t.Fatalf("expected %d items, got %d", len(items), len(got))
	}
	// Ranked order: [top1-pinned, top2-team, fts-l1, mid-related, l0-summary]
	// U-shaped:     [top1-pinned, fts-l1, l0-summary, mid-related, top2-team]
	wantOrder := []string{"top1-pinned", "fts-l1", "l0-summary", "mid-related", "top2-team"}
	for i, wantID := range wantOrder {
		if got[i].MaterialID != wantID {
			t.Fatalf("pos %d: want %s, got %s (full=%+v)", i, wantID, got[i].MaterialID, got)
		}
	}

	// Small slices (0, 1, 2) preserve order without dropping items.
	if empty := contextpack.OrderUShaped(nil); len(empty) != 0 {
		t.Fatalf("expected empty slice, got %+v", empty)
	}
	two := contextpack.OrderUShaped(items[:2])
	if len(two) != 2 || two[0].MaterialID != items[0].MaterialID || two[1].MaterialID != items[1].MaterialID {
		t.Fatalf("expected 2-element slice preserved, got %+v", two)
	}
}

func TestAssembleQueryGatedTeamDecisions(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:proposal:noise-1",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/team/decisions/github-pages.md",
		Title:       "GitHub Pages CI check",
		BodyText:    "Unrelated GitHub Pages decision.",
	})
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:specs:data-model.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/specs/data-model.md",
		Title:       "Data Model Specification",
		BodyText:    "PostgreSQL migrations and River periodic jobs.",
	})

	includeTeam := true
	packWithQuery, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		Query:                "postgres migrations",
		IncludeTeamDecisions: &includeTeam,
		Limit:                6,
	})
	if err != nil {
		t.Fatalf("Assemble(query) failed: %v", err)
	}
	for _, m := range packWithQuery.Materials {
		if m.Reason == "team_decision" {
			t.Fatalf("unexpected unconditional team_decision in query pack: %+v", m)
		}
	}
	if len(packWithQuery.Materials) != 1 || packWithQuery.Materials[0].Title != "Data Model Specification" {
		t.Fatalf("expected only Data Model Specification, got %+v", packWithQuery.Materials)
	}

	packWithoutQuery, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		Query:                "",
		IncludeTeamDecisions: &includeTeam,
		Limit:                6,
	})
	if err != nil {
		t.Fatalf("Assemble(empty query) failed: %v", err)
	}
	foundTeam := false
	for _, m := range packWithoutQuery.Materials {
		if m.Reason == "team_decision" && m.VikingURI == "viking://resources/team/decisions/github-pages.md" {
			foundTeam = true
		}
	}
	if !foundTeam {
		t.Fatalf("expected fallback team_decision when query is empty, got %+v", packWithoutQuery.Materials)
	}
}

func TestAssembleADRsByTicketKeyAndC4Ref(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	if err := repo.UpsertActor(ctx, store.Actor{
		ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, Active: true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID: "acme/payments", ProjectID: "acme", RepoSlug: "payments", DefaultBranch: "main", Kind: "service", Stack: "go",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:acme/payments:openspec/specs/payments-contract/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/acme/payments/openspec/specs/payments-contract/spec.md",
		Title:       "Payments Contract",
		BodyText:    "# Payments Contract\n",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}
	spec, _, err := repo.UpsertSpecForRepo(ctx, "acme/payments", "payments-contract", "Payments Contract", mat.ID, mat.BlobSHA256, "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "acme",
		PrimaryRepoID: "acme/payments",
		TicketKey:     "SDD-55",
		Title:         "Payments ADR matching",
		Status:        contracts.TaskStatusInProgress,
		Phase:         contracts.PhaseImplement,
		CreatedBy:     "dev-1",
		SpecID:        spec.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	adr1, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "acme",
		Scope:      contracts.ADRScopeService,
		RepoName:   "acme/payments",
		SourcePath: "docs/adr/0001.md",
		TicketKey:  "SDD-55",
		Title:      "ADR-1 Ticket Match",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-1\n",
	})
	if err != nil {
		t.Fatalf("UpsertADR 1: %v", err)
	}
	adr2, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "acme",
		Scope:      contracts.ADRScopeService,
		RepoName:   "acme/payments",
		SourcePath: "docs/adr/0002.md",
		Title:      "ADR-2 Structured C3 Match",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-2\n",
		AffectsC4:  []string{"c3:acme/payments:api"},
	})
	if err != nil {
		t.Fatalf("UpsertADR 2: %v", err)
	}
	adr3, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "acme",
		Scope:      contracts.ADRScopeService,
		RepoName:   "acme/payments",
		SourcePath: "docs/adr/0003.md",
		Title:      "ADR-3 Bare Legacy Spec Match",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-3\n",
		AffectsC4:  []string{"payments-contract"},
	})
	if err != nil {
		t.Fatalf("UpsertADR 3: %v", err)
	}
	adrOther, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "beta",
		Scope:      contracts.ADRScopeService,
		RepoName:   "beta/other",
		SourcePath: "docs/adr/0099.md",
		TicketKey:  "SDD-55",
		Title:      "ADR-Other Project",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-Other\n",
		AffectsC4:  []string{"c3:acme/payments:api"},
	})
	if err != nil {
		t.Fatalf("UpsertADR other: %v", err)
	}

	resp, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		TaskID:    task.ID,
		ProjectID: "acme",
		RepoName:  "acme/payments",
		SpecSlug:  "payments-contract",
		C4Ref:     "c3:acme/payments:api",
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}

	gotIDs := make(map[string]bool, len(resp.ADRs))
	for _, a := range resp.ADRs {
		gotIDs[a.ID] = true
	}
	for _, want := range []string{adr1.ID, adr2.ID, adr3.ID} {
		if !gotIDs[want] {
			t.Fatalf("expected ADR %s in pack response, got %+v", want, resp.ADRs)
		}
	}
	if gotIDs[adrOther.ID] {
		t.Fatalf("ADR from project beta leaked into project acme context pack: %+v", resp.ADRs)
	}
}
