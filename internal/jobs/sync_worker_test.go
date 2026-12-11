package jobs

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/riverqueue/river"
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
