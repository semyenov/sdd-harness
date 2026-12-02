package contextpack_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeSemanticOV struct {
	hits []openviking.SemanticHit
	err  error
}

func (f fakeSemanticOV) Health(context.Context) error { return nil }
func (f fakeSemanticOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}
func (f fakeSemanticOV) Find(context.Context, string, int) ([]openviking.SemanticHit, error) {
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
			{URI: "viking://resources/git/analytics/RISKINT-168.md", Score: 0.75}, // duplicate of FTS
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
	if len(pack.Materials) != 4 {
		t.Fatalf("expected 4 deduplicated materials, got %d: %+v", len(pack.Materials), pack.Materials)
	}
	if pack.Materials[0].Reason != "pinned" || pack.Materials[1].Reason != "team_decision" || pack.Materials[2].Reason != "fts" || pack.Materials[3].Reason != "semantic" {
		t.Fatalf("unexpected priority ordering: %+v", []string{
			pack.Materials[0].Reason, pack.Materials[1].Reason, pack.Materials[2].Reason, pack.Materials[3].Reason,
		})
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

	ov := fakeSemanticOV{err: errors.New("openviking unavailable")}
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
}
