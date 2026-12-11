# Design: Harden PostgreSQL Backup Containment, Atomicity, and Timeouts

## Architecture

This change hardens the `internal/backup` package strictly within its existing C3 boundaries (no new external dependencies, no CLI/API contract changes, no SQL schema migrations). Existing callers in `cmd/ctx/backup.go`, `cmd/ctx-serve/main.go`, and `internal/api/backups.go` continue to compile and work without modification because all new configuration fields have safe defaults when left zero-valued.

### 1. Atomic Unique Temp Files, Same-Second Safety, and Directory `fsync` (`internal/backup/backup.go`)

- **Collision-safe backup IDs:** Generate an 8-character lowercase hex suffix (`4` bytes from `crypto/rand`) via helper `newBackupID(now time.Time, schemaVer int64) (string, error)` producing:
  `ctx-pg-<YYYYMMDDTHHMMSSZ>-v<schema>-<rand8>`
  If `crypto/rand.Read` returns an error, `Create` fails closed and returns the error. Two sequential or concurrent `Create` calls within the same second produce distinct `BackupID`, `DumpFile`, and manifest filenames and never overwrite each other.
- **Exclusive `0600` temp files:**
  - Create the dump temp file with `os.CreateTemp(dir, ".ctx-pg-dump-*.tmp")` (`O_RDWR|O_CREATE|O_EXCL`, mode `0600`), close the returned file handle cleanly, and pass its path to `pg_dump --file <tmpDumpPath>`. Because `os.CreateTemp` uses `O_EXCL` with a random name, it never follows a pre-existing symlink and never collides across concurrent invocations.
  - After `pg_dump` exits 0, verify `tmpDumpPath` via `validateContainedRegularFile(dir, tmpDumpPath)` (`os.Lstat` regular file, not symlink), enforce `0600`, and call `hashAndSyncFile(tmpDumpPath)`.
  - Write the manifest JSON via a new helper `writeTempFileSync(dir, ".ctx-pg-manifest-*.tmp", rawManifest, 0o600)` backed by `os.CreateTemp`, writing all bytes, calling `f.Sync()`, enforcing `0600`, and checking `f.Close()`.
  - On any failure prior to final commit, `cleanupTmp()` removes both temp paths (if non-empty).
- **Crash-consistent directory `fsync`:**
  - Add helper `syncDir(dir string) error` that opens `dir` via `os.Open(dir)`, calls `d.Sync()`, and closes `d` (propagating both `Sync` and `Close` errors).
  - Commit sequence in `Create`:
    1. `os.Rename(tmpDumpPath, dumpPath)` -> `syncDir(dir)` (if `syncDir` fails, remove `dumpPath` and `tmpManifestPath` and return error).
    2. `os.Rename(tmpManifestPath, manifestPath)` -> `syncDir(dir)` (if rename fails, remove `dumpPath` and `tmpManifestPath`; if `syncDir` fails, return error).
  - Syncing the directory after the dump rename ensures the dump entry is durable before the manifest entry becomes visible; syncing again after the manifest rename ensures durability before `Create` returns success.

### 2. Strict Manifest Validation, Anti-Symlink Containment, and `Prune` Error Propagation (`internal/backup/backup.go`)

