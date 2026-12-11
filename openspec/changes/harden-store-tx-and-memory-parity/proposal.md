---
wave: 2
owned_paths:
  - internal/store/tasks_sessions_postgres.go
  - internal/store/tasks_sessions_memory.go
  - internal/store/action_pages_postgres.go
  - internal/store/action_pages_memory.go
  - internal/store/task_mail_postgres.go
  - internal/store/task_mail_memory.go
  - internal/store/task_subscriptions_postgres.go
  - internal/store/workflow_inbox.go
  - internal/store/workflow_storage.go
  - internal/store/project_task.go
  - internal/store/postgres_recovery.go
  - internal/store/postgres_reliability.go
  - internal/store/handoffs_postgres.go
  - internal/store/handoffs_memory.go
  - internal/store/handoffs_test.go
---
# Proposal: harden-store-tx-and-memory-parity

## Why

Multi-write store paths and backend parity between `PGStore` (PostgreSQL 17) and `MemoryStore` currently have atomicity, error-handling, and behavioral gaps that can leave partial state on failure or cause divergent behavior between unit tests and production PostgreSQL:

1. **Non-atomic multi-write paths and swallowed errors in `PGStore`:**
   - `PGStore.CreateTask` (`internal/store/tasks_sessions_postgres.go`) runs actor validation, task insert, proposal linking (with a best-effort compensating `DELETE`), material pin insertion, and participant subscription upserts outside a transaction. A failure mid-sequence can leave orphan tasks or missing pins/subscriptions.
   - `PGStore.CreateActionPage` (`internal/store/action_pages_postgres.go`) runs parent lookup, idempotency/dedup checks, page insert, and participant subscription upserts outside a transaction.
   - `PGStore.CreateRecoverySnapshot` (`internal/store/postgres_recovery.go`) closes `mRows` and `sRows` without checking `mRows.Err()` / `sRows.Err()` and discards `json.Marshal` errors (`valBytes, _ = json.Marshal(it.Value)`), risking silently truncated or corrupt snapshots.
   - `PGStore.CommitSourceVersion` (`internal/store/postgres_reliability.go`) discards errors in the `TransitionKey` deduplication path (`getURIOwnershipTx`, `tx.Commit`, `GetMaterial`, `GetSpecByRepoSlug`), which can return `Deduplicated: true, Material: nil, err: nil` on database errors.
2. **Wave 1-3 `PGStore` vs `MemoryStore` drift:**
   - `MemoryStore` does not auto-subscribe human participants in `CreateTask`, `UpdateTask`, `CreateActionPage`, or `WriteWorkflow`, and `canActorViewTaskLocked` ignores `m.taskSubscriptions`. Conversely, `PGStore.ResolveProjectTask` does not auto-subscribe the creating actor.
   - `MemoryStore.CreateTask` does not set `m.proposals[id].TaskUUID`, `MemoryStore` does not sync `m.pins` when `PinnedURIs` is set or updated, and `MemoryStore.SetTaskMessageActionPage`/`GetTaskMessage`/`ListTaskMessages` do not maintain or resolve `actionPages[id].ParentMessageID`.
   - `PGStore.LinkProposalTask` returns `ErrConflict` even when the proposal row does not exist (`ErrNotFound` in `MemoryStore`), and `PGStore.PostTaskMessage` omits `loadMessageActionPageID` on idempotent replay.
   - `MemoryStore.MyProjectAssignments` scans `m.projectTasks` instead of `m.tasks` by `ProjectKey` and omits `PGStore`'s empty-coverage filter (`status != "accepted" || len(a.Coverage) == 0`).
3. **Handoff and clock parity drift:**
   - `MemoryStore.AcceptTaskHandoff` transfers leases without calling `m.upsertAgentSessionLocked`, allowing cross-actor session hijacking that `PGStore` rejects with `ErrConflict`.
   - `PGStore.AcceptTaskHandoff` returns a partial `UPDATE ... RETURNING` projection of `contracts.Task`, dropping `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount`, and `ProposalsCount`.
   - `handoffs_postgres.go` and `task_mail_postgres.go` call `time.Now().UTC()` directly instead of `s.nowUTC()`, bypassing `SetClock` in deterministic tests.

## What Changes

