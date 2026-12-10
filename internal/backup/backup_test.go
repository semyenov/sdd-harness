package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	calls []runnerCall
	fn    func(name string, args []string, env []string) (string, string, error)
}

type runnerCall struct {
	name string
	args []string
	env  []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args []string, env []string) (string, string, error) {
	f.calls = append(f.calls, runnerCall{name: name, args: append([]string(nil), args...), env: append([]string(nil), env...)})
	if f.fn != nil {
		return f.fn(name, args, env)
	}
	return "", "", nil
}

func TestParseDSNAndSafeEnv(t *testing.T) {
	params, err := ParseDSN("postgres://sdd:super_secret_pw@db.internal:5433/context_hub?sslmode=require")
	if err != nil {
		t.Fatalf("ParseDSN failed: %v", err)
	}
	if params.Host != "db.internal" || params.Port != "5433" || params.User != "sdd" || params.Password != "super_secret_pw" || params.Database != "context_hub" || params.SSLMode != "require" {
		t.Fatalf("unexpected params: %+v", params)
	}
	env := params.SafeEnv([]string{"PATH=/usr/bin", "PGPASSWORD=old"})
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "PGPASSWORD=super_secret_pw") {
		t.Fatalf("expected PGPASSWORD in env")
	}
	if strings.Contains(joined, "PGPASSWORD=old") {
		t.Fatalf("old PGPASSWORD should be stripped")
	}
	redacted := params.RedactSecret("fatal: auth failed for super_secret_pw")
	if strings.Contains(redacted, "super_secret_pw") {
		t.Fatalf("password leaked in redacted string: %s", redacted)
	}
}

func TestCreateVerifyRestoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:my_secret_pass@127.0.0.1:5432/context_hub?sslmode=disable"
	fixedNow := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			for _, a := range args {
				if strings.Contains(a, "my_secret_pass") {
					t.Errorf("password must never appear in CLI args: %v", args)
				}
			}
			if name == "pg_dump" {
				if len(args) == 1 && args[0] == "--version" {
					return "pg_dump (PostgreSQL) 17.2\n", "", nil
				}
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--file" {
						if err := os.WriteFile(args[i+1], []byte("PGDMP-fake-custom-dump-payload"), 0o600); err != nil {
							return "", "", err
						}
					}
				}
				return "", "", nil
			}
			if name == "pg_restore" {
				return "TOC list ok\n", "", nil
			}
			return "", "", nil
		},
	}

	manifest, manifestPath, err := Create(context.Background(), CreateOptions{
		DSN:           dsn,
		Dir:           dir,
		SchemaVersion: 24,
		Runner:        runner,
		Now:           func() time.Time { return fixedNow },
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if manifest.SchemaVersion != 24 || manifest.Database != "context_hub" || len(manifest.SHA256) != 64 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	// Verify OK
	vRes, err := Verify(context.Background(), manifestPath, VerifyOptions{Runner: runner})
	if err != nil || !vRes.OK || !vRes.ArchiveListChecked {
		t.Fatalf("Verify failed: res=%+v err=%v", vRes, err)
	}

	// List
	entries, err := List(dir)
	if err != nil || len(entries) != 1 || !entries[0].Valid {
		t.Fatalf("List unexpected: entries=%+v err=%v", entries, err)
	}

	// Restore dry-run
	plan, err := Restore(context.Background(), manifestPath, RestoreOptions{
		DSN:    dsn,
		DryRun: true,
		Runner: runner,
	})
	if err != nil || !plan.DryRun || plan.Restored {
		t.Fatalf("Restore dry-run unexpected: plan=%+v err=%v", plan, err)
	}

	// Restore without --yes fails
	if _, err := Restore(context.Background(), manifestPath, RestoreOptions{
		DSN:    dsn,
		Yes:    false,
		Runner: runner,
	}); err == nil {
		t.Fatalf("expected error when Yes=false")
	}

	// Restore with --yes succeeds
	plan, err = Restore(context.Background(), manifestPath, RestoreOptions{
		DSN:    dsn,
		Yes:    true,
		Runner: runner,
	})
	if err != nil || !plan.Restored {
		t.Fatalf("Restore --yes failed: plan=%+v err=%v", plan, err)
	}

	// Tamper dump file -> fail-closed Verify and Restore
	dumpPath := filepath.Join(dir, manifest.DumpFile)
	if err := os.WriteFile(dumpPath, []byte("TAMPERED"), 0o600); err != nil {
		t.Fatalf("tamper dump: %v", err)
	}
	if _, err := Verify(context.Background(), manifestPath, VerifyOptions{Runner: runner}); err == nil {
		t.Fatalf("expected Verify to fail on tampered dump")
	}
	if _, err := Restore(context.Background(), manifestPath, RestoreOptions{DSN: dsn, Yes: true, Runner: runner}); err == nil {
		t.Fatalf("expected Restore to fail-closed on tampered dump")
	}
}

func TestCreateFailureCleansTempAndRedactsPassword(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:top_secret_xyz@127.0.0.1:5432/context_hub"
	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "pg_dump 17", "", nil
			}
			return "", "connection error with top_secret_xyz", errors.New("exit status 1")
		},
	}

	_, _, err := Create(context.Background(), CreateOptions{
		DSN:           dsn,
		Dir:           dir,
		SchemaVersion: 1,
		Runner:        runner,
	})
	if err == nil {
		t.Fatalf("expected Create to fail")
	}
	if strings.Contains(err.Error(), "top_secret_xyz") {
		t.Fatalf("password leaked in error: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected no leftover files after failed Create, got %d", len(entries))
	}
}

