# Design: PGStore, Sync, and River Jobs Reliability Hardening

## Architecture

This change hardens transactional integrity, concurrency safety, ACL consistency, and fail-closed PII/secret sanitization strictly within the existing C3 components (`store`, `sources`, `jobs`, `cmd-ctx-serve`) defined in `openspec/architecture.yaml`. No new component dependencies, SQL migrations, or external wire/HTTP/MCP contract changes are introduced, and the OpenViking AGPL-3.0 boundary (unmodified container accessed only over HTTP/MCP, writes to `viking://resources/` gated exclusively by `control-plane` governance) remains unchanged.

### 1. Transactional L0/L1 Tier Persistence (`internal/store/postgres.go`, `internal/store/postgres_reliability.go`)

- Extract a small helper `resolveMaterialTiers(in UpsertMaterialInput) (string, string)` that trims `in.AbstractL0` and `in.OverviewL1` and falls back to `ExtractDeterministicTiers(in.Title, in.BodyText, in.TOC)` when either is empty.
- Pass `tx pgx.Tx` into `PGStore.writeMaterial` and execute `tx.Exec(ctx, "UPDATE material_versions SET abstract_l0 = $1, overview_l1 = $2 WHERE id = $3", l0, l1, verID)` inside the same transaction, returning any error immediately instead of calling `s.pool.Exec` outside `tx`.
- In `PGStore.CommitSourceVersion`, compute `l0, l1` via `resolveMaterialTiers(in.Material)` and populate `abstract_l0` and `overview_l1` directly inside the `INSERT INTO material_versions (...)` statements on both the new-material branch and the changed-SHA branch, failing the transaction if the insert errors.

### 2. Restored Material Reactivation and `pending_delete` Superseding (`internal/store/postgres_reliability.go`, `internal/store/postgres_publication.go`, `internal/store/memory_reliability.go`)

- In `PGStore.CommitSourceVersion`, add the missing `else` branch for `curSHA == sha` so an existing previously revoked material is reactivated atomically:
  `UPDATE materials SET exposure = 'active', viking_uri = $1, updated_at = NOW() WHERE id = $2`.
- Update publication-intent supersede statements to transition `'pending_delete'` alongside `'pending'` and `'degraded'`:
  - `PGStore.CommitSourceVersion` (`postgres_reliability.go`) and `PGStore.TransferURIOwnership` (`postgres_publication.go`):
    `WHERE viking_uri = $1 AND status IN ('pending', 'degraded', 'pending_delete')`.
  - `MemoryStore.CommitSourceVersion` and `MemoryStore.TransferURIOwnership` (`memory_reliability.go`):
    include `it.Status == PublicationPendingDelete`.
- Failure behavior: if a file is revoked (`pending_delete` intent queued) and restored before reconciliation executes, the old delete intent becomes `superseded` in the same transaction that creates the new `pending` publish intent, so `ListPendingPublicationIntents` never resurrects the stale delete.

### 3. Multirepo Spec URIs in Recovery Snapshots (`internal/store/postgres_recovery.go`, `internal/store/memory_reliability.go`)

- In `PGStore.CreateRecoverySnapshot`, query `SELECT id, repo_name, slug, title, status, revision, current_sha256, COALESCE(approved_sha256, '') FROM specs ORDER BY repo_name ASC, slug ASC`.
- Format spec item URI deterministically via a shared helper `recoverySpecURI(repoName, slug string) string`:
  - If `strings.TrimSpace(repoName) != ""`: `"spec://" + strings.TrimSpace(repoName) + "/" + slug`.
  - Otherwise: `"spec://" + slug`.
- Include `"repo_name": repoName` in `RecoveryItem.Value` (preserving all existing keys).
- Apply the exact same `recoverySpecURI` logic and `"repo_name"` field in `MemoryStore.CreateRecoverySnapshot` so both stores produce identical snapshot URIs and never collide on `UNIQUE (snapshot_id, kind, uri)` (`23505`).

### 4. Atomic Session Upsert and ACL Subscription in `AcceptTaskHandoff` (`internal/store/handoffs_postgres.go`, `internal/store/handoffs_memory.go`)

