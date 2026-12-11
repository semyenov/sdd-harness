---
wave: 1
owned_paths:
  - internal/backup/backup.go
  - internal/backup/dsn.go
  - internal/backup/scheduler.go
  - internal/backup/backup_test.go
---
# Proposal: Harden PostgreSQL Backup Containment, Atomicity, and Timeouts

## Why

Security and reliability review of `internal/backup` identified three groups of defects in PostgreSQL backup creation, verification, rotation, scheduling, and DSN handling:

1. **Predictable temp files, same-second ID collisions, and missing directory durability (`internal/backup/backup.go`):**
   - `Create` opens predictable `<dump>.tmp` and `<manifest>.tmp` paths with `O_CREATE|O_WRONLY|O_TRUNC`, which follows symlinks and lets concurrent same-second runs clobber each other's temporary files.
   - `backupID` uses second-granularity timestamps (`ctx-pg-<YYYYMMDDTHHMMSSZ>-v<schema>`), causing multiple backups within the same second to overwrite prior dump and manifest files on `os.Rename`.
   - `Create` does not `fsync` the parent backup directory after renaming the dump and manifest files, risking lost directory entries on crash.
2. **Incomplete manifest validation, symlink escape risk, and silent `Prune` deletion failures (`internal/backup/backup.go`):**
   - `ReadManifest` accepts `dump_file` values such as `"."`, `".."`, untrimmed names, or non-clean paths, only checks `len(sha256) == 64` without verifying 32-byte hex decoding, and reads symlinks via `os.ReadFile`.
   - `List`, `Verify`, and `Prune` do not enforce `os.Lstat` regular-file containment within the backup directory, allowing symlinked manifests or dumps to read, hash, or unlink unintended targets.
   - `Prune` discards `os.Remove` errors (`_ = os.Remove(...)`) and unconditionally appends the backup ID to `PruneResult.Deleted`, reporting failed deletions as succeeded.
3. **Unbounded subprocess timeouts, ambient `PG*` env leakage, silent schema-version errors, and dropped TLS DSN parameters (`internal/backup/backup.go`, `dsn.go`, `scheduler.go`):**
   - `Create`, `Verify`, `Restore`, and `Manager.CreateNow` impose no default per-operation timeout on `pg_dump`/`pg_restore`; a hung subprocess in `Manager.Start` holds `m.opMu.Lock()` indefinitely and permanently deadlocks scheduled and manual backup/prune operations.
   - `Verify` passes raw `os.Environ()` to `pg_restore --list`, leaking ambient `PG*` variables into an offline archive check.
   - `Create` silently ignores errors from `SchemaVersionFn` and `querySchemaVersionFromDSN`, emitting misleading `schema_version: 0` manifests when schema lookup fails.
   - `ParseDSN` and `SafeEnv` drop TLS/mTLS query parameters (`sslrootcert`, `sslcert`, `sslkey`, `channel_binding`), breaking verified TLS and client-certificate PostgreSQL connections.

## What Changes

1. **Atomic temp files, unique IDs, and directory `fsync` (`internal/backup/backup.go`):**
   - Create dump and manifest temp files via `os.CreateTemp(dir, ".ctx-pg-*.tmp")` (`0600`, `O_EXCL`) and generate collision-safe backup IDs (`ctx-pg-<timestamp>-v<schema>-<rand8>`) for same-second safety.
   - Call `syncDir(dir)` after committing the dump rename and after committing the manifest rename.
2. **Strict manifest validation, anti-symlink containment, and `Prune` error propagation (`internal/backup/backup.go`):**
   - Harden `ReadManifest` to require a regular manifest file (`os.Lstat`), reject invalid `dump_file` values (`"."`, `".."`, `/`, `\`, NUL, untrimmed, or `filepath.Clean(m.DumpFile) != m.DumpFile`), and require `sha256` to decode as exactly 32 hex bytes via `hex.DecodeString`.
   - Enforce `os.Lstat` regular-file containment inside `dir` for both manifest and dump paths in `List`, `Verify`, and `Prune`.
   - Check and propagate non-`os.ErrNotExist` `os.Remove` and containment errors in `Prune`, never recording failed deletions in `PruneResult.Deleted`.
3. **Per-command timeouts, clean `Verify` env, fail-closed schema version lookup, and TLS/mTLS DSN propagation (`internal/backup/backup.go`, `dsn.go`, `scheduler.go`):**
   - Add `DefaultCommandTimeout = 10 * time.Minute` and configurable `CommandTimeout` fields on `CreateOptions`, `VerifyOptions`, `RestoreOptions`, and `ManagerConfig`, applied via `context.WithTimeout` so hung subprocesses terminate and release `m.opMu`.
   - Add `StripPGEnv` in `dsn.go` and use it in both `Verify` (`pg_restore --list`) and `ConnParams.SafeEnv`.
   - Fail closed in `Create` when `SchemaVersionFn` or `querySchemaVersionFromDSN` returns an error (redacting `params.Password` from error messages).
   - Parse and propagate `sslrootcert`, `sslcert`, `sslkey`, and `channel_binding` from `DATABASE_URL` into `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, and `PGCHANNELBINDING`.
4. **Automated tests (`internal/backup/backup_test.go`):**
   - Add unit and concurrency tests covering every new positive and negative scenario under `go test -race`.

## Boundaries & Constraints

- **Always:** Keep pure Go 1.26+, single `go.mod`, native `pg_dump`/`pg_restore` invocation via `os/exec` with explicit argument slices (no shell interpolation), fail-closed verification, secret redaction in all error paths, and hermetic tests using `t.TempDir()`. Preserve backwards compatibility for all existing `internal/backup` callers (`cmd/ctx/backup.go`, `cmd/ctx-serve/main.go`, `internal/api/backups.go`).
- **Ask First:** Any breaking change to exported Go function signatures, CLI flags, HTTP/OpenAPI schemas, or manifest JSON wire compatibility.
- **Never:** Modify files outside `owned_paths` or this change directory, log or expose raw PostgreSQL passwords or DSN credentials, bypass SDD phase gates, or follow symlinks inside the backup directory.

## Non-Goals

- Adding new CLI flags, HTTP endpoints, Huma OpenAPI schemas, or `ctx-serve` environment variables.
- Modifying `cmd/ctx/backup.go`, `cmd/ctx-serve/main.go`, `internal/api/backups.go`, or `internal/ctxclient/backups.go`.
- Changing backup archive compression format or adding remote object-storage upload targets.
