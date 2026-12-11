package sources

import (
	"context"
	"errors"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type spyBatchPublisher struct {
	rootURI string
	items   []openviking.BatchResource
	err     error
	calls   int
}

func (*spyBatchPublisher) Health(context.Context) error { return nil }

func (p *spyBatchPublisher) PutResource(context.Context, string, string, string, map[string]any) error {
	return errors.New("unexpected PutResource call on BatchPublisher")
}

func (p *spyBatchPublisher) BatchPutResources(_ context.Context, rootURI string, items []openviking.BatchResource) error {
	p.calls++
	p.rootURI = rootURI
	p.items = append([]openviking.BatchResource(nil), items...)
	return p.err
}

type spySequentialPublisher struct {
	uris   []string
	failAt int // 1-based index to fail; 0 means never fail
	err    error
}

func (*spySequentialPublisher) Health(context.Context) error { return nil }

func (p *spySequentialPublisher) PutResource(_ context.Context, uri, _, _ string, _ map[string]any) error {
	p.uris = append(p.uris, uri)
	if p.failAt > 0 && len(p.uris) == p.failAt {
		return p.err
	}
	return nil
}

type markCall struct {
	intentID string
	status   store.PublicationStatus
	reason   string
}

type spyIntentRepo struct {
	store.Repository
	calls []markCall
}

func (r *spyIntentRepo) MarkPublicationIntentResult(ctx context.Context, intentID string, status store.PublicationStatus, sanitizedErr string) error {
	r.calls = append(r.calls, markCall{
		intentID: intentID,
		status:   status,
		reason:   sanitizedErr,
	})
	if r.Repository != nil {
		return r.Repository.MarkPublicationIntentResult(ctx, intentID, status, sanitizedErr)
	}
	return nil
}

func seedPendingIntents(t *testing.T, repo *store.MemoryStore, count int) []PendingPublication {
	t.Helper()
	ctx := context.Background()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-pub", Name: "pub-fixture"}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	out := make([]PendingPublication, 0, count)
	for i := range count {
		uri := "viking://resources/git/demo/doc-" + string(rune('a'+i)) + ".md"
		key := "git:demo:doc-" + string(rune('a'+i)) + ".md"
		body := "# Doc " + string(rune('A'+i)) + "\n\nContent.\n"
		res, err := repo.CommitSourceVersion(ctx, store.AtomicIngestInput{
			TransitionKey: "tkey-" + key,
			Material: store.UpsertMaterialInput{
				SourceID:      "src-pub",
				ExternalKey:   key,
				Zone:          contracts.ZoneConfirmed,
				VikingURI:     uri,
				Title:         "Doc " + string(rune('A'+i)),
				BodyText:      body,
				SourceVersion: "v1",
			},
			EventKind:    contracts.EventContextUpdated,
			EventSummary: "updated",
		})
		if err != nil {
			t.Fatalf("CommitSourceVersion(%d): %v", i, err)
		}
		if res.Intent == nil {
			t.Fatalf("expected non-nil intent for item %d", i)
		}
		out = append(out, PendingPublication{
			IntentID: res.Intent.ID,
			Resource: openviking.BatchResource{
				URI:      uri,
				Title:    "Doc " + string(rune('A'+i)),
				Markdown: body,
				Meta:     map[string]any{"kind": "git"},
			},
		})
	}
	return out
}

func TestPublishPendingIntentsBatchSuccess(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	pending := seedPendingIntents(t, mem, 2)
	spyRepo := &spyIntentRepo{Repository: mem}
	pub := &spyBatchPublisher{}

	res, err := PublishPendingIntents(ctx, spyRepo, pub, pending)
	if err != nil {
		t.Fatalf("PublishPendingIntents: %v", err)
	}
	if !res.UsedBatch || res.PublishedCount != 2 {
		t.Fatalf("unexpected PublishResult: %+v", res)
	}
	if pub.calls != 1 || pub.rootURI != DefaultPublicationRootURI || len(pub.items) != 2 {
		t.Fatalf("unexpected batch call: calls=%d root=%q items=%d", pub.calls, pub.rootURI, len(pub.items))
	}
	if len(spyRepo.calls) != 2 {
		t.Fatalf("expected 2 MarkPublicationIntentResult calls, got %d", len(spyRepo.calls))
	}
	for i, c := range spyRepo.calls {
		if c.intentID != pending[i].IntentID || c.status != store.PublicationConfirmed || c.reason != "" {
			t.Fatalf("call[%d] = %+v, want confirmed for %s", i, c, pending[i].IntentID)
		}
	}
	remaining, err := mem.ListPendingPublicationIntents(ctx, 10)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 remaining pending intents, got %+v err=%v", remaining, err)
	}
}

