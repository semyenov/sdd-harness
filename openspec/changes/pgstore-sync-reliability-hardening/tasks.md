# Tasks: pgstore-sync-reliability-hardening

## Slice 1: Transactional Material Tiers & Restored File / `pending_delete` Handling (P0)

- [x] Fix out-of-transaction `UPDATE material_versions` in `internal/store/postgres.go` (`writeMaterial`) and populate `abstract_l0` / `overview_l1` inside `tx` in `internal/store/postgres_reliability.go` (`CommitSourceVersion`), checking and returning errors.
- [x] In `internal/store/postgres_reliability.go` (`CommitSourceVersion`), reset `exposure = 'active'` and `viking_uri` when `curSHA == sha` so restored files after `git revert` are reactivated.
- [x] Update publication intent supersede queries to include `'pending_delete'` alongside `'pending'` and `'degraded'` in `internal/store/postgres_reliability.go`, `internal/store/postgres_publication.go`, and `internal/store/memory_reliability.go`.
- [x] Add isolated PG17 tests in `internal/store/reliability_hardening_pg_test.go` and MemoryStore parity test in `internal/store/memory_test.go` verifying transactional `abstract_l0`/`overview_l1` persistence, same-SHA reactivation, and `'pending_delete'` superseding.

## Slice 2: Multirepo Recovery Snapshot URIs & Handoff Session/ACL Atomicity (P0)

- [x] Update `CreateRecoverySnapshot` in `internal/store/postgres_recovery.go` and `internal/store/memory_reliability.go` to select `repo_name` for `specs` and form `spec://<repo_name>/<slug>` when `repo_name != ""` (avoiding `23505` collisions).
- [x] Update `AcceptTaskHandoff` in `internal/store/handoffs_postgres.go` to upsert `agent_sessions` inside `tx` before `UPDATE agent_leases` (preventing FK `23503` and rejecting foreign session takeover with `ErrConflict`) and add `h.ToActorID` to `task_subscriptions` inside `tx`; add `taskSubscriptions` parity in `internal/store/handoffs_memory.go`.
- [x] Add isolated PG17 tests in `internal/store/reliability_hardening_pg_test.go` (and parity assertions in `internal/store/handoffs_test.go`) covering multirepo recovery snapshot uniqueness, new-session lease transfer without `23503`, cross-actor session conflict, and restricted-mail ACL access for the handoff recipient.

## Slice 3: Fail-Closed Connector Title Sanitization (P0)

- [x] Sanitize `p.Title` through `scanner.SanitizeForIngestion` + `security.RedactPII` (fail-closed with deny audit event) in `internal/sources/confluence/client.go` and propagate the clean title to `UpsertMaterialInput`, `EventSummary`, `DirectoryEntry`, and `BatchResource`.
- [x] Sanitize `it.title` through `scanner.SanitizeForIngestion` + `security.RedactPII` (fail-closed with deny audit event) in `internal/jobs/connectors_worker.go` before calling `repo.CreateProposal`.
- [x] Add hermetic unit tests in `internal/sources/confluence/client_test.go` and `internal/jobs/connectors_worker_test.go` covering PII redaction and fail-closed secret blocking in connector titles.

## Slice 4: Audit Actor Check, Pool Self-Deadlock Removal, Concurrent Migrations, Shutdown, `SyncAllArgs`, and `.ctxignore` Revocation (P1)

- [x] Enforce `ev.ActorID == actorID` (returning `ErrProducerForbidden` and rolling back the batch) in `PGStore.InsertAuditV1Batch` (`internal/store/postgres_audit_stream.go`).
- [x] Eliminate pool self-deadlocks by closing/rolling back `tx` before `s.pool` queries in `PGStore.CommitSourceVersion` (`internal/store/postgres_reliability.go`), `PGStore.AcquireOrHeartbeatAgentLease`, and `PGStore.ReleaseAgentLease` (`internal/store/agent_leases_postgres.go`).
- [x] Eliminate package-global data race in `store.RunMigrations` (`internal/store/migrations.go`) using `goose.NewProvider` with `fs.Sub`, `WithAllowOutofOrder(true)`, and `WithDisableGlobalRegistry(true)`.
- [x] Add `defer pgStore.Close()` in `cmd/ctx-serve/main.go` and `InsertOpts()` with `UniqueOpts` (`ByPeriod: 30 * time.Second`) to `SyncAllArgs` in `internal/jobs/sync_worker.go`.
- [x] Update `internal/sources/git/sync.go` so `presentPaths` (and `baselineSlugs`/`activeSpecSlugs`) only include paths passing `matchesAllowlist` and `!ignorer.Match`, and update/extend tests in `internal/sources/git/sync_test.go` and `internal/sources/git/ctxignore_sync_test.go`.
- [x] Add PG17 tests in `internal/store/reliability_hardening_pg_test.go` for `InsertAuditV1Batch` actor mismatch, `MaxConns=1` non-deadlocking dedup/lease conflict/release paths, and concurrent `RunMigrations` under `-race`, plus unit test in `internal/jobs/sync_worker_test.go` for `SyncAllArgs.InsertOpts()`.

## Verification

- [x] Run disposable PostgreSQL 17 integration tests (`SDD_TEST_POSTGRES_DSN='postgres://...'`) and remove the temporary container.
- [x] Run `go vet`, `go test -race`, `ctx agent spec validate`, and `ctx agent arch check --dir .`, confirming all checks pass with zero regressions and hermetic tests.