func TestPrunePolicy(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:pw@127.0.0.1:5432/context_hub"
	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "pg_dump 17", "", nil
			}
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--file" {
					_ = os.WriteFile(args[i+1], []byte("dump"), 0o600)
				}
			}
			return "", "", nil
		},
	}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		ts := base.Add(time.Duration(i) * 24 * time.Hour)
		if _, _, err := Create(context.Background(), CreateOptions{
			DSN:           dsn,
			Dir:           dir,
			SchemaVersion: 10,
			Runner:        runner,
			Now:           func() time.Time { return ts },
		}); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	now := base.Add(90 * 24 * time.Hour)
	dryRes, err := Prune(dir, PrunePolicy{KeepLast: 3, RetentionDays: 30, DryRun: true, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("Prune dry-run: %v", err)
	}
	if len(dryRes.Kept) != 3 || len(dryRes.Deleted) != 7 {
		t.Fatalf("unexpected dry-run prune result: %+v", dryRes)
	}
	entries, _ := List(dir)
	if len(entries) != 10 {
		t.Fatalf("dry-run must not delete files, got %d", len(entries))
	}

	res, err := Prune(dir, PrunePolicy{KeepLast: 3, RetentionDays: 30, DryRun: false, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if len(res.Kept) != 3 || len(res.Deleted) != 7 {
		t.Fatalf("unexpected prune result: %+v", res)
	}
	entries, _ = List(dir)
	if len(entries) != 3 {
		t.Fatalf("expected 3 remaining backups, got %d", len(entries))
	}
}

func TestManagerStatusAndCreateNow(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "pg_dump 17", "", nil
			}
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--file" {
					_ = os.WriteFile(args[i+1], []byte("dump"), 0o600)
				}
			}
			return "", "", nil
		},
	}

	mgr := NewManager(ManagerConfig{
		DSN:             "postgres://sdd:pw@127.0.0.1:5432/context_hub",
		Dir:             dir,
		Interval:        24 * time.Hour,
		SchemaVersionFn: func(ctx context.Context) (int64, error) { return 12, nil },
		Runner:          runner,
		Now:             func() time.Time { return now },
	})

	if st := mgr.Status(); st.Status != "none" || !st.Enabled {
		t.Fatalf("expected status none, got %+v", st)
	}

	if _, _, err := mgr.CreateNow(context.Background()); err != nil {
		t.Fatalf("CreateNow: %v", err)
	}
	if st := mgr.Status(); st.Status != "ok" || st.LastBackupAt == nil || len(st.LastBackupSHA256) != 64 {
		t.Fatalf("expected status ok, got %+v", st)
	}

	// Advance time beyond stale threshold (36h)
	now = now.Add(40 * time.Hour)
	if st := mgr.Status(); st.Status != "stale" {
		t.Fatalf("expected status stale, got %+v", st)
	}
}
