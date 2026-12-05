package contextpack_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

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
