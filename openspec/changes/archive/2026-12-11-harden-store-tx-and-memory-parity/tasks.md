# Tasks: harden-store-tx-and-memory-parity

## Slice 1: PGStore Transactional Atomicity, Recovery Cursor Checks, and Dedup Error Propagation

- [x] **1.1 Wrap `PGStore.CreateTask` in a single `pgx.Tx`**
  - Update `internal/store/tasks_sessions_postgres.go` and `internal/store/task_subscriptions_postgres.go`: execute active actor validation, auto ticket key allocation, task insert, inlined `linkProposalTaskTx` (removing compensating `DELETE`), `task_material_pins` insert, and `ensureHumanTaskSubscription` via `s.q.WithTx(tx)` in one transaction.
- [x] **1.2 Wrap `PGStore.CreateActionPage` in a single `pgx.Tx`**
  - Update `internal/store/action_pages_postgres.go`: run parent lookup, idempotency/dedup checks, `InsertActionPage`, and `ensureHumanTaskSubscription` via `s.q.WithTx(tx)` without manual DML; explicitly rollback `tx` before `23505` unique-conflict fallback lookups.
- [x] **1.3 Check `rows.Err()` and marshal errors in `PGStore.CreateRecoverySnapshot`**
  - Update `internal/store/postgres_recovery.go`: check `mRows.Err()` and `sRows.Err()` before closing cursors and propagate `json.Marshal` errors via a testable helper instead of discarding them.
- [x] **1.4 Propagate errors in `PGStore.CommitSourceVersion` deduplication path**
  - Update `internal/store/postgres_reliability.go`: propagate errors from `getURIOwnershipTx`, event lookup/unmarshal, `tx.Commit`, `GetMaterial`, and `GetSpecByRepoSlug` instead of returning `Deduplicated: true, Material: nil, err: nil`.

## Slice 2: Wave 1-3 `PGStore` vs `MemoryStore` Parity

- [x] **2.1 Align participant auto-subscriptions and ACL visibility**
  - Add `ensureHumanTaskSubscriptionLocked` in `internal/store/tasks_sessions_memory.go` and invoke it in `MemoryStore.createTaskLocked`, `MemoryStore.UpdateTask`, `MemoryStore.CreateActionPage` (`action_pages_memory.go`), `MemoryStore.WriteWorkflow` (`workflow_storage.go`), and `MemoryStore.AcceptTaskHandoff` (`handoffs_memory.go`).
  - Update `MemoryStore.canActorViewTaskLocked` (`action_pages_memory.go`) to check `m.taskSubscriptions`.
  - Call `s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, actor)` in `PGStore.ResolveProjectTask` (`project_task.go`).
- [x] **2.2 Align proposal/task FKs, task pins, and message/action-page links**
  - Set `m.proposals[id].TaskUUID` on `MemoryStore.CreateTask` and sync `m.pins` when `PinnedURIs` is set or updated (`tasks_sessions_memory.go`).
  - Distinguish missing proposal/task (`ErrNotFound`) vs already-linked (`ErrConflict`) in `PGStore.LinkProposalTask` (`task_subscriptions_postgres.go`).
  - Set `actionPages[id].ParentMessageID` in `MemoryStore.SetTaskMessageActionPage` and `PostTaskMessage`, and resolve `ActionPageID` from `m.actionPages` in `GetTaskMessage`, `ListTaskMessages`, and idempotent replay (`task_mail_memory.go`).
  - Populate `ActionPageID` via `loadMessageActionPageIDTx` on `PGStore.PostTaskMessage` idempotent replay (`task_mail_postgres.go`).
- [x] **2.3 Align `MemoryStore.MyProjectAssignments` with `PGStore`**
  - Update `internal/store/workflow_inbox.go`: scan `m.tasks` by `t.ProjectKey`, include assignments where `status != "withdrawn" && (status != "accepted" || len(a.Coverage) == 0)`, and call `markUnknownCoverage()` when coverage is empty.

## Slice 3: Handoff & Injectable Clock Parity

