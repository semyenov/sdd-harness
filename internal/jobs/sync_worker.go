// Package jobs реализует уникальные воркеры синхронизации на базе River и PostgreSQL для Git и Confluence DC.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/confluence"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// SyncSourceArgs ставит в очередь дедуплицированный запуск синхронизации для одного именованного источника.
type SyncSourceArgs struct {
	SourceName string `json:"source_name" river:"unique"`
}

func (SyncSourceArgs) Kind() string { return "source_sync" }

// InsertOpts задает уникальность River, чтобы параллельные синхронизации одного источника схлопывались.
func (SyncSourceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs:   true,
			ByPeriod: 30 * time.Second,
		},
	}
}

// SyncAllArgs распределяет задачи синхронизации по всем включенным источникам по расписанию.
type SyncAllArgs struct{}

func (SyncAllArgs) Kind() string { return "source_sync_all" }

// ReconcilePublicationsArgs повторяет ожидающие намерения и периодически согласует авторитетные проекции.
type ReconcilePublicationsArgs struct{}

func (ReconcilePublicationsArgs) Kind() string { return "publication_reconcile" }

func (ReconcilePublicationsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{
			ByPeriod: 30 * time.Second,
		},
	}
}

// ReconcilePublicationsWorker выполняет итоговую сходимость для принадлежащих проекций OpenViking.
type ReconcilePublicationsWorker struct {
	river.WorkerDefaults[ReconcilePublicationsArgs]
	Repo    store.Repository
	OV      openviking.Publisher
	Scanner *security.Scanner
}

func (w *ReconcilePublicationsWorker) Work(ctx context.Context, _ *river.Job[ReconcilePublicationsArgs]) error {
	if _, err := ReconcileAuthoritativeProjections(ctx, w.Repo, w.OV, w.Scanner); err != nil {
		return errors.New("publication reconciliation failed")
	}
	return nil
}

// SyncSourceWorker выполняет задачи синхронизации Git и Confluence Data Center.
type SyncSourceWorker struct {
	river.WorkerDefaults[SyncSourceArgs]
	Repo    store.Repository
	OV      openviking.Publisher
	Scanner *security.Scanner
}

func (w *SyncSourceWorker) Work(ctx context.Context, job *river.Job[SyncSourceArgs]) error {
	if err := RunSourceSyncByName(ctx, w.Repo, w.OV, w.Scanner, job.Args.SourceName); err != nil {
		return errors.New("source sync failed")
	}
	return nil
}

// SyncAllWorker ставит в очередь дедуплицированные SyncSourceArgs для каждого включенного источника.
type SyncAllWorker struct {
	river.WorkerDefaults[SyncAllArgs]
	Repo store.Repository
}

func (w *SyncAllWorker) Work(ctx context.Context, _ *river.Job[SyncAllArgs]) error {
	client := river.ClientFromContext[pgx.Tx](ctx)
	return w.fanout(ctx, func(ctx context.Context, args SyncSourceArgs) error {
		_, err := client.Insert(ctx, args, nil)
		return err
	})
}

func (w *SyncAllWorker) fanout(ctx context.Context, enqueue func(context.Context, SyncSourceArgs) error) error {
	sources, err := w.Repo.ListSources(ctx)
	if err != nil {
		return errors.New("list sources failed")
	}
	var enqueueErrors []error
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		if err := enqueue(ctx, SyncSourceArgs{SourceName: src.Name}); err != nil {
			enqueueErrors = append(enqueueErrors, fmt.Errorf("enqueue sync for source %q failed", src.Name))
		}
	}
	return errors.Join(enqueueErrors...)
}

// RunSourceSyncByName напрямую запускает синхронизацию одного источника (используется воркером River и тестами).
func RunSourceSyncByName(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	sourceName string,
) error {
	src, err := repo.GetSourceByName(ctx, sourceName)
	if err != nil {
		return err
	}
	rawCfg, err := json.Marshal(src.Config)
	if err != nil {
		return err
	}
	switch src.Kind {
	case "git":
		var cfg gitsource.Config
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			return err
		}
		if cfg.RepoName == "" {
			cfg.RepoName = src.Name
		}
		_, err = gitsource.Sync(ctx, repo, ov, scanner, src.ID, cfg)
		return err
	case "confluence_dc":
		var cfg confluence.Config
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			return err
		}
		_, err = confluence.Sync(ctx, repo, ov, scanner, src.ID, cfg)
		return err
	default:
		return fmt.Errorf("unsupported source kind %q", src.Kind)
	}
}

// NewRiverClient настраивает River поверх PostgreSQL 17 с периодической синхронизацией каждые 2 минуты.
func NewRiverClient(pool *pgxpool.Pool, repo store.Repository, ov openviking.Publisher, scanner *security.Scanner, syncInterval time.Duration) (*river.Client[pgx.Tx], error) {
	if syncInterval <= 0 {
		syncInterval = 2 * time.Minute
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &SyncSourceWorker{Repo: repo, OV: ov, Scanner: scanner})
	river.AddWorker(workers, &SyncAllWorker{Repo: repo})
	river.AddWorker(workers, &ReconcilePublicationsWorker{Repo: repo, OV: ov, Scanner: scanner})

	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 4},
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(syncInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return SyncAllArgs{}, nil
				},
				&river.PeriodicJobOpts{RunOnStart: false},
			),
			river.NewPeriodicJob(
				river.PeriodicInterval(syncInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return ReconcilePublicationsArgs{}, nil
				},
				&river.PeriodicJobOpts{RunOnStart: false},
			),
		},
	})
}
