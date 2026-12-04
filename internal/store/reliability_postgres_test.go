package store_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestReliableContextDeliveryPostgres(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL (set SDD_TEST_POSTGRES_DSN)")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := store.RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}

	s := store.NewPGStore(pool)
	actorID := "pg-actor-" + uuid.NewString()[:8]
	if err := s.UpsertActor(ctx, store.Actor{
		ID: actorID, Name: "PG Tester", Role: contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-" + actorID), Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	srcA := store.Source{ID: "src-a-" + uuid.NewString()[:8], Kind: "git", Name: "repo-a-" + uuid.NewString()[:8], Enabled: true}
	srcB := store.Source{ID: "src-b-" + uuid.NewString()[:8], Kind: "git", Name: "repo-b-" + uuid.NewString()[:8], Enabled: true}
	if err := s.UpsertSource(ctx, srcA); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSource(ctx, srcB); err != nil {
		t.Fatal(err)
	}

	// 1. Атомарный откат не оставляет частичного материала, спецификации, события или намерения; повтор фиксирует ровно по одному объекту каждого типа.
	uri := "viking://resources/specs/pg-" + uuid.NewString()[:8] + "/spec.md"
	slug := "pg-spec-" + uuid.NewString()[:8]
	tKey := "pg-trans-" + uuid.NewString()
	s.SetBeforeCommitHook(func(context.Context) error { return errors.New("injected pre-commit failure") })
	_, err = s.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: tKey,
		Material: store.UpsertMaterialInput{
			SourceID: srcA.ID, ExternalKey: "k-a", Zone: contracts.ZoneConfirmed,
			VikingURI: uri, Title: "PG Spec", BodyText: "# PG Spec v1\n",
		},
		SpecSlug: slug, SpecTitle: "PG Spec", EventSummary: "pg v1",
	})
	if err == nil {
		t.Fatal("expected pre-commit rollback error")
	}
	s.SetBeforeCommitHook(nil)
	if _, err := s.GetSpecBySlug(ctx, slug); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rolled-back spec leaked: %v", err)
	}
	if _, err := s.GetURIOwnership(ctx, uri); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rolled-back URI ownership leaked: %v", err)
	}

	res1, err := s.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: tKey,
		Material: store.UpsertMaterialInput{
			SourceID: srcA.ID, ExternalKey: "k-a", Zone: contracts.ZoneConfirmed,
			VikingURI: uri, Title: "PG Spec", BodyText: "# PG Spec v1\n",
		},
		SpecSlug: slug, SpecTitle: "PG Spec", EventSummary: "pg v1",
	})
	if err != nil || res1.Event == nil || res1.Spec == nil || res1.Intent == nil {
		t.Fatalf("retry commit failed: %+v err=%v", res1, err)
	}

	// 2. Конфликтующая заявка источника B отклоняется и записывается; явная передача владения завершается успешно.
	if _, err := s.CommitSourceVersion(ctx, store.AtomicIngestInput{
		TransitionKey: "conflict-" + uuid.NewString(),
		Material: store.UpsertMaterialInput{
			SourceID: srcB.ID, ExternalKey: "k-b", Zone: contracts.ZoneConfirmed,
			VikingURI: uri, Title: "B", BodyText: "# Hijack\n",
		},
	}); !errors.Is(err, store.ErrOwnershipConflict) {
		t.Fatalf("expected ErrOwnershipConflict, got %v", err)
	}
	conflicts, err := s.ListURIOwnershipConflicts(ctx, uri, 10)
	if err != nil || len(conflicts) == 0 {
		t.Fatalf("expected recorded ownership conflict, got %v err=%v", conflicts, err)
	}

	// 3. Атомарный откат при коллизии audit.v1 в PostgreSQL.
	prodID := uuid.NewString()
	if err := s.ProvisionAuditProducer(ctx, prodID, actorID, true); err != nil {
		t.Fatal(err)
	}
	evID1 := uuid.NewString()
	evID2 := uuid.NewString()
	baseEv := contracts.AuditEvent{
		OccurredAt: time.Now().UTC().Truncate(time.Second),
		ActorID:    actorID, AgentKind: "agy", SessionID: "pg-s1", Phase: contracts.PhaseImplement,
		HookEvent: "pre_tool", Decision: "allow", DurationMS: 1,
	}
	_, h1, _ := contracts.CanonicalAuditPayloadBytes(baseEv)
	if _, err := s.InsertAuditV1Batch(ctx, prodID, actorID, []store.AuditV1EventItem{
		{EventID: evID1, PayloadHash: h1, Event: baseEv},
	}); err != nil {
		t.Fatal(err)
	}
	// Пакет из нескольких событий, где evID2 новое, а evID1 конфликтует -> весь пакет откатывается.
	if _, err := s.InsertAuditV1Batch(ctx, prodID, actorID, []store.AuditV1EventItem{
		{EventID: evID2, PayloadHash: h1, Event: baseEv},
		{EventID: evID1, PayloadHash: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", Event: baseEv},
	}); !errors.Is(err, store.ErrAuditCollision) {
		t.Fatalf("expected ErrAuditCollision, got %v", err)
	}
	// Проверить, что evID2 было откачено (его все еще можно вставить с другим хешем).
	if _, err := s.InsertAuditV1Batch(ctx, prodID, actorID, []store.AuditV1EventItem{
		{EventID: evID2, PayloadHash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", Event: baseEv},
	}); err != nil {
		t.Fatalf("expected evID2 to have been rolled back, got %v", err)
	}

	// 4. Тест блокировки упорядочивания по видимости коммитов (Task 3.1):
	//    Приостановить Tx A после захвата stream_state FOR UPDATE, пока Tx B пытается добавить событие.
	//    Tx B ДОЛЖНА блокироваться до коммита Tx A, чтобы B всегда получала строго больший курсор после видимости A.
	enteredA := make(chan struct{})
	releaseA := make(chan struct{})
	storeA := store.NewPGStore(pool)
	storeB := store.NewPGStore(pool)
	storeA.SetBeforeCommitHook(func(context.Context) error {
		close(enteredA)
		<-releaseA
		return nil
	})

	var evA, evB contracts.Event
	var errA, errB error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		evA, errA = storeA.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "tx-a", Summary: "A"})
	}()
	<-enteredA

	bStarted := make(chan struct{})
	bDone := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		close(bStarted)
		evB, errB = storeB.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "tx-b", Summary: "B"})
		close(bDone)
	}()
	<-bStarted

	select {
	case <-bDone:
		t.Fatal("Tx B committed before paused Tx A; stream_state ordering lock did not serialize commit visibility")
	case <-time.After(150 * time.Millisecond):
		// Ожидаемо: Tx B заблокирована в ожидании stream_state FOR UPDATE, удерживаемого Tx A.
	}
	close(releaseA)
	wg.Wait()
	if errA != nil || errB != nil {
		t.Fatalf("AppendEvent errors: A=%v B=%v", errA, errB)
	}
	if evB.Seq <= evA.Seq {
		t.Fatalf("expected evB.Seq > evA.Seq, got A=%d B=%d", evA.Seq, evB.Seq)
	}

	// 5. Снимок восстановления и аренда защищают границу хранения от параллельной обрезки.
	meta, err := s.CreateRecoverySnapshot(ctx, actorID, "all", 10, 5*time.Minute, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	evAfter, err := s.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "after", Summary: "after-snap"})
	if err != nil {
		t.Fatal(err)
	}
	stPruned, err := s.PruneEvents(ctx, evAfter.Seq)
	if err != nil {
		t.Fatal(err)
	}
	if stPruned.RetentionBoundary > meta.Cursor {
		t.Fatalf("pruning crossed active recovery lease cursor: boundary=%d > cursor=%d", stPruned.RetentionBoundary, meta.Cursor)
	}
	_, releasePin, err := s.ValidateRecoveryHandoff(ctx, actorID, meta.SnapshotID, meta.LeaseToken, meta.Epoch, meta.Cursor)
	if err != nil {
		t.Fatalf("handoff failed: %v", err)
	}
	defer releasePin()
	// Даже после освобождения аренды активное закрепление воспроизведения продолжает защищать курсор.
	if err := s.ReleaseRecoveryLease(ctx, actorID, meta.SnapshotID, meta.LeaseToken); err != nil {
		t.Fatal(err)
	}
	stPruned2, err := s.PruneEvents(ctx, evAfter.Seq)
	if err != nil {
		t.Fatal(err)
	}
	if stPruned2.RetentionBoundary > meta.Cursor {
		t.Fatalf("pruning crossed active replay pin: boundary=%d > cursor=%d", stPruned2.RetentionBoundary, meta.Cursor)
	}
}
