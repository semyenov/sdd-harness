package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls []runnerCall
	fn    func(name string, args []string, env []string) (string, string, error)
	fnCtx func(ctx context.Context, name string, args []string, env []string) (string, string, error)
}

type runnerCall struct {
	name string
	args []string
	env  []string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args []string, env []string) (string, string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, runnerCall{name: name, args: append([]string(nil), args...), env: append([]string(nil), env...)})
	f.mu.Unlock()
	if f.fnCtx != nil {
		return f.fnCtx(ctx, name, args, env)
	}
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
	for i := range 10 {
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

func TestParseDSNAndSafeEnvTLSParameters(t *testing.T) {
	dsn := "postgresql://sdd:tls_secret@pg.example.internal:5433/context_hub?sslmode=verify-full&sslrootcert=/etc/ssl/ca.crt&sslcert=/etc/ssl/client.crt&sslkey=/etc/ssl/client.key&channel_binding=require"
	params, err := ParseDSN(dsn)
	if err != nil {
		t.Fatalf("ParseDSN failed: %v", err)
	}
	if params.SSLMode != "verify-full" ||
		params.SSLRootCert != "/etc/ssl/ca.crt" ||
		params.SSLCert != "/etc/ssl/client.crt" ||
		params.SSLKey != "/etc/ssl/client.key" ||
		params.ChannelBinding != "require" {
		t.Fatalf("unexpected TLS params: %+v", params)
	}

	baseEnv := []string{
		"PATH=/usr/bin",
		"MYPG=y",
		"PG=1",
		"PGPASSWORD=old",
		"PGHOST=wrong",
		"PGSSLROOTCERT=/wrong/ca.crt",
		"PGPASSFILE=/tmp/pgpass",
		"PGSERVICE=legacy",
	}
	stripped := StripPGEnv(baseEnv)
	if len(stripped) != 2 || stripped[0] != "PATH=/usr/bin" || stripped[1] != "MYPG=y" {
		t.Fatalf("StripPGEnv unexpected output: %v", stripped)
	}

	env := params.SafeEnv(baseEnv)
	envMap := make(map[string]string, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			envMap[k] = v
		}
	}
	want := map[string]string{
		"PATH":             "/usr/bin",
		"PGHOST":           "pg.example.internal",
		"PGPORT":           "5433",
		"PGUSER":           "sdd",
		"PGPASSWORD":       "tls_secret",
		"PGDATABASE":       "context_hub",
		"PGSSLMODE":        "verify-full",
		"PGSSLROOTCERT":    "/etc/ssl/ca.crt",
		"PGSSLCERT":        "/etc/ssl/client.crt",
		"PGSSLKEY":         "/etc/ssl/client.key",
		"PGCHANNELBINDING": "require",
	}
	for k, w := range want {
		if got := envMap[k]; got != w {
			t.Fatalf("env[%s] = %q, want %q", k, got, w)
		}
	}
	if _, leaked := envMap["PGPASSFILE"]; leaked {
		t.Fatalf("ambient PGPASSFILE leaked into SafeEnv")
	}
	if _, leaked := envMap["PGSERVICE"]; leaked {
		t.Fatalf("ambient PGSERVICE leaked into SafeEnv")
	}

	// Percent-encoded password redaction covers both encoded and decoded forms.
	encParams, err := ParseDSN("postgres://sdd:p%40ss%2Fword@db.internal:5432/context_hub")
	if err != nil {
		t.Fatalf("ParseDSN encoded password failed: %v", err)
	}
	redacted := encParams.RedactSecret("failed dsn postgres://sdd:p%40ss%2Fword@db.internal and raw p@ss/word")
	if strings.Contains(redacted, "p%40ss%2Fword") || strings.Contains(redacted, "p@ss/word") {
		t.Fatalf("percent-encoded or decoded password leaked in RedactSecret: %q", redacted)
	}
}