1. **PGStore transactional atomicity, cursor/serialization error checks, and dedup error propagation:**
   - Wrap `PGStore.CreateTask` and `PGStore.CreateActionPage` in single `pgx.Tx` transactions using `s.q.WithTx(tx)`, inlining proposal linking inside `CreateTask`'s transaction without compensating `DELETE`, and committing pins and participant subscriptions atomically.
   - Check `mRows.Err()` and `sRows.Err()` before closing cursors and propagate `json.Marshal` errors in `PGStore.CreateRecoverySnapshot`.
   - Propagate all errors in `PGStore.CommitSourceVersion`'s deduplication path (`getURIOwnershipTx`, event read/unmarshal, `tx.Commit`, `GetMaterial`, `GetSpecByRepoSlug`).
2. **Wave 1-3 `PGStore` vs `MemoryStore` parity:**
   - Add `ensureHumanTaskSubscriptionLocked` to `MemoryStore` (`CreateTask`, `UpdateTask`, `CreateActionPage`, `WriteWorkflow`, `AcceptTaskHandoff`), check `m.taskSubscriptions` in `canActorViewTaskLocked`, and call `ensureHumanTaskSubscription` in `PGStore.ResolveProjectTask`.
   - Align proposal-task FKs (`m.proposals[id].TaskUUID` on `MemoryStore.CreateTask`, `ErrNotFound` vs `ErrConflict` in `PGStore.LinkProposalTask`), task pin sync (`m.pins` on `PinnedURIs` create/update in `MemoryStore`), and message-page FKs (`actionPages[id].ParentMessageID` in `MemoryStore.SetTaskMessageActionPage`/`GetTaskMessage`/`ListTaskMessages` and `loadMessageActionPageID` on `PGStore.PostTaskMessage` idempotent replay).
   - Update `MemoryStore.MyProjectAssignments` to scan `m.tasks` by `t.ProjectKey` and apply `PGStore`'s empty-coverage filter (`status != "accepted" || len(a.Coverage) == 0`).
3. **Handoff and clock parity:**
   - Call `m.upsertAgentSessionLocked` in `MemoryStore.AcceptTaskHandoff` before mutating state so session ownership conflicts return `ErrConflict` atomically.
   - Reload full `contracts.Task` via `taskSelectBase` inside `PGStore.AcceptTaskHandoff`'s transaction.
   - Replace `time.Now().UTC()` with `s.nowUTC()` in `handoffs_postgres.go` and `task_mail_postgres.go`.

## Boundaries & Constraints

- **Always:**
  - Pure Go 1.26+ in `internal/store`, PostgreSQL 17 via `jackc/pgx/v5` and `dbgen` (`sqlc`), zero new runtime dependencies or SQL migrations.
  - Comply with `TestMemoryStoreGuardrail`: do NOT add `NewMemoryStore(` to any non-allowlisted `internal/store/*_test.go` file and do NOT exceed `maxMemoryStoreProdFiles` (12); place new `MemoryStore` and `PGStore` tests in allowlisted `internal/store/handoffs_test.go` (using `TestPGStore...` names for PostgreSQL 17 tests so `make test-postgres` executes them).
  - Comply with `TestSQLCAdoptionRemainingTablesFitness`: keep `action_pages_postgres.go` and `task_mail_postgres.go` free of manual DML (`INSERT INTO `, `UPDATE action_pages`, `UPDATE task_messages`, `DELETE FROM `) and preserve both `pg_advisory_xact_lock` calls in `task_mail_postgres.go`.
  - Keep all code edits strictly within the 15 `owned_paths` listed in frontmatter.
  - Zero-PII logging and fail-closed error propagation.
- **Ask First:**
  - Any schema migration, `sqlc` query change, public `store.Repository` signature change, or modification to `memory_store_guard_test.go` or `internal/store/adrs_postgres.go`.
- **Never:**
  - Touch `internal/store/adrs_postgres.go` (owned by another Wave 2 change) or any file outside `owned_paths`.
  - Bypass SDD phase gates or weaken existing guardrail or PostgreSQL integration tests.

## Non-Goals

- Adding new SQL migrations or modifying `internal/store/schema/schema.sql` or `dbgen`.
- Modifying ADR storage (`internal/store/adrs_postgres.go`), HTTP handlers (`internal/api/`), or CLI commands (`cmd/`).
- Changing `TestMemoryStoreGuardrail` allowlists or `maxMemoryStoreProdFiles`.
