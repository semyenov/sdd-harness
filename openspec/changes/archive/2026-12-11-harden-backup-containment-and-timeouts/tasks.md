# Tasks: harden-backup-containment-and-timeouts

## Phase 1: DSN TLS/mTLS Propagation and Ambient `PG*` Stripping

- [x] **1.1 Extend `ConnParams`, `ParseDSN`, `StripPGEnv`, and `SafeEnv` (`internal/backup/dsn.go`)**
  - Add `SSLRootCert`, `SSLCert`, `SSLKey`, and `ChannelBinding` fields to `ConnParams` and parse `sslrootcert`, `sslcert`, `sslkey`, and `channel_binding` in `ParseDSN`.
  - Implement `StripPGEnv(baseEnv []string) []string` removing all environment entries whose key starts with `PG`.
  - Update `ConnParams.SafeEnv` to build on `StripPGEnv(baseEnv)` and emit `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, and `PGCHANNELBINDING` when non-empty.

## Phase 2: Atomic Unique Temp Files, Same-Second Safety, Directory Fsync, and Schema Version Surfacing

- [x] **2.1 Harden `Create` temp files, backup IDs, directory `fsync`, and schema version error handling (`internal/backup/backup.go`)**
  - Replace predictable `.tmp` file creation with `os.CreateTemp(dir, ".ctx-pg-dump-*.tmp")` and `os.CreateTemp(dir, ".ctx-pg-manifest-*.tmp")` (`0600`, `O_EXCL`).
  - Generate collision-safe backup IDs (`ctx-pg-<YYYYMMDDTHHMMSSZ>-v<schema>-<rand8>`) using `crypto/rand`.
  - Add `syncDir(dir)` and call it after `os.Rename(tmpDumpPath, dumpPath)` and after `os.Rename(tmpManifestPath, manifestPath)`.
  - Return a password-redacted error fail-closed when `opts.SchemaVersion == 0` and either `opts.SchemaVersionFn` or `querySchemaVersionFromDSN` returns an error.

## Phase 3: Strict Manifest Validation, Anti-Symlink Containment, and `Prune` Error Propagation

- [x] **3.1 Harden `ReadManifest`, `List`, `Verify`, and `Prune` (`internal/backup/backup.go`)**
  - Add `validateRegularFile` and `validateContainedRegularFile` using `os.Lstat` to reject symlinks, non-regular files, and paths escaping `dir`.
  - Harden `ReadManifest` to require a regular manifest file, reject `DumpFile` equal to `"."`/`".."`, containing `/`, `\`, or `\x00`, untrimmed, or failing `filepath.Clean(m.DumpFile) == m.DumpFile`, and verify `SHA256` decodes via `hex.DecodeString` as exactly 32 bytes.
  - Enforce `validateContainedRegularFile` for both manifest and dump paths in `List`, `Verify`, and `Prune`.
  - Update `Verify` to pass `StripPGEnv(nil)` instead of `os.Environ()` to `pg_restore --list`.
  - Update `Prune` to check containment and `os.Remove` errors (treating `os.ErrNotExist` only for already-absent files), never add failed deletions to `res.Deleted`, and return joined errors via `errors.Join`.

## Phase 4: Per-Command Timeouts and Scheduler Deadlock Prevention

- [x] **4.1 Add configurable per-command timeouts (`internal/backup/backup.go`, `internal/backup/scheduler.go`)**
  - Add `DefaultCommandTimeout = 10 * time.Minute` and `CommandTimeout time.Duration` to `CreateOptions`, `VerifyOptions`, `RestoreOptions`, and `ManagerConfig`.
  - Apply `context.WithTimeout` via `withCommandTimeout` in `Create`, `Verify`, and `Restore`, and default/wire `ManagerConfig.CommandTimeout` in `NewManager` and `Manager.CreateNow` so a hung subprocess releases `m.opMu` promptly.

## Phase 5: Automated Tests and Verification

- [x] **5.1 Add comprehensive unit and `-race` tests (`internal/backup/backup_test.go`)**
  - Add `TestParseDSNAndSafeEnvTLSParameters`, `TestCreateSameSecondUniquenessAndTempContainment`, `TestCreateSchemaVersionErrorFailsClosed`, `TestReadManifestStrictValidation`, `TestListAndVerifyRejectSymlinks`, `TestVerifyStripsAmbientPGEnv`, `TestPruneRejectsSymlinksAndPropagatesRemoveErrors`, and `TestCommandTimeoutsAndManagerOpMuRecovery`.
  - Verify existing tests (`TestParseDSNAndSafeEnv`, `TestCreateVerifyRestoreLifecycle`, `TestCreateFailureCleansTempAndRedactsPassword`, `TestPrunePolicy`, `TestManagerStatusAndCreateNow`) continue to pass.
- [x] **5.2 Run full verification gates**
  - Run `go test -race -v ./internal/backup/...`, `make check`, and `ctx agent arch check --dir .`.
