---
owned_paths:
  - internal/store/postgres.go
  - internal/store/postgres_reliability.go
  - internal/store/postgres_publication.go
  - internal/store/memory_reliability.go
  - internal/store/postgres_recovery.go
  - internal/store/handoffs_postgres.go
  - internal/store/handoffs_memory.go
  - internal/store/agent_leases_postgres.go
  - internal/store/postgres_audit_stream.go
  - internal/store/migrations.go
  - internal/store/reliability_hardening_pg_test.go
  - internal/store/reliability_postgres_test.go
  - internal/store/memory_test.go
  - internal/store/handoffs_test.go
  - internal/sources/confluence/client.go
  - internal/sources/confluence/client_test.go
  - internal/sources/git/sync.go
  - internal/sources/git/sync_test.go
  - internal/sources/git/ctxignore_sync_test.go
  - internal/jobs/connectors_worker.go
  - internal/jobs/connectors_worker_test.go
  - internal/jobs/sync_worker.go
  - internal/jobs/sync_worker_test.go
  - cmd/ctx-serve/main.go
  - cmd/ctx-serve/main_test.go
---
# Proposal: PGStore, Sync, and River Jobs Reliability Hardening

## Why

Code review and PostgreSQL 17 failure-mode analysis of the persistence, source synchronization, and background River worker domain uncovered five P0 correctness/security bugs and five P1 concurrency/reliability defects:

1. **Out-of-transaction `UPDATE material_versions` (P0):** `PGStore.writeMaterial` (`internal/store/postgres.go:257`) executes `s.pool.Exec("UPDATE material_versions SET abstract_l0 = $1, overview_l1 = $2 ...")` outside the active transaction `tx` and discards the error, so the newly inserted uncommitted `material_versions` row is invisible to the second pool connection (0 rows updated) and can self-deadlock a 1-connection pool. `PGStore.CommitSourceVersion` (`internal/store/postgres_reliability.go`) also omits `abstract_l0` and `overview_l1` when inserting `material_versions`.
2. **Lost restored files after `git revert` (P0):** When a previously revoked file is restored with identical content (`curSHA == sha`), `PGStore.CommitSourceVersion` skips updating `materials.exposure`, leaving the material permanently `revoked`. In addition, supersede queries in `PGStore` and `MemoryStore` only supersede `('pending', 'degraded')` intents and miss `'pending_delete'`, allowing a stale delete intent to race with and delete a newly restored URI in OpenViking.
3. **Multirepo `CreateRecoverySnapshot` crash `23505` (P0):** `PGStore.CreateRecoverySnapshot` (`internal/store/postgres_recovery.go:106-148`) ignores `specs.repo_name` and formats every spec URI as `spec://<slug>`. Because `specs` is unique on `(repo_name, slug)` across repositories, two repositories sharing a capability slug trigger a PostgreSQL `23505` unique violation on `recovery_snapshot_items (snapshot_id, kind, uri)`.
4. **FK `23503` crash and ACL loss in `AcceptTaskHandoff` (P0):** `PGStore.AcceptTaskHandoff` (`internal/store/handoffs_postgres.go:256-323`) updates `agent_leases.session_id` without first upserting the accepting actor's session into `agent_sessions`, crashing with PostgreSQL `23503` (`fk_agent_leases_session`) whenever the session is new. It also reassigns `tasks.assignee_actor_id = h.ToActorID` without adding `h.ToActorID` to `task_subscriptions`, causing the new assignee to lose ACL visibility on restricted task mail and action pages.
5. **Unredacted PII and unscanned secrets in connector titles (P0):** `confluence.Sync` (`internal/sources/confluence/client.go`) writes raw `p.Title` into `Material.Title`, `EventSummary`, `DirectoryEntry.Title`, and `BatchResource.Title` without PII redaction, and `jobs.RunConnectorTriggerIngest` (`internal/jobs/connectors_worker.go`) passes raw `it.title` to `CreateProposal` without running `SanitizeForIngestion` / `RedactPII` (missing both secret blocking and PII redaction).
6. **Store, Sync, and River reliability gaps (P1):**
   - `PGStore.InsertAuditV1Batch` (`internal/store/postgres_audit_stream.go:100`) does not verify `ev.ActorID == actorID`, allowing a valid producer to insert audit rows attributed to another actor.
   - `CommitSourceVersion`, `AcquireOrHeartbeatAgentLease`, and `ReleaseAgentLease` call `s.pool` queries while holding an open `tx`, creating a pool self-deadlock under small/saturated pools (`MaxConns=1`).
   - `store.RunMigrations` (`internal/store/migrations.go:24-31`) mutates package-global `goose.SetBaseFS`/`goose.SetDialect` without synchronization, causing a data race under concurrent calls (`go test -race`).
   - `cmd/ctx-serve/main.go:126` does not `defer pgStore.Close()` to stop the `LISTEN/NOTIFY` fan-out broker before `pool.Close()`, and `jobs.SyncAllArgs` (`internal/jobs/sync_worker.go:49-51`) lacks `UniqueOpts` deduplication across replicas.
   - `gitsource.Sync` (`internal/sources/git/sync.go:95-149`) inserts every `git ls-tree` path into `presentPaths` before applying `allowlist` and `.ctxignore`, so previously indexed files later added to `.ctxignore` (or removed from `allowlist`) are never revoked.