- In `PGStore.AcceptTaskHandoff`, immediately after updating `tasks.assignee_actor_id = h.ToActorID` inside `tx`, parse `h.TaskID` to `uuid.UUID` and call `ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, h.ToActorID)` so `h.ToActorID` receives an automatic `task_subscriptions` row (`<to_actor_id>@human`, `source='auto'`) atomically with the assignment.
- In `MemoryStore.AcceptTaskHandoff`, mirror this behavior by ensuring the `h.ToActorID + "@human"` auto-subscription entry in `m.taskSubscriptions[t.ID]` under `m.mu`.
- Before executing `UPDATE agent_leases` in the lease-transfer branch (`cleanSession != "" && actingActorID == h.ToActorID`) of `PGStore.AcceptTaskHandoff`, execute an atomic `INSERT INTO agent_sessions (...) ON CONFLICT (id) DO UPDATE ... WHERE agent_sessions.actor_id = EXCLUDED.actor_id RETURNING id` inside `tx` (matching `AcquireOrHeartbeatAgentLease`).
  - If `pgx.ErrNoRows` is returned (another actor already owns `cleanSession`), return `ErrConflict` and roll back `tx`.
  - If PostgreSQL returns FK violation `23503` (missing actor), return `ErrNotFound` and roll back `tx`.
  - Otherwise `fk_agent_leases_session` is guaranteed satisfied when `UPDATE agent_leases` runs next in the same transaction.

### 5. Fail-Closed Secret Scanning and PII Redaction for Connector Titles (`internal/sources/confluence/client.go`, `internal/jobs/connectors_worker.go`)

- In `confluence.Sync`:
  - Run `cleanTitle, titleFindings := scanner.SanitizeForIngestion(p.Title)` before building `fullMD` and before creating `UpsertMaterialInput`, `EventSummary`, `DirectoryEntry`, and `BatchResource`.
  - Apply `cleanTitle = security.RedactPII(cleanTitle)` (idempotent defense-in-depth, as `SanitizeForIngestion` already invokes `RedactPII` after `DetectSecrets`).
  - If `len(titleFindings) > 0`, fail closed identically to body findings: increment `summary.BlockedSecret`, write a `decision="deny"` `AuditEvent` with `RuleID` (never logging the raw title), and `continue`.
  - Use `cleanTitle` for `fullMD`, `matInput.Title`, `EventSummary`, `DirectoryEntry.Title`, and `BatchResource.Title`.
- In `jobs.RunConnectorTriggerIngest`:
  - Run `cleanTitle, titleFindings := scanner.SanitizeForIngestion(it.title)` alongside `sanitized, bodyFindings := scanner.SanitizeForIngestion(it.markdown)`.
  - If either `len(titleFindings) > 0` or `len(bodyFindings) > 0`, fail closed: increment `summary.BlockedSecrets`, write a `decision="deny"` `AuditEvent` with the first finding's `RuleID` and `it.externalKey` (never logging raw title/body), and `continue` without creating a proposal.
  - Ensure `cleanTitle = security.RedactPII(cleanTitle)` and pass `cleanTitle` (never raw `it.title`) to `repo.CreateProposal`.

### 6. Audit Actor Verification, Pool Self-Deadlock Removal, Concurrent Migrations, Shutdown, `SyncAllArgs`, and `.ctxignore` Revocation

- **Audit actor check (`internal/store/postgres_audit_stream.go`):** In `PGStore.InsertAuditV1Batch`, validate `if ev.ActorID != actorID { return nil, ErrProducerForbidden }` for every item before `INSERT INTO audit_events`. Because the entire batch runs inside `tx`, any spoofed item aborts and rolls back the full batch atomically. (`MemoryStore.InsertAuditV1Batch` is intentionally left compatible with the existing normative hash vector test in `internal/api/reliability_protocol_test.go`, which is out of scope.)
- **Pool self-deadlock removal:**
  - `PGStore.CommitSourceVersion` (`postgres_reliability.go:104-126`): In the `transition_key` deduplication branch, finish reading `own` and `ev` via `tx`, commit/close `tx` first (`_ = tx.Rollback(ctx)` since the dedup path is read-only, or `tx.Commit(ctx)`), and only after `tx` releases its pool connection invoke `s.GetMaterial` and `s.GetSpecByRepoSlug`.
  - `PGStore.AcquireOrHeartbeatAgentLease` (`agent_leases_postgres.go:208-217`): On `errors.Is(err, ErrNotFound)`, explicitly call `_ = tx.Rollback(ctx)` to release the connection and revert the uncommitted `agent_sessions` upsert before calling `s.GetAgentLease(ctx, lease.WorktreeKey)`.
  - `PGStore.ReleaseAgentLease` (`agent_leases_postgres.go:278-284`): On `errors.Is(err, ErrNotFound)`, explicitly call `_ = tx.Rollback(ctx)` before calling `s.GetAgentLease(ctx, key)`.
- **Race-free Goose migrations (`internal/store/migrations.go`):** Replace global `goose.SetBaseFS` + `goose.SetDialect` + `goose.UpContext` with an instance-local provider:
  `subFS, err := fs.Sub(migrationsFS, "migrations")` -> `goose.NewProvider(goose.DialectPostgres, db, subFS, goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))` -> `provider.Up(ctx)`. `goose.Provider` has no mutable package globals and is documented safe for concurrent use across parallel isolated schemas.