func TestCreateSameSecondUniquenessAndTempContainment(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	outsideSentinel := filepath.Join(outsideDir, "sentinel.txt")
	if err := os.WriteFile(outsideSentinel, []byte("DO-NOT-TOUCH"), 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	fixedNow := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	basePrefix := "ctx-pg-" + fixedNow.Format("20060102T150405Z") + "-v24"
	if err := os.Symlink(outsideSentinel, filepath.Join(dir, basePrefix+DumpSuffix+".tmp")); err != nil {
		t.Fatalf("create decoy dump tmp symlink: %v", err)
	}
	if err := os.Symlink(outsideSentinel, filepath.Join(dir, basePrefix+ManifestSuffix+".tmp")); err != nil {
		t.Fatalf("create decoy manifest tmp symlink: %v", err)
	}

	dsn := "postgres://sdd:pw@127.0.0.1:5432/context_hub?sslmode=disable"
	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			if len(args) == 1 && args[0] == "--version" {
				return "pg_dump 17.2\n", "", nil
			}
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--file" {
					tmpPath := args[i+1]
					base := filepath.Base(tmpPath)
					if !strings.HasPrefix(base, ".ctx-pg-") || !strings.HasSuffix(base, ".tmp") {
						return "", "", errors.New("unexpected non-unique temp file name: " + base)
					}
					info, err := os.Lstat(tmpPath)
					if err != nil {
						return "", "", err
					}
					if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
						return "", "", errors.New("temp dump file must be regular 0600")
					}
					if err := os.WriteFile(tmpPath, []byte("dump-"+base), 0o600); err != nil {
						return "", "", err
					}
				}
			}
			return "", "", nil
		},
	}

	const total = 6
	var wg sync.WaitGroup
	ids := make(chan string, total)
	errs := make(chan error, total)

	for range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, mPath, err := Create(context.Background(), CreateOptions{
				DSN:           dsn,
				Dir:           dir,
				SchemaVersion: 24,
				Runner:        runner,
				Now:           func() time.Time { return fixedNow },
			})
			if err != nil {
				errs <- err
				return
			}
			if info, statErr := os.Lstat(mPath); statErr != nil || info.Mode().Perm() != 0o600 {
				errs <- errors.New("manifest file must exist with 0600 permissions")
				return
			}
			if info, statErr := os.Lstat(filepath.Join(dir, m.DumpFile)); statErr != nil || info.Mode().Perm() != 0o600 {
				errs <- errors.New("dump file must exist with 0600 permissions")
				return
			}
			ids <- m.BackupID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent Create failed: %v", err)
	}
	seen := make(map[string]struct{}, total)
	for id := range ids {
		if !strings.HasPrefix(id, basePrefix+"-") {
			t.Fatalf("backup_id %q missing collision-safe suffix after %q", id, basePrefix)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate backup_id %q generated in same second", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != total {
		t.Fatalf("expected %d unique backups, got %d", total, len(seen))
	}

	entries, err := List(dir)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	validCount := 0
	for _, e := range entries {
		if e.Valid {
			validCount++
		}
	}
	if validCount != total {
		t.Fatalf("expected %d valid backups on disk, got %d", total, validCount)
	}

	gotSentinel, err := os.ReadFile(outsideSentinel)
	if err != nil || string(gotSentinel) != "DO-NOT-TOUCH" {
		t.Fatalf("outside symlink target was modified: %q err=%v", string(gotSentinel), err)
	}

	if err := syncDir(dir); err != nil {
		t.Fatalf("syncDir on valid dir failed: %v", err)
	}
	if err := syncDir(filepath.Join(dir, "does-not-exist")); err == nil {
		t.Fatalf("expected syncDir to fail on missing dir")
	}
}

