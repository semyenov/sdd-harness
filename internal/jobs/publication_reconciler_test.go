package jobs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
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
	scanner, err := security.NewScanner()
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

	// Полный sweep согласования возвращает удаленную проекцию к авторитетной версии B.
	if _, err := ReconcileAuthoritativeProjectionsWithOptions(ctx, repo, ov, scanner, ReconcileOptions{FullSweep: true}); err != nil {
		t.Fatal(err)
	}
	if ov.get(uri) != "# Version B\n" {
		t.Fatalf("expected eventual convergence back to B, got %q", ov.get(uri))
	}
}

func TestPublicationReconcilerFailClosedSecretScan(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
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

type fullFakeOV struct {
	faultPublisher
	rmFail     bool
	rmCalls    []string
	waitCalls  int
	waitErrors int
}

func (f *fullFakeOV) Rm(_ context.Context, uri string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rmCalls = append(f.rmCalls, uri)
	if f.rmFail {
		return errors.New("connection refused")
	}
	delete(f.stored, uri)
	return nil
}

func (f *fullFakeOV) WaitProcessed(_ context.Context) (*openviking.WaitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitCalls++
	return &openviking.WaitResult{ErrorCount: f.waitErrors}, nil
}

func TestRevokeMaterialDeletesFromOpenVikingAndConvergesAfterOutage(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ov := &fullFakeOV{}

	activeURI := "viking://resources/git/repo/docs/keep.md"
	revokedURI := "viking://resources/git/repo/docs/drop.md"

	_, err = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:keep:1",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/keep.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   activeURI,
			Title:       "Keep Doc",
			BodyText:    "# Keep Doc\n\nStill active.",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	dropRes, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:drop:1",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/drop.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   revokedURI,
			Title:       "Drop Doc",
			BodyText:    "# Drop Doc\n\nWill be revoked.",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Первичная публикация обоих документов.
	if _, err := ReconcileAuthoritativeProjections(ctx, repo, ov, scanner); err != nil {
		t.Fatalf("initial reconcile: %v", err)
	}
	if ov.get(revokedURI) == "" || ov.waitCalls == 0 {
		t.Fatalf("expected published doc and wait_processed call")
	}

	// 1. Отзыв при недоступном OpenViking: Postgres фиксирует revoked, intent переходит в degraded.
	ov.rmFail = true
	if err := repo.RevokeMaterial(ctx, dropRes.Material.ID); err != nil {
		t.Fatalf("RevokeMaterial: %v", err)
	}
	matAfter, err := repo.GetMaterial(ctx, dropRes.Material.ID)
	if err != nil || matAfter.Exposure != contracts.ExposureRevoked {
		t.Fatalf("expected material revoked immediately in store: %+v err=%v", matAfter, err)
	}
	sumFail, err := ReconcilePendingPublications(ctx, repo, ov, scanner, 20)
	if err == nil || sumFail.Degraded != 1 {
		t.Fatalf("expected degraded delete intent during outage: sum=%+v err=%v", sumFail, err)
	}
	ownFail, _ := repo.GetURIOwnership(ctx, revokedURI)
	if ownFail.PublicationStatus != store.PublicationDegraded {
		t.Fatalf("expected ownership degraded during outage, got %s", ownFail.PublicationStatus)
	}

	// 2. После восстановления OpenViking сверка удаляет ресурс, пересобирает обзор и вызывает WaitProcessed.
	ov.rmFail = false
	ov.waitErrors = 1 // ErrorCount > 0 не должен откатывать состояние
	sumOK, err := ReconcileAuthoritativeProjections(ctx, repo, ov, scanner)
	if err != nil {
		t.Fatalf("reconcile after recovery: %v", err)
	}
	if sumOK.Deleted < 1 {
		t.Fatalf("expected Deleted >= 1, got %+v", sumOK)
	}
	if ov.get(revokedURI) != "" {
		t.Fatalf("expected revoked URI deleted from OpenViking, got %q", ov.get(revokedURI))
	}
	ownOK, _ := repo.GetURIOwnership(ctx, revokedURI)
	if ownOK.PublicationStatus != store.PublicationDeleted {
		t.Fatalf("expected ownership deleted after recovery, got %s", ownOK.PublicationStatus)
	}
	overview := ov.get("viking://resources/git/repo/docs/.overview.md")
	if strings.Contains(overview, "Drop Doc") || !strings.Contains(overview, "Keep Doc") {
		t.Fatalf("expected directory overview rebuilt without revoked doc, got:\n%s", overview)
	}
}

func TestReconcileAuthoritativeProjectionsIncrementalAndFullSweep(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ov := &faultPublisher{}

	uri := "viking://resources/git/repo/docs/inc.md"
	_, err = repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "git:src1:inc:1",
		Material: store.UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo:docs/inc.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Inc Doc",
			BodyText:    "# Inc v1\n",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Первичный проход подтверждает pending-намерение.
	sum1, err := ReconcileAuthoritativeProjections(ctx, repo, ov, scanner)
	if err != nil {
		t.Fatalf("first reconcile: %v", err)
	}
	if sum1.Skipped != 1 {
		t.Fatalf("expected 1 skipped after pending confirmation, got %+v", sum1)
	}
	putsAfterFirst := ov.putCalls

	// Повторный инкрементальный проход не должен делать лишних PutResource для уже подтвержденного URI.
	sum2, err := ReconcileAuthoritativeProjections(ctx, repo, ov, scanner)
	if err != nil {
		t.Fatalf("second incremental reconcile: %v", err)
	}
	if sum2.Skipped != 1 || sum2.Attempted != 0 || ov.putCalls != putsAfterFirst {
		t.Fatalf("expected incremental skip without PutResource: sum=%+v putCalls=%d (was %d)", sum2, ov.putCalls, putsAfterFirst)
	}

	// Полный sweep должен перепубликовать подтвержденный URI.
	sumFull, err := ReconcileAuthoritativeProjectionsWithOptions(ctx, repo, ov, scanner, ReconcileOptions{FullSweep: true})
	if err != nil {
		t.Fatalf("full sweep reconcile: %v", err)
	}
	if sumFull.Confirmed != 1 || sumFull.Skipped != 0 || ov.putCalls <= putsAfterFirst {
		t.Fatalf("expected full sweep to republish: sum=%+v putCalls=%d (was %d)", sumFull, ov.putCalls, putsAfterFirst)
	}
}