- **Graceful `PGStore` shutdown (`cmd/ctx-serve/main.go`):** Add `defer pgStore.Close()` immediately after `pgStore := store.NewPGStore(pool)` so Go LIFO defers stop the `LISTEN/NOTIFY` fan-out broker and close subscriber channels cleanly before `defer pool.Close()`.
- **`SyncAllArgs` deduplication (`internal/jobs/sync_worker.go`):** Add `func (SyncAllArgs) InsertOpts() river.InsertOpts` with `MaxAttempts: 3` and `UniqueOpts: river.UniqueOpts{ByPeriod: 30 * time.Second}`, matching `ReconcilePublicationsArgs`.
- **`.ctxignore` and `allowlist` revocation (`internal/sources/git/sync.go`):** Populate `presentPaths` (and `baselineSlugs`/`activeSpecSlugs`) only for files from `git ls-tree` that pass `matchesAllowlist(r, allowlist)` and `!(ignorer != nil && ignorer.Match(r, false))`. Files that pass both filters are recorded in `presentPaths` BEFORE secret scanning runs, so:
  - Deleted files, `.ctxignore`-matched files, and paths removed from `allowlist` are absent from `presentPaths` and revoked by `reconcileDeletedGitMaterials` (and their specs superseded if no other active spec file remains).
  - Files blocked fail-closed by the secret scanner remain in `presentPaths` and are NOT falsely revoked (retaining the last known clean revision while recording the `source.ingest` deny audit event).

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/store/postgres.go` | Pass `tx` to `writeMaterial`; update `abstract_l0` and `overview_l1` inside `tx` with error propagation; remove out-of-tx `s.pool.Exec` |
| `internal/store/postgres_reliability.go` | Insert `abstract_l0`/`overview_l1` in `CommitSourceVersion`; reactivate `exposure='active'` and `viking_uri` on `curSHA == sha`; supersede `'pending_delete'` intents; close `tx` before pool reads on dedup path |
| `internal/store/postgres_publication.go` | Include `'pending_delete'` in `TransferURIOwnership` intent supersede query |
| `internal/store/memory_reliability.go` | Include `PublicationPendingDelete` in supersede loops; use `recoverySpecURI` (`spec://<repo>/<slug>`) in `CreateRecoverySnapshot` |
| `internal/store/postgres_recovery.go` | Select `repo_name` from `specs` and use `recoverySpecURI` (`spec://<repo>/<slug>` when `repo_name != ""`) to prevent `23505` collisions |
| `internal/store/handoffs_postgres.go` | Upsert `agent_sessions` inside `tx` prior to `UPDATE agent_leases`; ensure `h.ToActorID` subscription in `task_subscriptions` inside `tx` |
| `internal/store/handoffs_memory.go` | Ensure `h.ToActorID` auto-subscription in `taskSubscriptions` during `AcceptTaskHandoff` for parity |
| `internal/store/agent_leases_postgres.go` | Roll back `tx` prior to `s.GetAgentLease` on conflict/not-found paths in `AcquireOrHeartbeatAgentLease` and `ReleaseAgentLease` |
| `internal/store/postgres_audit_stream.go` | Enforce `ev.ActorID == actorID` (returning `ErrProducerForbidden`) in `PGStore.InsertAuditV1Batch` |
| `internal/store/migrations.go` | Use concurrency-safe `goose.NewProvider` with `fs.Sub(migrationsFS, "migrations")`, `WithAllowOutofOrder(true)`, and `WithDisableGlobalRegistry(true)` |
| `internal/sources/confluence/client.go` | Sanitize `p.Title` via `scanner.SanitizeForIngestion` + `RedactPII` fail-closed and propagate clean title to material, event, directory overview, and OpenViking batch |
| `internal/sources/git/sync.go` | Add paths to `presentPaths` (and spec slug sets) only after `matchesAllowlist` and `!ignorer.Match` |
| `internal/jobs/connectors_worker.go` | Sanitize `it.title` via `scanner.SanitizeForIngestion` + `RedactPII` fail-closed with deny audit event before `CreateProposal` |
| `internal/jobs/sync_worker.go` | Add `InsertOpts()` with `UniqueOpts{ByPeriod: 30 * time.Second}` to `SyncAllArgs` |
| `cmd/ctx-serve/main.go` | Add `defer pgStore.Close()` immediately after `store.NewPGStore(pool)` |
| `internal/store/reliability_hardening_pg_test.go`, `internal/sources/confluence/client_test.go`, `internal/sources/git/sync_test.go`, `internal/sources/git/ctxignore_sync_test.go`, `internal/jobs/connectors_worker_test.go`, `internal/jobs/sync_worker_test.go` | Unit, race, and isolated PostgreSQL 17 integration tests covering every P0 and P1 scenario |