- [x] **3.1 Enforce session ownership and full task reload on `AcceptTaskHandoff`**
  - Update `internal/store/handoffs_memory.go`: validate and call `m.upsertAgentSessionLocked` before mutating handoff/task/lease state in `AcceptTaskHandoff` so cross-actor session conflicts return `ErrConflict` atomically, and return `m.enrichTaskLocked(t)`.
  - Update `internal/store/handoffs_postgres.go`: reload full `contracts.Task` via `taskSelectBase` inside `AcceptTaskHandoff`'s transaction so `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount`, and `ProposalsCount` are preserved.
- [x] **3.2 Replace `time.Now().UTC()` with `s.nowUTC()` in handoffs and task mail**
  - Update `internal/store/handoffs_postgres.go` and `internal/store/task_mail_postgres.go` to use `s.nowUTC()`.

## Slice 4: Automated Tests & Verification

- [x] **4.1 Add MemoryStore and PostgreSQL 17 tests in `internal/store/handoffs_test.go`**
  - Add allowlisted `MemoryStore` parity tests and isolated `TestPGStore...` integration tests covering every scenario below while keeping `TestMemoryStoreGuardrail` and `TestSQLCAdoptionRemainingTablesFitness` green.

## Scenario -> Test Mapping

| Capability / Scenario | Automated Test | File |
| --- | --- | --- |
| `data-model`: CreateTask rolls back task, pins, and subscriptions on proposal link failure | `TestPGStoreCreateTaskAtomicRollback` | `internal/store/handoffs_test.go` |
| `data-model`: CreateRecoverySnapshot propagates cursor and marshal errors | `TestPGStoreCreateRecoverySnapshotCursorAndMarshalErrors` | `internal/store/handoffs_test.go` |
| `data-model`: CommitSourceVersion deduplication path propagates store errors | `TestPGStoreCommitSourceVersionDedupErrorPropagation` | `internal/store/handoffs_test.go` |
| `data-model`: Participant auto-subscriptions and ACL parity across MemoryStore and PGStore | `TestMemoryStoreWave1To3SubscriptionAndACLParity`, `TestPGStoreResolveProjectTaskSubscribesActor` | `internal/store/handoffs_test.go` |
| `data-model`: Proposal link ErrNotFound vs ErrConflict, proposal TaskUUID, and pin sync parity | `TestMemoryStoreProposalFKAndPinSyncParity`, `TestPGStoreLinkProposalTaskNotFoundVsConflict` | `internal/store/handoffs_test.go` |
| `data-model`: MyProjectAssignments scans tasks by ProjectKey and keeps empty-coverage accepted items | `TestMemoryStoreMyProjectAssignmentsParity`, `TestPGStoreMyProjectAssignmentsParity` | `internal/store/handoffs_test.go` |
| `action-pages`: CreateActionPage commits page and participant subscriptions atomically and handles concurrent dedup | `TestPGStoreCreateActionPageAtomicAndDedup`, `TestMemoryStoreCreateActionPageAutoSubscribes` | `internal/store/handoffs_test.go` |
| `action-pages`: SetTaskMessageActionPage and idempotent PostTaskMessage resolve ActionPageID across backends | `TestMemoryStoreMessageActionPageResolutionParity`, `TestPGStorePostTaskMessageIdempotentReplayActionPageID` | `internal/store/handoffs_test.go` |
| `tasks-and-agent-mail`: AcceptTaskHandoff rejects cross-actor session hijack atomically and returns full task metadata | `TestMemoryStoreAcceptHandoffSessionConflictAtomic`, `TestPGStoreAcceptHandoffReloadsFullTask` | `internal/store/handoffs_test.go` |
| `tasks-and-agent-mail`: Handoffs and task mail honor injected PGStore clock | `TestPGStoreHandoffAndMailInjectableClock` | `internal/store/handoffs_test.go` |

## Verification

- [x] Run `go test -race -v ./internal/store` (confirming `TestMemoryStoreGuardrail`, `TestSQLCAdoptionRemainingTablesFitness`, and all new MemoryStore tests pass).
- [x] Run disposable PostgreSQL 17 verification: `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` and remove temporary container.
- [x] Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