- **Regular-file containment helper:**
  - Add `validateRegularFile(path string) (os.FileInfo, error)` using `os.Lstat(path)` to reject symlinks (`info.Mode()&os.ModeSymlink != 0`) and any non-regular file (`!info.Mode().IsRegular()`).
  - Add `validateContainedRegularFile(baseDir, targetPath string) (os.FileInfo, error)`:
    - Computes `cleanBase := filepath.Clean(baseDir)` and `cleanTarget := filepath.Clean(targetPath)`.
    - Verifies `filepath.Dir(cleanTarget) == cleanBase` and `filepath.Rel(cleanBase, cleanTarget)` is a single path element without `".."`, `"."`, `/`, or `\`.
    - Calls `validateRegularFile(cleanTarget)` via `os.Lstat`.
- **Strict `ReadManifest(manifestPath string)`:**
  - Calls `validateRegularFile(manifestPath)` before reading so a symlinked manifest is rejected fail-closed without reading the link target.
  - Validates `m.FormatVersion == ManifestFormatVersion`.
  - Validates `m.DumpFile`:
    - Non-empty and equals `strings.TrimSpace(m.DumpFile)`.
    - Not `"."` and not `".."`.
    - Contains no `"/"`, `"\\"`, or `"\x00"`.
    - Satisfies `filepath.Clean(m.DumpFile) == m.DumpFile` and `filepath.Base(m.DumpFile) == m.DumpFile`.
  - Validates `m.SHA256`:
    - Equals `strings.TrimSpace(m.SHA256)` and `len(m.SHA256) == 64`.
    - `decoded, err := hex.DecodeString(m.SHA256)` succeeds with `len(decoded) == 32`.
- **Containment in `List`, `Verify`, and `Prune`:**
  - `List(dir)`: validates each `*.manifest.json` entry via `validateContainedRegularFile(dir, mPath)` before calling `ReadManifest`; marks symlinked or non-regular manifests as `Valid: false` with a descriptive error. After `ReadManifest`, validates `entry.DumpPath = filepath.Join(dir, m.DumpFile)` via `validateContainedRegularFile(dir, entry.DumpPath)` instead of `os.Stat`; missing, symlinked, or non-regular dump files result in `Valid: false` with an explicit error.
  - `Verify(ctx, manifestPath, opts)`: validates `manifestPath` via `validateRegularFile` (inside `ReadManifest`), computes `baseDir := filepath.Dir(manifestPath)` and `dumpPath := filepath.Join(baseDir, m.DumpFile)`, and validates `dumpPath` via `validateContainedRegularFile(baseDir, dumpPath)` BEFORE `hashFile` and BEFORE invoking `pg_restore --list`.
  - `Prune(dir, policy)`:
    - For each valid backup selected for deletion when `!policy.DryRun`:
      1. Re-validates both `entry.DumpPath` and `entry.ManifestPath` via `validateContainedRegularFile(dir, ...)`. If a file is already gone (`errors.Is(err, os.ErrNotExist)`), that specific file needs no removal; any symlink, non-regular, or containment violation fails deletion of that backup immediately without calling `os.Remove`.
      2. Removes existing regular `entry.DumpPath` and `entry.ManifestPath` with `os.Remove`, ignoring `os.ErrNotExist` only when a file vanished concurrently, and capturing any other error (such as permission denied or read-only filesystem).
      3. Only when both files are cleanly removed (or already absent with `os.ErrNotExist`) without any containment or removal error is `entry.Manifest.BackupID` appended to `res.Deleted`.
      4. Failed deletions are collected and returned via `errors.Join(errs...)` alongside `res` (whose `Deleted` slice contains only successfully deleted backup IDs).

### 3. Per-Command Timeouts, Clean `Verify` Env, Schema Version Surfacing, and TLS DSN Propagation (`backup.go`, `dsn.go`, `scheduler.go`)

- **Per-command timeout and `Manager.opMu` deadlock prevention:**
  - Define `const DefaultCommandTimeout = 10 * time.Minute`.
  - Add `CommandTimeout time.Duration` to `CreateOptions`, `VerifyOptions`, `RestoreOptions`, and `ManagerConfig`.
  - Add helper `withCommandTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc)` that normalizes `nil` context to `context.Background()`, defaults `timeout <= 0` to `DefaultCommandTimeout`, and returns `context.WithTimeout(ctx, timeout)`.
  - Apply `withCommandTimeout` inside:
    - `Create`: bounds schema version lookup, `pg_dump --version`, and `pg_dump --format=custom`.
    - `Verify`: bounds `pg_restore --list`.
    - `Restore`: forwards `CommandTimeout: opts.CommandTimeout` to `Verify` and bounds the modifying `pg_restore` execution with `withCommandTimeout`.
    - `NewManager`: defaults `cfg.CommandTimeout` to `DefaultCommandTimeout` when `<= 0`.
    - `Manager.CreateNow`: passes `CommandTimeout: m.cfg.CommandTimeout` to `Create` (so a hung `pg_dump` cancels after `CommandTimeout`, `Create` cleans up temp files and returns `context.DeadlineExceeded`, `m.lastError` is recorded so `Status()` reports `"error"`, and `defer m.opMu.Unlock()` releases `m.opMu` for subsequent `CreateNow`/`PruneNow` calls).
- **Clean `Verify` environment and `StripPGEnv` (`internal/backup/dsn.go`, `internal/backup/backup.go`):**
  - Add `StripPGEnv(baseEnv []string) []string` in `internal/backup/dsn.go`: when `baseEnv == nil`, reads `os.Environ()`; drops every `KEY=VALUE` entry where `strings.HasPrefix(key, "PG")` (and malformed entries without `"="`).
  - Refactor `ConnParams.SafeEnv(baseEnv []string) []string` to start from `StripPGEnv(baseEnv)` before appending the explicit parsed `PG*` variables.
  - Update `Verify` to pass `StripPGEnv(nil)` instead of `os.Environ()` when invoking `pg_restore --list`.
- **Fail-closed schema version lookup in `Create` (`internal/backup/backup.go`):**
  - When `opts.SchemaVersion == 0`:
    - If `opts.SchemaVersionFn != nil`, invoke `opts.SchemaVersionFn(opCtx)`. If it returns a non-nil error, return `fmt.Errorf("query schema version: %s", params.RedactSecret(vErr.Error()))` (wrapping `vErr` safely when password is not present, or returning a redacted error without leaking `params.Password`) and abort before creating temp files or running `pg_dump`.
    - If `opts.SchemaVersionFn == nil`, invoke `querySchemaVersionFromDSN(opCtx, opts.DSN)`. If it returns a non-nil error, fail closed and return a password-redacted error rather than silently writing `schema_version: 0`.
  - When `opts.SchemaVersion > 0`, use it directly without querying.
  - All existing callers and tests remain compatible (`cmd/ctx-serve/main.go` and `api/backups_test.go` provide `SchemaVersionFn`, `cmd/ctx/backup.go` connects to a real PostgreSQL DB, and unit tests in `backup_test.go` pass explicit `SchemaVersion > 0` or a working `SchemaVersionFn`).
- **TLS/mTLS DSN propagation (`internal/backup/dsn.go`):**
  - Extend `ConnParams` with `SSLRootCert`, `SSLCert`, `SSLKey`, and `ChannelBinding` (`string` fields).
  - In `ParseDSN`, extract trimmed query parameters `sslrootcert`, `sslcert`, `sslkey`, and `channel_binding` alongside `sslmode`.
  - In `SafeEnv`, append `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, and `PGCHANNELBINDING` when non-empty.

