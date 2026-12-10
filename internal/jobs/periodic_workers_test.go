package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
)

func TestPeriodicArgsImplementRiverJobArgs(t *testing.T) {
	var watchdogArgs river.JobArgs = WatchdogPeriodicArgs{}
	if watchdogArgs.Kind() != "openviking_watchdog_tick" {
		t.Fatalf("unexpected watchdog kind: %q", watchdogArgs.Kind())
	}
	if opts := (WatchdogPeriodicArgs{}).InsertOpts(); opts.UniqueOpts.ByPeriod <= 0 {
		t.Fatalf("expected positive UniqueOpts.ByPeriod for watchdog, got %v", opts.UniqueOpts.ByPeriod)
	}

	var backupArgs river.JobArgs = BackupPeriodicArgs{}
	if backupArgs.Kind() != "postgres_backup_tick" {
		t.Fatalf("unexpected backup kind: %q", backupArgs.Kind())
	}
	if opts := (BackupPeriodicArgs{}).InsertOpts(); opts.UniqueOpts.ByPeriod <= 0 {
		t.Fatalf("expected positive UniqueOpts.ByPeriod for backup, got %v", opts.UniqueOpts.ByPeriod)
	}
}

func TestWatchdogPeriodicWorker_Work(t *testing.T) {
	ctx := context.Background()

	unconfigured := &WatchdogPeriodicWorker{}
	if err := unconfigured.Work(ctx, &river.Job[WatchdogPeriodicArgs]{}); err == nil {
		t.Fatal("expected error when watchdog Run is nil")
	}

	called := false
	w := &WatchdogPeriodicWorker{
		Run: func(context.Context) error {
			called = true
			return nil
		},
	}
	if err := w.Work(ctx, &river.Job[WatchdogPeriodicArgs]{}); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if !called {
		t.Fatal("expected watchdog Run to be called")
	}

	wantErr := errors.New("watchdog failed")
	wErr := &WatchdogPeriodicWorker{
		Run: func(context.Context) error { return wantErr },
	}
	if err := wErr.Work(ctx, &river.Job[WatchdogPeriodicArgs]{}); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}

func TestBackupPeriodicWorker_Work(t *testing.T) {
	ctx := context.Background()

	unconfigured := &BackupPeriodicWorker{}
	if err := unconfigured.Work(ctx, &river.Job[BackupPeriodicArgs]{}); err == nil {
		t.Fatal("expected error when backup Run is nil")
	}

	called := false
	w := &BackupPeriodicWorker{
		Run: func(context.Context) error {
			called = true
			return nil
		},
	}
	if err := w.Work(ctx, &river.Job[BackupPeriodicArgs]{}); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if !called {
		t.Fatal("expected backup Run to be called")
	}

	wantErr := errors.New("backup failed")
	wErr := &BackupPeriodicWorker{
		Run: func(context.Context) error { return wantErr },
	}
	if err := wErr.Work(ctx, &river.Job[BackupPeriodicArgs]{}); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
}

func TestPeriodicWorkersRegistrationAndJobConstructors(t *testing.T) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &WatchdogPeriodicWorker{
		Run: func(context.Context) error { return nil },
	})
	river.AddWorker(workers, &BackupPeriodicWorker{
		Run: func(context.Context) error { return nil },
	})

	if job := NewWatchdogPeriodicJob(0); job == nil {
		t.Fatal("expected non-nil watchdog periodic job")
	}
	if job := NewWatchdogPeriodicJob(15 * time.Second); job == nil {
		t.Fatal("expected non-nil watchdog periodic job with custom interval")
	}
	if job := NewBackupPeriodicJob(0); job == nil {
		t.Fatal("expected non-nil backup periodic job")
	}
	if job := NewBackupPeriodicJob(6 * time.Hour); job == nil {
		t.Fatal("expected non-nil backup periodic job with custom interval")
	}
}