## Verification Strategy

1. **Isolated PostgreSQL 17 integration suite (`internal/store/reliability_hardening_pg_test.go`):**
   - Uses `openIsolatedPostgresStore(t)` (satisfying `TestMemoryStoreGuardrail`, no new `NewMemoryStore()` callers in `internal/store/*_test.go`).
   - Tests:
     - `UpsertMaterial` and `CommitSourceVersion` persist non-empty `abstract_l0` and `overview_l1` columns in `material_versions` inside `tx` (verified by direct SQL `SELECT abstract_l0, overview_l1 FROM material_versions`).
     - `RevokeMaterial` followed by `CommitSourceVersion` with the exact same SHA-256 restores `exposure='active'`, supersedes the prior `'pending_delete'` intent, and leaves only the new `'pending'` intent in `ListPendingPublicationIntents`.
     - `CreateRecoverySnapshot` with two repos (`repo-a`, `repo-b`) sharing the same spec `slug` succeeds without `23505` and produces `spec://repo-a/<slug>` and `spec://repo-b/<slug>` (plus `spec://<slug>` for empty `repo_name`).
     - `AcceptTaskHandoff` with `TransferLease=true` and a brand-new `SessionID` succeeds without `23503`, creates the `agent_sessions` row, transfers the lease, and inserts `h.ToActorID` into `task_subscriptions` (verified by `ListTaskSubscriptions` and ACL-filtered restricted `ListTaskMessages`).
     - `InsertAuditV1Batch` rejects a batch containing an event with `ev.ActorID != actorID` with `ErrProducerForbidden` and rolls back earlier events in the same batch.
     - Single-connection pool (`MaxConns=1`) stress tests for `CommitSourceVersion` deduplication, `AcquireOrHeartbeatAgentLease` conflict, and `ReleaseAgentLease` forbidden/not-found verify zero self-deadlock within a tight context timeout (`5s`).
     - Concurrent `RunMigrations` against two isolated schemas under `go test -race` passes with zero race detector warnings.
2. **Source, Jobs, and Server unit/race tests:**
   - `internal/sources/confluence`: verify PII (email/phone) in `p.Title` is masked in material, event summary, directory overview, and OpenViking payload, and a secret in `p.Title` blocks ingestion fail-closed with a deny audit event.
   - `internal/jobs/connectors_worker_test.go`: verify PII in `it.title` is masked in the created proposal and a secret in `it.title` blocks proposal creation fail-closed with a deny audit event.
   - `internal/jobs/sync_worker_test.go`: verify `SyncAllArgs{}.InsertOpts().UniqueOpts.ByPeriod > 0` and `MaxAttempts > 0`.
   - `internal/sources/git/sync_test.go` and `ctxignore_sync_test.go`: update and add tests verifying that files added to `.ctxignore` or dropped from `allowlist` are revoked (and their specs superseded), while secret-blocked files still present in Git remain unrevoked with deny audit events.
   - `cmd/ctx-serve`: verify `defer pgStore.Close()` compiles and tests pass cleanly.
3. **Full gate verification commands:**
   - Disposable PostgreSQL 17 container (`docker run --rm -d ... postgres:17`):
     `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (and remove container afterward).
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
   - `ctx agent arch check --dir .`.

## Spec Change Log

## Review Triage Log

- 2026-12-11. Self-review (Blind Hunter & Edge Case Hunter audit of full diff). `intent_gap=0`, `bad_spec=0`, `patch=2` (1 low: populated `AbstractL0`/`OverviewL1` on returned `matRec` in `PGStore.CommitSourceVersion` to match persisted DB columns; 1 test fix: aligned OWA mock URL path `/api/v1/messages/<id>` in `internal/jobs/connectors_worker_test.go`), `defer=0`, `reject=0`. Verified zero edits outside `owned_paths` and `openspec/changes/pgstore-sync-reliability-hardening/`, verified `TestMemoryStoreGuardrail` passes, and verified all 6 new PG17 tests plus existing PGStore suites pass with `-race` on disposable PostgreSQL 17 (note: two untouched legacy non-isolated public-schema tests `TestTasksAndWebSessionsPostgres` and `TestWave3PostgresDecisionDedupSQLACLSearchAndBatchWorkflows` exhibit pre-existing shared-schema/workflow-fixture failures unrelated to this change).