## Code Map

| File | Responsibility and Expected Changes |
| --- | --- |
| `internal/backup/dsn.go` | Add `SSLRootCert`, `SSLCert`, `SSLKey`, `ChannelBinding` to `ConnParams`; parse TLS/mTLS query params in `ParseDSN`; add `StripPGEnv` stripping all `PG*` vars; emit `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, `PGCHANNELBINDING` in `SafeEnv` |
| `internal/backup/backup.go` | Add `DefaultCommandTimeout`, `CommandTimeout` on `CreateOptions`/`VerifyOptions`/`RestoreOptions`, `withCommandTimeout`; switch temp files to `os.CreateTemp` (`0600`, `O_EXCL`); add collision-safe `newBackupID` and `syncDir`; fail closed on schema version lookup errors (password-redacted); harden `ReadManifest` (`os.Lstat`, strict `DumpFile`, 32-byte hex `SHA256`); enforce `validateContainedRegularFile` in `List`, `Verify`, `Prune`; strip `PG*` env in `Verify`; propagate `Prune` deletion/containment errors without falsely populating `res.Deleted` |
| `internal/backup/scheduler.go` | Add `CommandTimeout` to `ManagerConfig` (defaulting to `DefaultCommandTimeout` in `NewManager`) and pass it to `Create` inside `Manager.CreateNow` so hung subprocesses cannot deadlock `m.opMu` |
| `internal/backup/backup_test.go` | Add deterministic unit and `-race` tests covering unique temp files, same-second backup creation, directory fsync, strict `ReadManifest` validation, symlink rejection in `List`/`Verify`/`Prune`, `Prune` error propagation, per-command timeout and `Manager` `opMu` recovery, `Verify` `PG*` stripping, fail-closed schema version errors, and TLS/mTLS DSN propagation |

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- 2026-12-11. Adversarial review pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=7 (4 high, 2 medium, 1 low), defer=1 (os.OpenRoot full POSIX open-fd hardening), reject=0`. Addressed findings: (1) aborted `removeBackupPair` before deleting manifest when dump removal fails to prevent orphaned `.dump` files, (2) trimmed whitespace on `dir` at the start of `Prune` to match `List`/`Create`, (3) captured and redacted percent-encoded password forms in `ParseDSN`/`RedactSecret`/`formatRedactedError`, (4) set `cmd.WaitDelay = 5s` and wrapped `ctx.Err()` on killed commands in `OSRunner.Run`, (5) rejected leading-dash `dump_file` values in `validateDumpFilename` against option injection, (6) checked `ctx.Err()` after `m.opMu.Lock()` in `Manager.CreateNow` so cancelled callers do not clobber healthy status, and (7) expanded `internal/backup/backup_test.go` covering all 7 fixes plus timeout defaults, env boundary preservation (`PATH`/`MYPG=y`/`PG=`), empty temp dir after timeout, uppercase hex SHA-256, and directory-as-dump rejection.

