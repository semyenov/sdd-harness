package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/riverqueue/river"
)

const (
	defaultWatchdogInterval = 30 * time.Second
	defaultBackupInterval   = 24 * time.Hour
)

// WatchdogPeriodicArgs schedules a deduplicated OpenViking watchdog tick across replicas.
type WatchdogPeriodicArgs struct{}

func (WatchdogPeriodicArgs) Kind() string { return "openviking_watchdog_tick" }

// InsertOpts enforces River uniqueness so multiple ctx-serve replicas do not run overlapping ticks.
func (WatchdogPeriodicArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 1,
		UniqueOpts: river.UniqueOpts{
			ByPeriod: defaultWatchdogInterval,
		},
	}
}

// WatchdogPeriodicWorker executes a single OpenViking watchdog cycle inside a River job.
type WatchdogPeriodicWorker struct {
	river.WorkerDefaults[WatchdogPeriodicArgs]
	Run func(ctx context.Context) error
}

func (w *WatchdogPeriodicWorker) Work(ctx context.Context, _ *river.Job[WatchdogPeriodicArgs]) error {
	if w == nil || w.Run == nil {
		return errors.New("watchdog periodic runner not configured")
	}
	return w.Run(ctx)
}

// NewWatchdogPeriodicJob builds a River periodic job for multi-replica OpenViking watchdog ticks.
func NewWatchdogPeriodicJob(interval time.Duration) *river.PeriodicJob {
	if interval <= 0 {
		interval = defaultWatchdogInterval
	}
	return river.NewPeriodicJob(
		river.PeriodicInterval(interval),
		func() (river.JobArgs, *river.InsertOpts) {
			return WatchdogPeriodicArgs{}, nil
		},
		&river.PeriodicJobOpts{RunOnStart: false},
	)
}

// BackupPeriodicArgs schedules a deduplicated PostgreSQL backup tick across replicas.
type BackupPeriodicArgs struct{}

func (BackupPeriodicArgs) Kind() string { return "postgres_backup_tick" }

// InsertOpts enforces River uniqueness so multiple ctx-serve replicas do not run duplicate backups.
func (BackupPeriodicArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 2,
		UniqueOpts: river.UniqueOpts{
			ByPeriod: 5 * time.Minute,
		},
	}
}

// BackupPeriodicWorker executes a scheduled PostgreSQL backup inside a River job.
type BackupPeriodicWorker struct {
	river.WorkerDefaults[BackupPeriodicArgs]
	Run func(ctx context.Context) error
}

func (w *BackupPeriodicWorker) Work(ctx context.Context, _ *river.Job[BackupPeriodicArgs]) error {
	if w == nil || w.Run == nil {
		return errors.New("backup periodic runner not configured")
	}
	return w.Run(ctx)
}

// NewBackupPeriodicJob builds a River periodic job for multi-replica PostgreSQL backups.
func NewBackupPeriodicJob(interval time.Duration) *river.PeriodicJob {
	if interval <= 0 {
		interval = defaultBackupInterval
	}
	return river.NewPeriodicJob(
		river.PeriodicInterval(interval),
		func() (river.JobArgs, *river.InsertOpts) {
			return BackupPeriodicArgs{}, nil
		},
		&river.PeriodicJobOpts{RunOnStart: false},
	)
}