## What Changes

1. **PGStore transactional L0/L1 persistence (`internal/store/postgres.go`, `internal/store/postgres_reliability.go`):** Persist `abstract_l0` and `overview_l1` inside the active `tx` in both `writeMaterial` and `CommitSourceVersion`, check and return errors, and remove the out-of-tx `s.pool.Exec`.
2. **Material restoration and `pending_delete` superseding (`internal/store/postgres_reliability.go`, `internal/store/postgres_publication.go`, `internal/store/memory_reliability.go`):** In `PGStore.CommitSourceVersion`, reset `exposure = 'active'` and `viking_uri` even when `curSHA == sha`. Include `'pending_delete'` alongside `'pending'` and `'degraded'` in supersede updates in both `PGStore` and `MemoryStore` (`CommitSourceVersion` and `TransferURIOwnership`).
3. **Multirepo recovery snapshot spec URIs (`internal/store/postgres_recovery.go`, `internal/store/memory_reliability.go`):** Select `repo_name` from `specs` and construct `spec://<repo_name>/<slug>` when `repo_name != ""` (falling back to `spec://<slug>` when `repo_name == ""`), with deterministic ordering by `(repo_name, slug)`.
4. **Atomic handoff session upsert and ACL subscription (`internal/store/handoffs_postgres.go`, `internal/store/handoffs_memory.go`):** Upsert `agent_sessions` inside `tx` before `UPDATE agent_leases` in `AcceptTaskHandoff` (rejecting cross-actor session ownership conflicts with `ErrConflict`), and upsert `h.ToActorID` into `task_subscriptions` in the same transaction (with MemoryStore parity).
5. **Connector title sanitization (`internal/sources/confluence/client.go`, `internal/jobs/connectors_worker.go`):** Pass `p.Title` and `it.title` through `scanner.SanitizeForIngestion` + `security.RedactPII` (fail-closed with deny audit event on secret findings) and use only the sanitized title in stored materials, proposals, events, directory overviews, and OpenViking batches.
6. **Audit actor check, pool deadlock fixes, migration race fix, graceful shutdown, `SyncAllArgs` uniqueness, and `.ctxignore` revocation:**
   - Reject mismatched `ev.ActorID != actorID` with `ErrProducerForbidden` in `PGStore.InsertAuditV1Batch` (`internal/store/postgres_audit_stream.go`).
   - Close/commit/rollback `tx` before issuing `s.pool` queries (or read through `tx`) in `CommitSourceVersion`, `AcquireOrHeartbeatAgentLease`, and `ReleaseAgentLease`.
   - Replace unsynchronized global `goose.SetBaseFS`/`SetDialect`/`UpContext` in `RunMigrations` (`internal/store/migrations.go`) with concurrency-safe `goose.NewProvider` (with `goose.WithAllowOutofOrder(true)` and `goose.WithDisableGlobalRegistry(true)`).
   - Add `defer pgStore.Close()` right after `store.NewPGStore(pool)` in `cmd/ctx-serve/main.go`.
   - Add `InsertOpts() river.InsertOpts` with `UniqueOpts` (`ByPeriod: 30 * time.Second`) to `SyncAllArgs` in `internal/jobs/sync_worker.go`.
   - Populate `presentPaths` (and `baselineSlugs`/`activeSpecSlugs`) in `internal/sources/git/sync.go` only after passing `matchesAllowlist` and `!ignorer.Match`, so `.ctxignore` and allowlist exclusions trigger revocation while secret-blocked files remain protected from false revocation.

## Boundaries & Constraints

- **Always:** Keep pure Go 1.26+, single `go.mod`, two binaries (`cmd/ctx` and `cmd/ctx-serve`), PostgreSQL 17 with `pgx/v5`, `goose/v3`, `river`, and native `git` via `os/exec`. Keep all new `internal/store/*_test.go` tests on `openIsolatedPostgresStore` (respecting `TestMemoryStoreGuardrail`) and all tests hermetic (`t.TempDir()`, no host `~/.ctx` or `.worktrees/`). Preserve the OpenViking AGPL-3.0 HTTP/MCP boundary and C3 import boundaries in `openspec/architecture.yaml`.
- **Ask First:** Any SQL schema migration changes (none are needed for this change) or changes to HTTP/OpenAPI/MCP contracts.
- **Never:** Modify `internal/api/*`, `internal/mcp/*`, `internal/contextpack/*`, `internal/openviking/*`, `internal/harness/*`, `cmd/ctx/*`, or `cmd/ctx-serve/downloads.go`. Never log raw PII, credentials, or secrets.

## Non-Goals

- Changing HTTP/REST API handlers, Huma schemas, OpenAPI output, Web UI templates, or MCP tools.
- Adding new SQL migrations or modifying existing PostgreSQL table schemas.
- Changing `MemoryStore.InsertAuditV1Batch` normative vector behavior relied upon by `internal/api/reliability_protocol_test.go`.
- Refactoring unrelated connector fetchers (`owa`, `achat`, `jira` HTTP clients) beyond title sanitization at the ingestion boundary in `connectors_worker.go` and `confluence/client.go`.