func TestCreateSchemaVersionErrorFailsClosed(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:db_secret_pass_99@127.0.0.1:5432/context_hub?sslmode=disable"
	runner := &fakeRunner{}

	_, _, err := Create(context.Background(), CreateOptions{
		DSN: dsn,
		Dir: dir,
		SchemaVersionFn: func(context.Context) (int64, error) {
			return 0, errors.New("connection failed for db_secret_pass_99")
		},
		Runner: runner,
	})
	if err == nil {
		t.Fatalf("expected Create to fail when SchemaVersionFn errors")
	}
	if strings.Contains(err.Error(), "db_secret_pass_99") {
		t.Fatalf("password leaked in schema version error: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("pg_dump must not run when schema version query fails, got %d calls", len(runner.calls))
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected no files in backup dir on schema version error, got %d", len(entries))
	}

	// Also verify querySchemaVersionFromDSN path (SchemaVersion==0, SchemaVersionFn==nil) fails closed without leaking percent-encoded password.
	unreachableDSN := "postgres://sdd:p%40ss%2Fword@127.0.0.1:1/context_hub?sslmode=disable"
	_, _, err = Create(context.Background(), CreateOptions{
		DSN:            unreachableDSN,
		Dir:            dir,
		CommandTimeout: 200 * time.Millisecond,
		Runner:         runner,
	})
	if err == nil {
		t.Fatalf("expected Create to fail when querySchemaVersionFromDSN cannot reach DB")
	}
	if strings.Contains(err.Error(), "p%40ss%2Fword") || strings.Contains(err.Error(), "p@ss/word") {
		t.Fatalf("password leaked in DSN schema version error: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("pg_dump must not run when querySchemaVersionFromDSN fails, got %d calls", len(runner.calls))
	}

	// Verify percent-encoded password in SchemaVersionFn error is also redacted.
	_, _, err = Create(context.Background(), CreateOptions{
		DSN: unreachableDSN,
		Dir: dir,
		SchemaVersionFn: func(context.Context) (int64, error) {
			return 0, errors.New("connect failed for postgres://sdd:p%40ss%2Fword@127.0.0.1:1/context_hub")
		},
		Runner: runner,
	})
	if err == nil {
		t.Fatalf("expected Create to fail on encoded-password SchemaVersionFn error")
	}
	if strings.Contains(err.Error(), "p%40ss%2Fword") || strings.Contains(err.Error(), "p@ss/word") {
		t.Fatalf("percent-encoded password leaked in Create error: %v", err)
	}
}

func TestReadManifestStrictValidation(t *testing.T) {
	dir := t.TempDir()
	validSHA := strings.Repeat("a1", 32)

	writeManifest := func(name string, m Manifest) string {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		return p
	}

	invalidDumpFiles := []string{
		"",
		".",
		"..",
		"../escape.dump",
		"sub/a.dump",
		`sub\a.dump`,
		" a.dump ",
		"a\x00b.dump",
		"./a.dump",
		"-fout.sql",
	}
	for i, df := range invalidDumpFiles {
		p := writeManifest("bad-df-"+string(rune('a'+i))+ManifestSuffix, Manifest{
			FormatVersion: ManifestFormatVersion,
			BackupID:      "id",
			DumpFile:      df,
			SHA256:        validSHA,
		})
		if _, err := ReadManifest(p); err == nil {
			t.Fatalf("expected ReadManifest to reject dump_file %q", df)
		}
	}

	invalidSHAs := []string{
		strings.Repeat("z", 64),
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		" " + validSHA + " ",
	}
	for i, sha := range invalidSHAs {
		p := writeManifest("bad-sha-"+string(rune('a'+i))+ManifestSuffix, Manifest{
			FormatVersion: ManifestFormatVersion,
			BackupID:      "id",
			DumpFile:      "ok.dump",
			SHA256:        sha,
		})
		if _, err := ReadManifest(p); err == nil {
			t.Fatalf("expected ReadManifest to reject sha256 %q", sha)
		}
	}

	validPath := writeManifest("good"+ManifestSuffix, Manifest{
		FormatVersion: ManifestFormatVersion,
		BackupID:      "id-ok",
		DumpFile:      "ok.dump",
		SHA256:        validSHA,
	})
	if _, err := ReadManifest(validPath); err != nil {
		t.Fatalf("expected valid manifest to pass, got: %v", err)
	}

	upperSHAPath := writeManifest("good-upper"+ManifestSuffix, Manifest{
		FormatVersion: ManifestFormatVersion,
		BackupID:      "id-upper",
		DumpFile:      "ok.dump",
		SHA256:        strings.ToUpper(validSHA),
	})
	if _, err := ReadManifest(upperSHAPath); err != nil {
		t.Fatalf("expected uppercase 64-char hex sha256 to pass, got: %v", err)
	}

	symManifest := filepath.Join(dir, "sym"+ManifestSuffix)
	if err := os.Symlink(validPath, symManifest); err != nil {
		t.Fatalf("symlink manifest: %v", err)
	}
	if _, err := ReadManifest(symManifest); err == nil {
		t.Fatalf("expected ReadManifest to reject symlinked manifest")
	}
}

func TestListAndVerifyRejectSymlinks(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()

	outsidePayload := []byte("outside-secret-file")
	outsideFile := filepath.Join(outsideDir, "secret.dump")
	if err := os.WriteFile(outsideFile, outsidePayload, 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	sum := sha256.Sum256(outsidePayload)
	sumHex := hex.EncodeToString(sum[:])

	// Case 1: regular manifest pointing to symlinked dump inside dir
	symDumpName := "ctx-pg-symdump.dump"
	if err := os.Symlink(outsideFile, filepath.Join(dir, symDumpName)); err != nil {
		t.Fatalf("symlink dump: %v", err)
	}
	manifestWithSymDump := filepath.Join(dir, "ctx-pg-symdump"+ManifestSuffix)
	raw, _ := json.Marshal(Manifest{
		FormatVersion: ManifestFormatVersion,
		BackupID:      "ctx-pg-symdump",
		CreatedAt:     time.Now().UTC(),
		Database:      "context_hub",
		SchemaVersion: 1,
		DumpFile:      symDumpName,
		SizeBytes:     int64(len(outsidePayload)),
		SHA256:        sumHex,
	})
	if err := os.WriteFile(manifestWithSymDump, raw, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	// Case 2: symlinked manifest inside dir pointing to outside manifest
	outsideManifest := filepath.Join(outsideDir, "ext"+ManifestSuffix)
	if err := os.WriteFile(outsideManifest, raw, 0o600); err != nil {
		t.Fatalf("write outside manifest: %v", err)
	}
	symManifest := filepath.Join(dir, "ctx-pg-symmanifest"+ManifestSuffix)
	if err := os.Symlink(outsideManifest, symManifest); err != nil {
		t.Fatalf("symlink manifest: %v", err)
	}

	// Case 3: regular manifest pointing to a directory as dump_file
	dirDumpName := "ctx-pg-dirdump.dump"
	if err := os.Mkdir(filepath.Join(dir, dirDumpName), 0o700); err != nil {
		t.Fatalf("mkdir dump dir: %v", err)
	}
	manifestWithDirDump := filepath.Join(dir, "ctx-pg-dirdump"+ManifestSuffix)
	rawDirDump, _ := json.Marshal(Manifest{
		FormatVersion: ManifestFormatVersion,
		BackupID:      "ctx-pg-dirdump",
		CreatedAt:     time.Now().UTC(),
		Database:      "context_hub",
		SchemaVersion: 1,
		DumpFile:      dirDumpName,
		SizeBytes:     0,
		SHA256:        sumHex,
	})
	if err := os.WriteFile(manifestWithDirDump, rawDirDump, 0o600); err != nil {
		t.Fatalf("write dir-dump manifest: %v", err)
	}

	entries, err := List(dir)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	for _, e := range entries {
		if e.Valid {
			t.Fatalf("expected non-regular entry %s to be invalid, got valid", e.ManifestPath)
		}
	}

	runner := &fakeRunner{}
	if _, err := Verify(context.Background(), manifestWithSymDump, VerifyOptions{Runner: runner}); err == nil {
		t.Fatalf("expected Verify to reject symlinked dump")
	}
	if _, err := Verify(context.Background(), symManifest, VerifyOptions{Runner: runner}); err == nil {
		t.Fatalf("expected Verify to reject symlinked manifest")
	}
	if _, err := Verify(context.Background(), manifestWithDirDump, VerifyOptions{Runner: runner}); err == nil {
		t.Fatalf("expected Verify to reject directory as dump_file")
	}
	if len(runner.calls) != 0 {
		t.Fatalf("pg_restore must not run on containment rejection, got %d calls", len(runner.calls))
	}
}

func TestVerifyStripsAmbientPGEnv(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:pw@127.0.0.1:5432/context_hub?sslmode=disable"

	t.Setenv("MYPG", "y")
	t.Setenv("PG", "empty-prefix")
	t.Setenv("PGPASSWORD", "ambient-secret")
	t.Setenv("PGHOST", "ambient-host")
	t.Setenv("PGSSLROOTCERT", "/ambient/ca.crt")
	t.Setenv("PGPASSFILE", "/ambient/pgpass")
	t.Setenv("PGSERVICE", "ambient-svc")

	var capturedEnv []string
	runner := &fakeRunner{
		fn: func(name string, args []string, env []string) (string, string, error) {
			if name == "pg_dump" {
				if len(args) == 1 && args[0] == "--version" {
					return "pg_dump 17", "", nil
				}
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--file" {
						_ = os.WriteFile(args[i+1], []byte("valid-dump"), 0o600)
					}
				}
				return "", "", nil
			}
			if name == "pg_restore" {
				capturedEnv = append([]string(nil), env...)
				return "TOC OK\n", "", nil
			}
			return "", "", nil
		},
	}

	_, manifestPath, err := Create(context.Background(), CreateOptions{
		DSN:           dsn,
		Dir:           dir,
		SchemaVersion: 5,
		Runner:        runner,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	if _, err := Verify(context.Background(), manifestPath, VerifyOptions{Runner: runner}); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if len(capturedEnv) == 0 {
		t.Fatalf("expected non-empty env passed to pg_restore --list")
	}
	hasPATH := false
	hasMYPG := false
	for _, kv := range capturedEnv {
		k, v, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "PG") {
			t.Fatalf("ambient PG* variable %q leaked into Verify pg_restore env", k)
		}
		if k == "PATH" {
			hasPATH = true
		}
		if k == "MYPG" && v == "y" {
			hasMYPG = true
		}
	}
	if !hasPATH || !hasMYPG {
		t.Fatalf("expected PATH and MYPG=y preserved in Verify env (hasPATH=%v hasMYPG=%v)", hasPATH, hasMYPG)
	}
}

func TestPruneRejectsSymlinksAndPropagatesRemoveErrors(t *testing.T) {
	// Part 1: containment rejection in removeBackupPair never unlinks symlink or target
	dirSym := t.TempDir()
	outsideDir := t.TempDir()
	sentinel := filepath.Join(outsideDir, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("KEEP"), 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}
	symDump := filepath.Join(dirSym, "old.dump")
	if err := os.Symlink(sentinel, symDump); err != nil {
		t.Fatalf("symlink dump: %v", err)
	}
	regManifest := filepath.Join(dirSym, "old"+ManifestSuffix)
	if err := os.WriteFile(regManifest, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := removeBackupPair(dirSym, symDump, regManifest); err == nil {
		t.Fatalf("expected removeBackupPair to reject symlinked dump")
	}
	if _, err := os.Lstat(symDump); err != nil {
		t.Fatalf("symlink should not have been unlinked on containment failure: %v", err)
	}
	if raw, err := os.ReadFile(sentinel); err != nil || string(raw) != "KEEP" {
		t.Fatalf("outside target modified or removed: %q err=%v", string(raw), err)
	}

	// Part 1b: if dump removal fails, removeBackupPair aborts before deleting manifest (no orphan .dump)
	dirAbort := t.TempDir()
	regDump := filepath.Join(dirAbort, "pair.dump")
	pairManifest := filepath.Join(dirAbort, "pair"+ManifestSuffix)
	if err := os.WriteFile(regDump, []byte("payload"), 0o600); err != nil {
		t.Fatalf("write pair dump: %v", err)
	}
	if err := os.WriteFile(pairManifest, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write pair manifest: %v", err)
	}
	origRemove := removeFileFn
	removeFileFn = func(path string) error {
		if path == regDump {
			return os.ErrPermission
		}
		return origRemove(path)
	}
	t.Cleanup(func() { removeFileFn = origRemove })
	if err := removeBackupPair(dirAbort, regDump, pairManifest); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected permission error from removeBackupPair, got %v", err)
	}
	removeFileFn = origRemove
	if _, err := os.Lstat(pairManifest); err != nil {
		t.Fatalf("manifest must remain intact when dump removal fails: %v", err)
	}
	if _, err := os.Lstat(regDump); err != nil {
		t.Fatalf("dump should still exist after failed removal: %v", err)
	}

	// Part 1c: Prune trims leading/trailing whitespace in dir cleanly
	dirTrim := t.TempDir()
	dsnTrim := "postgres://sdd:pw@127.0.0.1:5432/context_hub"
	runnerTrim := &fakeRunner{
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
	baseTrim := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for i := range 2 {
		ts := baseTrim.Add(time.Duration(i) * 24 * time.Hour)
		if _, _, err := Create(context.Background(), CreateOptions{
			DSN:           dsnTrim,
			Dir:           dirTrim,
			SchemaVersion: 10,
			Runner:        runnerTrim,
			Now:           func() time.Time { return ts },
		}); err != nil {
			t.Fatalf("Create trim %d failed: %v", i, err)
		}
	}
	trimRes, err := Prune("  "+dirTrim+"  ", PrunePolicy{
		KeepLast:      1,
		RetentionDays: 1,
		DryRun:        false,
		Now:           func() time.Time { return baseTrim.Add(60 * 24 * time.Hour) },
	})
	if err != nil {
		t.Fatalf("Prune with whitespace-padded dir failed: %v", err)
	}
	if len(trimRes.Kept) != 1 || len(trimRes.Deleted) != 1 {
		t.Fatalf("unexpected whitespace-padded Prune result: %+v", trimRes)
	}

	// Part 2: Prune propagates os.Remove errors and never reports failed backups in Deleted
	if os.Geteuid() == 0 {
		t.Skip("skipping chmod read-only dir test when running as root")
	}
	dir := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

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
	for i := range 2 {
		ts := base.Add(time.Duration(i) * 24 * time.Hour)
		if _, _, err := Create(context.Background(), CreateOptions{
			DSN:           dsn,
			Dir:           dir,
			SchemaVersion: 10,
			Runner:        runner,
			Now:           func() time.Time { return ts },
		}); err != nil {
			t.Fatalf("Create %d failed: %v", i, err)
		}
	}

	// Make directory read-only so List succeeds (read+exec) but os.Remove fails with EACCES.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod 0500: %v", err)
	}

	res, err := Prune(dir, PrunePolicy{
		KeepLast:      1,
		RetentionDays: 1,
		DryRun:        false,
		Now:           func() time.Time { return base.Add(60 * 24 * time.Hour) },
	})
	if err == nil {
		t.Fatalf("expected Prune to propagate os.Remove error on read-only directory")
	}
	if res == nil {
		t.Fatalf("expected non-nil PruneResult on partial/failed prune")
	}
	if len(res.Deleted) != 0 {
		t.Fatalf("failed deletions must never appear in res.Deleted, got %v", res.Deleted)
	}
	if len(res.Kept) != 1 {
		t.Fatalf("expected 1 kept backup, got %v", res.Kept)
	}
}

func TestCommandTimeoutsAndManagerOpMuRecovery(t *testing.T) {
	dir := t.TempDir()
	dsn := "postgres://sdd:pw@127.0.0.1:5432/context_hub?sslmode=disable"

	var blockMu sync.Mutex
	shouldBlock := true
	runner := &fakeRunner{
		fnCtx: func(ctx context.Context, name string, args []string, env []string) (string, string, error) {
			blockMu.Lock()
			blk := shouldBlock
			blockMu.Unlock()
			if blk && !(name == "pg_dump" && len(args) == 1 && args[0] == "--version") {
				<-ctx.Done()
				return "", "", ctx.Err()
			}
			if name == "pg_dump" {
				if len(args) == 1 && args[0] == "--version" {
					return "pg_dump 17", "", nil
				}
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--file" {
						_ = os.WriteFile(args[i+1], []byte("dump-ok"), 0o600)
					}
				}
				return "", "", nil
			}
			return "TOC OK\n", "", nil
		},
	}

	// 1. Manager.CreateNow times out instead of deadlocking opMu
	mgr := NewManager(ManagerConfig{
		DSN:             dsn,
		Dir:             dir,
		Interval:        time.Hour,
		CommandTimeout:  60 * time.Millisecond,
		SchemaVersionFn: func(context.Context) (int64, error) { return 7, nil },
		Runner:          runner,
	})

	start := time.Now()
	_, _, err := mgr.CreateNow(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded from hung Manager.CreateNow, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Manager.CreateNow took too long to time out: %v", elapsed)
	}
	if st := mgr.Status(); st.Status != "error" {
		t.Fatalf("expected status error after timeout, got %+v", st)
	}
	if leftover, err := os.ReadDir(dir); err != nil || len(leftover) != 0 {
		t.Fatalf("expected empty backup dir after Create timeout, got %d files (err=%v)", len(leftover), err)
	}

	// opMu must be released so PruneNow does not deadlock
	pruneDone := make(chan error, 1)
	go func() {
		_, pErr := mgr.PruneNow(1, 30, true)
		pruneDone <- pErr
	}()
	select {
	case pErr := <-pruneDone:
		if pErr != nil {
			t.Fatalf("PruneNow after timed-out CreateNow failed: %v", pErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Manager.PruneNow deadlocked on opMu after timed-out CreateNow")
	}

	// Unblock runner and create a valid backup via Manager.CreateNow
	blockMu.Lock()
	shouldBlock = false
	blockMu.Unlock()

	_, manifestPath, err := mgr.CreateNow(context.Background())
	if err != nil {
		t.Fatalf("subsequent Manager.CreateNow failed: %v", err)
	}
	if st := mgr.Status(); st.Status != "ok" {
		t.Fatalf("expected status ok after recovery, got %+v", st)
	}

	// Already-cancelled caller must not overwrite healthy Status()
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, _, err := mgr.CreateNow(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled for already-cancelled caller, got: %v", err)
	}
	if st := mgr.Status(); st.Status != "ok" || st.LastError != "" {
		t.Fatalf("cancelled caller must not overwrite healthy status, got %+v", st)
	}

	// CommandTimeout <= 0 defaults to DefaultCommandTimeout (10m)
	defaultMgr := NewManager(ManagerConfig{Dir: t.TempDir()})
	if defaultMgr.cfg.CommandTimeout != DefaultCommandTimeout {
		t.Fatalf("default Manager CommandTimeout = %v, want %v", defaultMgr.cfg.CommandTimeout, DefaultCommandTimeout)
	}
	defCtx, defCancel := withCommandTimeout(context.Background(), 0)
	defer defCancel()
	if dl, ok := defCtx.Deadline(); !ok || time.Until(dl) < DefaultCommandTimeout-5*time.Second {
		t.Fatalf("withCommandTimeout(0) did not apply DefaultCommandTimeout: ok=%v remaining=%v", ok, time.Until(dl))
	}

	// OSRunner.Run real timeout wraps context.DeadlineExceeded
	realCtx, realCancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer realCancel()
	if _, _, err := (OSRunner{}).Run(realCtx, "sleep", []string{"5"}, os.Environ()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected OSRunner.Run timeout to wrap context.DeadlineExceeded, got: %v", err)
	}

	// 2. Verify and Restore time out when pg_restore hangs
	blockMu.Lock()
	shouldBlock = true
	blockMu.Unlock()

	if _, err := Verify(context.Background(), manifestPath, VerifyOptions{
		Runner:         runner,
		CommandTimeout: 60 * time.Millisecond,
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded from hung Verify, got: %v", err)
	}

	if _, err := Restore(context.Background(), manifestPath, RestoreOptions{
		DSN:             dsn,
		Yes:             true,
		SkipArchiveList: true,
		Runner:          runner,
		CommandTimeout:  60 * time.Millisecond,
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded from hung Restore, got: %v", err)
	}
}