func TestPublishPendingIntentsBatchFailureMarksDegraded(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	pending := seedPendingIntents(t, mem, 2)
	spyRepo := &spyIntentRepo{Repository: mem}
	boom := errors.New("openviking batch timeout")
	pub := &spyBatchPublisher{err: boom}

	res, err := PublishPendingIntents(ctx, spyRepo, pub, pending)
	if !errors.Is(err, boom) {
		t.Fatalf("expected error %v, got %v", boom, err)
	}
	if !res.UsedBatch || res.PublishedCount != 0 {
		t.Fatalf("unexpected PublishResult: %+v", res)
	}
	if len(spyRepo.calls) != 2 {
		t.Fatalf("expected both intents marked degraded, got %d calls", len(spyRepo.calls))
	}
	for i, c := range spyRepo.calls {
		if c.intentID != pending[i].IntentID || c.status != store.PublicationDegraded || c.reason != "remote publication failed (outcome unknown)" {
			t.Fatalf("call[%d] = %+v, want degraded with sanitized reason", i, c)
		}
	}
	remaining, err := mem.ListPendingPublicationIntents(ctx, 10)
	if err != nil || len(remaining) != 2 {
		t.Fatalf("expected 2 degraded intents in store for reconciler, got %+v err=%v", remaining, err)
	}
	for _, it := range remaining {
		if it.Status != store.PublicationDegraded {
			t.Fatalf("expected intent %s status=degraded, got %s", it.ID, it.Status)
		}
	}
}

func TestPublishPendingIntentsSequentialPartialFailure(t *testing.T) {
	ctx := context.Background()

	t.Run("partial failure preserves confirmed degraded pending boundaries", func(t *testing.T) {
		mem := store.NewMemoryStore()
		pending := seedPendingIntents(t, mem, 3)
		spyRepo := &spyIntentRepo{Repository: mem}
		boom := errors.New("put resource failed")
		pub := &spySequentialPublisher{failAt: 2, err: boom}

		res, err := PublishPendingIntents(ctx, spyRepo, pub, pending)
		if !errors.Is(err, boom) {
			t.Fatalf("expected error %v, got %v", boom, err)
		}
		if res.UsedBatch || res.PublishedCount != 1 {
			t.Fatalf("unexpected PublishResult: %+v", res)
		}
		if len(pub.uris) != 2 {
			t.Fatalf("expected exactly 2 PutResource attempts, got %v", pub.uris)
		}
		if len(spyRepo.calls) != 2 {
			t.Fatalf("expected 2 MarkPublicationIntentResult calls (confirmed + degraded), got %+v", spyRepo.calls)
		}
		if spyRepo.calls[0].intentID != pending[0].IntentID || spyRepo.calls[0].status != store.PublicationConfirmed {
			t.Fatalf("first intent call = %+v, want confirmed", spyRepo.calls[0])
		}
		if spyRepo.calls[1].intentID != pending[1].IntentID || spyRepo.calls[1].status != store.PublicationDegraded || spyRepo.calls[1].reason != "remote publication failed (outcome unknown)" {
			t.Fatalf("second intent call = %+v, want degraded", spyRepo.calls[1])
		}

		remaining, err := mem.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 2 {
			t.Fatalf("expected 2 remaining intents (2nd degraded, 3rd pending), got %+v err=%v", remaining, err)
		}
		statusByID := make(map[string]store.PublicationStatus, len(remaining))
		for _, it := range remaining {
			statusByID[it.ID] = it.Status
		}
		if statusByID[pending[1].IntentID] != store.PublicationDegraded {
			t.Fatalf("2nd intent status = %q, want degraded", statusByID[pending[1].IntentID])
		}
		if statusByID[pending[2].IntentID] != store.PublicationPending {
			t.Fatalf("3rd intent status = %q, want pending", statusByID[pending[2].IntentID])
		}
	})

	t.Run("full sequential success", func(t *testing.T) {
		mem := store.NewMemoryStore()
		pending := seedPendingIntents(t, mem, 2)
		spyRepo := &spyIntentRepo{Repository: mem}
		pub := &spySequentialPublisher{}

		res, err := PublishPendingIntents(ctx, spyRepo, pub, pending)
		if err != nil {
			t.Fatalf("PublishPendingIntents: %v", err)
		}
		if res.UsedBatch || res.PublishedCount != 2 {
			t.Fatalf("unexpected PublishResult: %+v", res)
		}
		remaining, err := mem.ListPendingPublicationIntents(ctx, 10)
		if err != nil || len(remaining) != 0 {
			t.Fatalf("expected 0 remaining intents, got %+v err=%v", remaining, err)
		}
	})
}

func TestPublishPendingIntentsNoOpOnNilOrEmpty(t *testing.T) {
	ctx := context.Background()
	spyRepo := &spyIntentRepo{}
	pub := &spyBatchPublisher{}

	res, err := PublishPendingIntents(ctx, spyRepo, nil, []PendingPublication{{IntentID: "intent-1"}})
	if err != nil || res.PublishedCount != 0 || res.UsedBatch {
		t.Fatalf("nil publisher: res=%+v err=%v", res, err)
	}
	res, err = PublishPendingIntents(ctx, spyRepo, pub, nil)
	if err != nil || res.PublishedCount != 0 || res.UsedBatch {
		t.Fatalf("empty pending: res=%+v err=%v", res, err)
	}
	if pub.calls != 0 || len(spyRepo.calls) != 0 {
		t.Fatalf("expected zero calls on no-op, got pub.calls=%d repo.calls=%d", pub.calls, len(spyRepo.calls))
	}
}
