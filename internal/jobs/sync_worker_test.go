package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/riverqueue/river"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type sourceListRepo struct {
	store.Repository
	sources []store.Source
}

func (r sourceListRepo) ListSources(context.Context) ([]store.Source, error) {
	return r.sources, nil
}

func TestSyncAllFanoutEnqueueFailure(t *testing.T) {
	firstFailure := errors.New("first enqueue failed")
	secondFailure := errors.New("second enqueue failed")
	tests := []struct {
		name     string
		failures map[string]error
	}{
		{name: "first enqueue fails", failures: map[string]error{"first": firstFailure}},
		{name: "partial fanout fails", failures: map[string]error{"second": secondFailure}},
		{name: "multiple failures", failures: map[string]error{"first": firstFailure, "second": secondFailure}},
		{name: "success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worker := SyncAllWorker{Repo: sourceListRepo{sources: []store.Source{
				{Name: "first", Enabled: true},
				{Name: "disabled", Enabled: false},
				{Name: "second", Enabled: true},
				{Name: "third", Enabled: true},
			}}}
			var attempted []string
			err := worker.fanout(context.Background(), func(_ context.Context, args SyncSourceArgs) error {
				attempted = append(attempted, args.SourceName)
				return tt.failures[args.SourceName]
			})
			if len(tt.failures) == 0 && err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			for source, failure := range tt.failures {
				if err == nil || strings.Contains(err.Error(), failure.Error()) {
					t.Errorf("expected sanitized failure for %q, got %v", source, err)
				}
				if err == nil || !strings.Contains(err.Error(), `"`+source+`"`) {
					t.Errorf("error does not identify source %q: %v", source, err)
				}
			}
			want := []string{"first", "second", "third"}
			if !reflect.DeepEqual(attempted, want) {
				t.Errorf("enqueue attempts = %v, want %v", attempted, want)
			}
		})
	}
}

var errSecretCredential = errors.New("secret credential")

type failingSourceRepo struct{ store.Repository }

func (failingSourceRepo) GetSourceByName(context.Context, string) (*store.Source, error) {
	return nil, errSecretCredential
}

func (failingSourceRepo) ListPendingPublicationIntents(context.Context, int) ([]store.PublicationIntent, error) {
	return nil, nil
}

func (failingSourceRepo) ListURIOwnership(context.Context) ([]store.URIOwnership, error) {
	return nil, errSecretCredential
}

func TestWorkerSanitizesError(t *testing.T) {
	w := SyncSourceWorker{Repo: failingSourceRepo{}}
	err := w.Work(context.Background(), &river.Job[SyncSourceArgs]{Args: SyncSourceArgs{SourceName: "example"}})
	if err == nil || strings.Contains(err.Error(), "secret credential") {
		t.Fatalf("unsafe error: %v", err)
	}
	if !errors.Is(err, errSecretCredential) {
		t.Fatalf("expected wrapped cause via errors.Is, got %v", err)
	}
}

func TestReconcilePublicationsWorkerWrapsError(t *testing.T) {
	w := ReconcilePublicationsWorker{Repo: failingSourceRepo{}}
	err := w.Work(context.Background(), &river.Job[ReconcilePublicationsArgs]{})
	if err == nil {
		t.Fatal("expected error from ReconcilePublicationsWorker.Work")
	}
	if !errors.Is(err, errSecretCredential) {
		t.Fatalf("expected wrapped cause via errors.Is, got %v", err)
	}
}

func TestSyncAllArgs_RiverUniqueOpts(t *testing.T) {
	var args river.JobArgsWithInsertOpts = SyncAllArgs{}
	opts := args.InsertOpts()
	if opts.UniqueOpts.ByPeriod <= 0 {
		t.Fatalf("expected positive UniqueOpts.ByPeriod for SyncAllArgs, got %+v", opts.UniqueOpts)
	}
	if opts.MaxAttempts <= 0 {
		t.Fatalf("expected positive MaxAttempts for SyncAllArgs, got %d", opts.MaxAttempts)
	}
}