## Verification Strategy

### Scenario -> Test Mapping

| OpenSpec Scenario | Automated Test (`internal/backup/backup_test.go`) |
| --- | --- |
| Успешное создание дампа и манифеста | `TestCreateVerifyRestoreLifecycle` |
| Ошибка `pg_dump` не оставляет поврежденных артефактов | `TestCreateFailureCleansTempAndRedactsPassword` |
| Повторное и конкурентное создание бэкапов в одну секунду не перезаписывает артефакты и не следует симлинкам | `TestCreateSameSecondUniquenessAndTempContainment` |
| Ошибка определения версии схемы завершает `Create` fail-closed без утечки пароля | `TestCreateSchemaVersionErrorFailsClosed` |
| Успешная верификация неповрежденного бэкапа | `TestCreateVerifyRestoreLifecycle` |
| Отказ при подмене или повреждении файла дампа | `TestCreateVerifyRestoreLifecycle` |
| Отклонение невалидных `dump_file` и не-hex `sha256` в `ReadManifest` | `TestReadManifestStrictValidation` |
| Блокировка симлинков в `List` и `Verify` (anti-symlink containment) | `TestListAndVerifyRejectSymlinks` |
| `Verify` очищает внешние переменные окружения `PG*` перед запуском `pg_restore --list` | `TestVerifyStripsAmbientPGEnv` |
| Блокировка восстановления при невалидном SHA-256 | `TestCreateVerifyRestoreLifecycle` |
| Режим dry-run не изменяет целевую БД | `TestCreateVerifyRestoreLifecycle` |
| Успешное восстановление с явным подтверждением | `TestCreateVerifyRestoreLifecycle` |
| Ротация сохраняет минимальное число последних копий | `TestPrunePolicy` |
| Ротация в режиме dry-run ничего не удаляет | `TestPrunePolicy` |
| `Prune` отклоняет симлинки и пробрасывает ошибки `os.Remove` без ложных записей в `Deleted` | `TestPruneRejectsSymlinksAndPropagatesRemoveErrors` |
| Таймаут зависшего `pg_dump` освобождает `Manager.opMu` и переводит статус в `error` | `TestCommandTimeoutsAndManagerOpMuRecovery` |
| Таймаут зависшего `pg_restore` прерывает `Verify` и `Restore` | `TestCommandTimeoutsAndManagerOpMuRecovery` |
| Разбор и проброс параметров TLS/mTLS из `DATABASE_URL` в окружение `PG*` | `TestParseDSNAndSafeEnvTLSParameters` |

### Gate Commands

- `go test -race -v ./internal/backup/...`
- `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
- `ctx agent arch check --dir .`
