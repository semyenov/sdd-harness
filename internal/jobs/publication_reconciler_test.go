package jobs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type faultPublisher struct {
	mu       sync.Mutex
	failErr  error
	stored   map[string]string
	putCalls int
}

func (p *faultPublisher) PutResource(_ context.Context, uri, _, markdown string, _ map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.putCalls++
	if p.failErr != nil {
		return p.failErr
	}
	if p.stored == nil {
		p.stored = make(map[string]string)
	}
	p.stored[uri] = markdown
	return nil
}

func (p *faultPublisher) DeleteResource(_ context.Context, uri string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.stored, uri)
	return nil
}

func (p *faultPublisher) Health(context.Context) error { return nil }

func (p *faultPublisher) get(uri string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stored[uri]
}

func TestPublicationRecoveryUnchangedVersionAndDelayedOldWriteConvergence(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ov := &faultPublisher{failErr: context.DeadlineExceeded}

	// 1. Зафиксировать версию A во время таймаута OpenViking (неизвестный исход).
	uri := "viking://resources/git/repo/docs/arch.md"
	resA, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:doc:vA",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/arch.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Arch",
			BodyText:    "# Version A\n",
		},
		EventSummary: "vA",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReconcilePendingPublications(ctx, repo, ov, scanner, 10); err == nil {
		t.Fatal("expected timeout error during initial publication")
	}
	own, err := repo.GetURIOwnership(ctx, uri)
	if err != nil || own.PublicationStatus != store.PublicationDegraded {
		t.Fatalf("expected degraded status on unknown outcome, got %+v err=%v", own, err)
	}

	// 2. Повтор того же неизмененного ключа перехода должен дедуплицироваться (без дубликата события/версии),
	//    а после восстановления OpenViking согласование завершает публикацию.
	resADup, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:doc:vA",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/arch.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Arch",
			BodyText:    "# Version A\n",
		},
		EventSummary: "vA",
	})
	if err != nil || !resADup.Deduplicated {
		t.Fatalf("expected deduplicated unchanged version, got %+v err=%v", resADup, err)
	}
	evs, _ := repo.ListEventsSince(ctx, 0, 50)
	if len(evs) != 1 || resA.Event.Seq != evs[0].Seq {
		t.Fatalf("expected exactly 1 logical event, got %d", len(evs))
	}

	ov.failErr = nil
	sum, err := ReconcilePendingPublications(ctx, repo, ov, scanner, 10)
	if err != nil || sum.Confirmed != 1 {
		t.Fatalf("expected recovery confirmation, got %+v err=%v", sum, err)
	}
	if ov.get(uri) != "# Version A\n" {
		t.Fatalf("unexpected remote body after recovery: %q", ov.get(uri))
	}

	// 3. Зафиксировать авторитетную версию B и опубликовать ее; затем смоделировать запоздалую старую запись A.
	_, err = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:doc:vB",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/arch.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Arch",
			BodyText:    "# Version B\n",
		},
		EventSummary: "vB",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReconcilePendingPublications(ctx, repo, ov, scanner, 10); err != nil {
		t.Fatal(err)
	}
	if ov.get(uri) != "# Version B\n" {
		t.Fatalf("expected B published, got %q", ov.get(uri))
	}

	// Запоздалая старая запись A временно перезаписывает удаленную проекцию (строгий удаленный fencing не заявлен).
	_ = ov.PutResource(ctx, uri, "Arch", "# Version A\n", nil)
	if ov.get(uri) != "# Version A\n" {
		t.Fatalf("expected simulated delayed write A")
	}

	// Периодическое согласование возвращает удаленную проекцию к авторитетной версии B.
	if _, err := ReconcileAuthoritativeProjections(ctx, repo, ov, scanner); err != nil {
		t.Fatal(err)
	}
	if ov.get(uri) != "# Version B\n" {
		t.Fatalf("expected eventual convergence back to B, got %q", ov.get(uri))
	}
}

func TestPublicationReconcilerFailClosedSecretScan(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ov := &faultPublisher{}

	secretBody := "token = ghp_1234567890abcdef1234567890abcdef1234"
	uri := "viking://resources/git/repo/docs/leak.md"
	_, err = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:leak:1",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/leak.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Leak",
			BodyText:    secretBody,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Отсутствующий (nil) сканер должен завершаться отказом (fail-closed).
	sum, err := ReconcilePendingPublications(ctx, repo, ov, nil, 10)
	if err == nil || sum.Blocked != 1 || ov.get(uri) != "" {
		t.Fatalf("nil scanner must block publication fail-closed: sum=%+v err=%v", sum, err)
	}

	// Реальный сканер обнаруживает секрет, блокирует публикацию и не допускает утечки секрета в очищенный статус ошибки.
	sum, err = ReconcilePendingPublications(ctx, repo, ov, scanner, 10)
	if err == nil || sum.Blocked != 1 || ov.get(uri) != "" {
		t.Fatalf("secret must block publication fail-closed: sum=%+v err=%v", sum, err)
	}
	own, _ := repo.GetURIOwnership(ctx, uri)
	if strings.Contains(own.LastError, "ghp_") || strings.Contains(err.Error(), "ghp_") {
		t.Fatalf("secret leaked into sanitized error status: own=%q err=%v", own.LastError, err)
	}

	// Проверить, что обертывание ошибок fanout в SyncAllWorker остается очищенным.
	w := &SyncAllWorker{Repo: repo}
	_ = repo.UpsertSource(ctx, store.Source{Name: "s1", Kind: "git", Enabled: true})
	_ = repo.UpsertSource(ctx, store.Source{Name: "s2", Kind: "git", Enabled: true})
	err = w.fanout(ctx, func(_ context.Context, args SyncSourceArgs) error {
		if args.SourceName == "s2" {
			return errors.New("raw_pat_secret_xyz")
		}
		return nil
	})
	if err == nil || strings.Contains(err.Error(), "raw_pat_secret_xyz") {
		t.Fatalf("expected sanitized fanout error, got %v", err)
	}
}