type failingBatchOV struct {
	err error
}

func (*failingBatchOV) Health(context.Context) error { return nil }
func (*failingBatchOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return errors.New("unexpected sequential PutResource")
}
func (f *failingBatchOV) BatchPutResources(context.Context, string, []openviking.BatchResource) error {
	return f.err
}

type healthySequentialOV struct {
	uris []string
}

func (*healthySequentialOV) Health(context.Context) error { return nil }
func (h *healthySequentialOV) PutResource(_ context.Context, uri, _, _ string, _ map[string]any) error {
	h.uris = append(h.uris, uri)
	return nil
}

func TestSyncBatchFailureReconcilesLater(t *testing.T) {
	ctx := context.Background()
	var page2Attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("start") {
		case "0":
			fmt.Fprint(w, `{
				"results":[{"id":"1","title":"Page One","space":{"key":"TEAM"},"version":{"number":1},"body":{"view":{"value":"<p>One</p>"}}}],
				"start":0,"limit":1,"size":1,
				"_links":{"next":"/rest/api/content?spaceKey=TEAM&type=page&start=1&limit=1&expand=body.view,body.storage,version,space"}
			}`)
		case "1":
			if page2Attempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				http.Error(w, "rate limited", http.StatusTooManyRequests)
				return
			}
			fmt.Fprint(w, `{
				"results":[{"id":"2","title":"Page Two","space":{"key":"TEAM"},"version":{"number":1},"body":{"view":{"value":"<p>Two</p>"}}}],
				"start":1,"limit":1,"size":1,
				"_links":{}
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{
		ID:      "src-conf-jobs",
		Name:    "wiki-jobs",
		Kind:    "confluence_dc",
		Enabled: true,
		Config: map[string]any{
			"base_url":              srv.URL,
			"auth_mode":             "pat",
			"pat":                   "test-token",
			"space_keys":            []string{"TEAM"},
			"page_size":             1,
			"max_retries":           2,
			"retry_base_backoff_ms": 1,
			"retry_max_backoff_ms":  10,
		},
	}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	// First run: Confluence pagination + 429 retry succeed, but OpenViking batch publish fails -> degraded intents.
	err = RunSourceSyncByName(ctx, repo, &failingBatchOV{err: errors.New("ov batch unavailable")}, scanner, "wiki-jobs")
	if err == nil || !strings.Contains(err.Error(), "ov batch unavailable") {
		t.Fatalf("expected batch failure from RunSourceSyncByName, got %v", err)
	}
	if page2Attempts.Load() != 2 {
		t.Fatalf("expected page 2 to retry after 429, got %d attempts", page2Attempts.Load())
	}
	pending, err := repo.ListPendingPublicationIntents(ctx, 10)
	if err != nil || len(pending) != 2 {
		t.Fatalf("expected 2 degraded intents queued for reconciler, got %+v err=%v", pending, err)
	}
	for _, it := range pending {
		if it.Status != store.PublicationDegraded {
			t.Fatalf("expected intent %s degraded, got %s", it.ID, it.Status)
		}
	}

	// Second step: ReconcilePendingPublications recovers both degraded intents once OpenViking is healthy.
	healthyOV := &healthySequentialOV{}
	recSummary, err := ReconcilePendingPublications(ctx, repo, healthyOV, scanner, 10)
	if err != nil {
		t.Fatalf("ReconcilePendingPublications: %v", err)
	}
	if recSummary.Confirmed != 2 || recSummary.Degraded != 0 {
		t.Fatalf("unexpected reconcile summary: %+v", recSummary)
	}
	if len(healthyOV.uris) != 2 {
		t.Fatalf("expected 2 URIs republished by reconciler, got %v", healthyOV.uris)
	}
	after, err := repo.ListPendingPublicationIntents(ctx, 10)
	if err != nil || len(after) != 0 {
		t.Fatalf("expected 0 remaining intents after reconcile, got %+v err=%v", after, err)
	}
}
