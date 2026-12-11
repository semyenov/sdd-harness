# Design: harden-store-tx-and-memory-parity

## Architecture

This change operates exclusively inside the existing `store` C3 component (`internal/store`) without modifying `openspec/architecture.yaml`, SQL migrations, `dbgen` generated files, or `store.Repository` method signatures. All behavioral changes tighten transactional atomicity, fail-closed error handling, and `PGStore` / `MemoryStore` parity across the 15 owned files.

### 1. Transactional Multi-Write Atomicity & Fail-Closed Error Propagation (`PGStore`)

#### `PGStore.CreateTask` (`internal/store/tasks_sessions_postgres.go`, `internal/store/task_subscriptions_postgres.go`)
- Validate inputs (UUID parsing, `ProjectKey` validation, `PrimaryRepoID` lookup if needed) and begin a single `pgx.Tx` with `defer func() { _ = tx.Rollback(ctx) }()` and `qtx := s.q.WithTx(tx)`.
- Inside `tx`:
  1. Validate active assignee via `s.ensureActiveActorTx(ctx, tx, assignee)` when `assignee != ""`.
  2. Allocate auto `ticket_key` using `tx` (`nextAutoTicketKeyTx(ctx, tx, projectKey)`) when `ticketKey == ""`.
  3. Execute `INSERT INTO tasks (...)` on `tx` (mapping `23505` -> `ErrConflict`, `23503` -> `ErrNotFound`).
  4. If `sourceProposalID != ""`, call shared helper `s.linkProposalTaskTx(ctx, tx, qtx, sourceProposalID, taskUUID)` inside the same transaction. Remove the compensating `DELETE FROM tasks WHERE id = $1` hack because `tx.Rollback` rolls back the task insert atomically on any failure.
  5. If `len(uris) > 0`, insert matching rows into `task_material_pins` using `tx`.
  6. Upsert human task subscriptions for `in.CreatedBy` and distinct `assignee` using `s.ensureHumanTaskSubscription(ctx, qtx, taskUUID, ...)`.
  7. Reload the created task via `scanTaskRow(tx.QueryRow(ctx, taskSelectBase+` WHERE t.id = $1`, taskUUID).Scan)` (or read via `s.GetTask` after `tx.Commit`), then call `tx.Commit(ctx)`.

#### `PGStore.CreateActionPage` (`internal/store/action_pages_postgres.go`)
- Normalize and validate `page` and marshal `options_json` / `sources_json` before opening `tx`.
- Begin `tx` with `defer func() { _ = tx.Rollback(ctx) }()` and `qtx := s.q.WithTx(tx)`.
- Inside `tx` (using `qtx` exclusively to satisfy `TestSQLCAdoptionRemainingTablesFitness` with zero manual DML):
  1. If `page.ParentMessageID != ""`, check `qtx.GetTaskMessageParentInfo(ctx, parsedParent)`, verify `parentInfo.TaskID.String() == page.TaskID`, and inherit `AudienceRestricted` before recomputing `page.ContentSHA256`.
  2. Run idempotency lookup (`qtx.GetActionPageByIdempotency`), open target dedup (`qtx.FindOpenActionPageByTarget`), and non-signoff dedup (`qtx.FindOpenActionPageByDedup`) inside `tx`.
  3. Insert page via `qtx.InsertActionPage`.
     - If PostgreSQL returns `23505` unique violation: call `_ = tx.Rollback(ctx)` BEFORE running fallback dedup lookups on `s.pool` (`s.GetActionPageByIdempotency`, `s.findOpenActionPageByTarget`, `s.findOpenActionPageByDedup`) to avoid aborted-transaction errors and `MaxConns=1` deadlocks.
     - If PostgreSQL returns `23503` FK violation: return `ErrNotFound`.
  4. If `taskUUID != nil`, call `s.ensureHumanTaskSubscription(ctx, qtx, *taskUUID, page.CreatedBy)` and (if distinct non-empty) `s.ensureHumanTaskSubscription(ctx, qtx, *taskUUID, *recipientPtr)`.
  5. Load the stored row via `qtx.GetActionPageByID(ctx, pageUUID)` and commit `tx` (`if err := tx.Commit(ctx); err != nil { return ActionPage{}, false, err }`).

#### `PGStore.CreateRecoverySnapshot` (`internal/store/postgres_recovery.go`)
- After the `mRows.Next()` loop, check `if err := mRows.Err(); err != nil { mRows.Close(); return nil, err }` before calling `mRows.Close()`.
- After the `sRows.Next()` loop, check `if err := sRows.Err(); err != nil { sRows.Close(); return nil, err }` before calling `sRows.Close()`.
- Extract or invoke a helper `marshalRecoveryItemValue(it RecoveryItem) ([]byte, error)` that marshals `it.Value` when `it.State == "present"` and returns any `json.Marshal` error instead of ignoring it with `_`.

#### `PGStore.CommitSourceVersion` (`internal/store/postgres_reliability.go`)
- In the `in.TransitionKey != ""` deduplication branch:
  1. `own, err := s.getURIOwnershipTx(ctx, tx, intent.VikingURI)`: propagate any error where `err != nil && !errors.Is(err, ErrNotFound)` (and if `errors.Is(err, ErrNotFound)`, return `ErrNotFound` or keep non-nil error fail-closed because a persisted `publication_intents` row must not silently hide a missing/broken ownership query; specifically propagate any `err != nil` from `getURIOwnershipTx`).
  2. Event lookup on `events WHERE transition_key = $1`: propagate any query error other than `pgx.ErrNoRows`, and propagate any `json.Unmarshal(payloadRaw, &evRec.Payload)` error when `len(payloadRaw) > 0`.
  3. `if err := tx.Commit(ctx); err != nil { return nil, err }`.
  4. `mat, err := s.GetMaterial(ctx, intent.MaterialID)`: if `err != nil`, return `nil, err`.
  5. If `in.SpecSlug != ""`: `sp, err = s.GetSpecByRepoSlug(ctx, strings.TrimSpace(in.SpecRepoName), in.SpecSlug)`: if `err != nil`, return `nil, err`.

### 2. Wave 1-3 `PGStore` vs `MemoryStore` Parity

#### Participant Subscriptions & ACL
- Add helper `func (m *MemoryStore) ensureHumanTaskSubscriptionLocked(taskID, actorID string, now time.Time)` in `internal/store/tasks_sessions_memory.go`:
  - Trims `actorID`; returns immediately if `taskID == ""` or `actorID == ""`.
  - When `len(m.actors) > 0`, skips actors absent from `m.actors` (matching `PGStore` `syncTaskAssignmentsTx`'s `FROM actors a WHERE a.id = $2`).
  - Initializes `m.taskSubscriptions` / `m.taskSubscriptions[taskID]` if nil and inserts `TaskSubscription{TaskID: taskID, SubscriberAddress: actorID + "@human", SubscriberKind: contracts.MailRecipientHuman, ActorID: actorID, Source: TaskSubscriptionSourceAuto, CreatedAt: now}` if not already present (preserving existing `manual` source).
- Call `m.ensureHumanTaskSubscriptionLocked` from:
  - `MemoryStore.createTaskLocked` (`tasks_sessions_memory.go`) for `in.CreatedBy` and `assigneeID`.
  - `MemoryStore.UpdateTask` (`tasks_sessions_memory.go`) for `t.AssigneeActorID`.
  - `MemoryStore.CreateActionPage` (`action_pages_memory.go`) when `stored.TaskID != ""` for `stored.CreatedBy` and `stored.RecipientActorID`.
  - `MemoryStore.WriteWorkflow` (`workflow_storage.go`) by decoding the persisted workflow `raw` and subscribing `w.Pending.Reviewer` and each `a.Assignee` in `w.Assignments`.
  - `MemoryStore.AcceptTaskHandoff` (`handoffs_memory.go`) for `h.ToActorID`.
- Update `MemoryStore.canActorViewTaskLocked` (`action_pages_memory.go`) to also check `m.taskSubscriptions[taskID]`: return `true` if any subscription in `m.taskSubscriptions[taskID]` has `strings.TrimSpace(sub.ActorID) == actorID`.
- Update `PGStore.ResolveProjectTask` (`project_task.go`): inside the transaction, parse `localID` to UUID and call `s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, actor)` before `tx.Commit(ctx)` when `actor != ""`.

#### Single-Direction Foreign Keys, Pins, and Idempotent Replay Parity
- **`MemoryStore.createTaskLocked` (`tasks_sessions_memory.go`)**:
  - When `sourceProposalID != ""`: check `pr, ok := m.proposals[sourceProposalID]` (`ErrNotFound` if missing), reject with `ErrConflict` if `pr.TaskUUID != ""` or another task already references `sourceProposalID`, and set `pr.TaskUUID = id; m.proposals[sourceProposalID] = pr`.
- **`MemoryStore` pins sync (`tasks_sessions_memory.go`)**:
  - Add helper `m.syncTaskPinsFromURIsLocked(taskID string, uris []string, replace bool)`:
    - On `replace == true` (`UpdateTask` when `in.PinnedURIs != nil`), reset `m.pins[taskID] = map[string]PinnedMaterial{}`.
    - For each URI in `uris`, find matching materials in `m.materials` with `mat.VikingURI == uri && mat.CurrentVersionID != ""` and upsert `PinnedMaterial{ID: mat.ID, Title: mat.Title, SHA: mat.BlobSHA256, Source: mat.ExternalKey, Version: mat.SourceVersion, Body: mat.BodyText}` into `m.pins[taskID]`.
    - Preserve `t.PinnedURIs` on `contracts.Task` so existing callers/tests passing URIs before material seeding remain backward compatible, while `TaskPins` and `PinsCount` stay synchronized with `PinnedURIs`.
- **`PGStore.LinkProposalTask` (`task_subscriptions_postgres.go`)**:
  - Extract `linkProposalTaskTx(ctx context.Context, tx pgx.Tx, qtx *dbgen.Queries, proposalID string, taskUUID uuid.UUID) error`.
  - Execute `nProp, err := qtx.LinkProposalTaskProposal(...)`. On `23503`, return `ErrNotFound`.
  - When `nProp == 0`: query `SELECT EXISTS(SELECT 1 FROM proposals WHERE id = $1)` on `tx`. If false, return `fmt.Errorf("proposal %q: %w", proposalID, ErrNotFound)`. Also check `SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1)`: if false, return `fmt.Errorf("task %q: %w", taskUUID.String(), ErrNotFound)`. Otherwise return `ErrConflict`.
- **`MemoryStore` message-page link (`task_mail_memory.go`)**:
  - Add helper `m.resolveMessageActionPageIDLocked(msgID string) string`: scans `m.actionPages` for `ap.ParentMessageID == msgID` and picks the latest page ordered by `CreatedAt DESC, ID ASC` (matching `PGStore`'s SQL subquery).
  - In `SetTaskMessageActionPage`: set `page.ParentMessageID = parsedMsg.String(); m.actionPages[parsedPage.String()] = page` (and keep `msg.ActionPageID = parsedPage.String()`).
  - In `PostTaskMessage`: when `msg.ActionPageID != ""`, also set `page.ParentMessageID = msg.ID; m.actionPages[msg.ActionPageID] = page`.
  - In `GetTaskMessage`, `ListTaskMessages`, and `PostTaskMessage` idempotent replay: populate `msg.ActionPageID` via `m.resolveMessageActionPageIDLocked(msg.ID)` when non-empty.
- **`PGStore.PostTaskMessage` (`task_mail_postgres.go`)**:
  - Add `loadMessageActionPageIDTx(ctx context.Context, q interface{ QueryRow(context.Context, string, ...any) pgx.Row }, msgID uuid.UUID) string` and call it on both idempotent replay branches inside `PostTaskMessage` (before the lock and under the advisory lock) so `existing.ActionPageID` matches `GetTaskMessage` and `getTaskMessageByIdempotency`.
- **`MemoryStore.MyProjectAssignments` (`workflow_inbox.go`)**:
  - Iterate `m.tasks` where `strings.EqualFold(t.ProjectKey, project)` instead of `m.projectTasks`.
  - Decode `m.workflows[t.ID]` and include each assignment `a` where `a.Assignee == actor && a.Status != "withdrawn" && (a.Status != "accepted" || len(a.Coverage) == 0)`.
  - If `len(a.Coverage) == 0`, call `a.markUnknownCoverage()`, matching `PGStore.MyProjectAssignments`.
  - Sort by `(Ticket, Assignment.ID)` ascending.

### 3. Handoff & Clock Parity

- **`MemoryStore.AcceptTaskHandoff` (`handoffs_memory.go`)**:
  - Compute lease transfer branch BEFORE mutating `m.taskHandoffs`, `m.tasks`, `m.taskSubscriptions`, or `m.agentLeases`.
  - When transferring lease (`cleanSession != "" && actingActorID == h.ToActorID`), call `m.upsertAgentSessionLocked(AgentSession{ID: cleanSession, ActorID: h.ToActorID, AgentKind: cleanAgent, RepoName: lease.RepoName, WorktreeKey: h.WorktreeKey, Status: AgentSessionStatusActive}, now)` first. If it returns `ErrConflict` (session owned by another actor), abort immediately without modifying handoff, task, subscriptions, or lease.
  - Use `m.ensureHumanTaskSubscriptionLocked(t.ID, h.ToActorID, now)` and return `m.enrichTaskLocked(t)` in `res.Task`.
- **`PGStore.AcceptTaskHandoff` (`handoffs_postgres.go`)**:
  - Run `UPDATE tasks SET assignee_actor_id = $2, revision = revision + 1, updated_at = $3 WHERE id = $1` (returning `ErrNotFound` when `RowsAffected() == 0`).
  - After updating subscriptions and leases, reload full `contracts.Task` inside `tx` using `scanTaskRow(tx.QueryRow(ctx, taskSelectBase+` WHERE t.id = $1`, taskUUID).Scan)` so `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount`, and `ProposalsCount` are populated identically to `GetTask`.
- **Clock parity (`handoffs_postgres.go`, `task_mail_postgres.go`)**:
  - Replace every `time.Now().UTC()` in `handoffs_postgres.go` (`CreateTaskHandoff`, `AcceptTaskHandoff`, `CompleteTaskHandoff`, `DeclineTaskHandoff`) and `task_mail_postgres.go` (`PostTaskMessage` timestamps and hourly quota cutoffs, `UpsertCapabilityMaintainer`) with `s.nowUTC()`.

## Code Map

| File | Responsibility & Expected Change |
| --- | --- |
| `internal/store/tasks_sessions_postgres.go` | Wrap `PGStore.CreateTask` in a single `pgx.Tx` with `s.q.WithTx(tx)`, `nextAutoTicketKeyTx`, inlined `linkProposalTaskTx` (removing compensating `DELETE`), atomic pins and subscriptions |
| `internal/store/tasks_sessions_memory.go` | Add `ensureHumanTaskSubscriptionLocked` and `syncTaskPinsFromURIsLocked`; link `m.proposals[id].TaskUUID` on `createTaskLocked`; auto-subscribe participants and sync `m.pins` on `CreateTask` and `UpdateTask` |
| `internal/store/action_pages_postgres.go` | Wrap `PGStore.CreateActionPage` in a single `pgx.Tx` using `s.q.WithTx(tx)` (no manual DML), rollback before `23505` dedup lookups, commit participant subscriptions atomically |
| `internal/store/action_pages_memory.go` | Call `ensureHumanTaskSubscriptionLocked` in `CreateActionPage` for creator and recipient; check `m.taskSubscriptions` in `canActorViewTaskLocked` |
| `internal/store/task_mail_postgres.go` | Populate `ActionPageID` via `loadMessageActionPageIDTx` on `PostTaskMessage` idempotent replay paths; replace `time.Now().UTC()` with `s.nowUTC()` |
| `internal/store/task_mail_memory.go` | Set `actionPages[id].ParentMessageID` in `SetTaskMessageActionPage` and `PostTaskMessage`; resolve `ActionPageID` from `m.actionPages` in `GetTaskMessage`, `ListTaskMessages`, and idempotent replay |
| `internal/store/task_subscriptions_postgres.go` | Extract `linkProposalTaskTx` and distinguish missing proposal/task (`ErrNotFound`) from already-linked (`ErrConflict`) when `LinkProposalTaskProposal` affects 0 rows |
| `internal/store/workflow_inbox.go` | Update `MemoryStore.MyProjectAssignments` to scan `m.tasks` by `t.ProjectKey`, apply `status != "accepted" || len(a.Coverage) == 0`, and call `markUnknownCoverage()` |
| `internal/store/workflow_storage.go` | Auto-subscribe workflow assignees and pending reviewer via `ensureHumanTaskSubscriptionLocked` in `MemoryStore.WriteWorkflow` |
| `internal/store/project_task.go` | Call `s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, actor)` inside `PGStore.ResolveProjectTask` |
| `internal/store/postgres_recovery.go` | Check `mRows.Err()` and `sRows.Err()` before closing cursors and propagate `json.Marshal` errors in `PGStore.CreateRecoverySnapshot` |
| `internal/store/postgres_reliability.go` | Propagate errors from `getURIOwnershipTx`, event query/unmarshal, `tx.Commit`, `GetMaterial`, and `GetSpecByRepoSlug` in `PGStore.CommitSourceVersion` dedup path |
| `internal/store/handoffs_postgres.go` | Reload full `contracts.Task` via `taskSelectBase` in `AcceptTaskHandoff`; replace `time.Now().UTC()` with `s.nowUTC()` |
| `internal/store/handoffs_memory.go` | Enforce session ownership via `m.upsertAgentSessionLocked` before mutating state in `AcceptTaskHandoff`; reuse `ensureHumanTaskSubscriptionLocked` and `enrichTaskLocked` |
| `internal/store/handoffs_test.go` | Add allowlisted `MemoryStore` parity tests and isolated `PGStore` integration tests (`TestPGStore...`) covering every OpenSpec scenario without violating `TestMemoryStoreGuardrail` |

## Verification Strategy

1. **Guardrail & SQLC Fitness Compliance:**
   - All new `MemoryStore` and `PGStore` tests live in `internal/store/handoffs_test.go` (already in `memoryStoreTestAllowlist` and `owned_paths`), ensuring `TestMemoryStoreGuardrail` passes with zero allowlist modifications.
   - All new PostgreSQL 17 tests are named `TestPGStore...` and use `openIsolatedPostgresStore` / `openIsolatedPostgresStoreWithPool`, ensuring `make test-postgres` (`-run 'Postgres|PGStore'`) executes every one against an isolated PostgreSQL 17 schema and `go test -race ./...` skips cleanly when `SDD_TEST_POSTGRES_DSN` is unset.
   - `TestSQLCAdoptionRemainingTablesFitness` verifies no manual DML is introduced in `action_pages_postgres.go` or `task_mail_postgres.go` and both advisory locks remain intact.
2. **Unit & Race Suite:**
   - `go test -race -v ./internal/store`
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
   - `ctx agent arch check --dir .`
3. **Disposable PostgreSQL 17 Suite:**
   - Spin up disposable `postgres:17` container, run `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres`, verify all `TestPGStore...` and `TestHandoffsMaintainersConsultAndDraftAnswerPostgres` tests pass, and remove the container.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->
- 2026-12-11 (implement / downstream API test alignment): `TestTaskMailUnifiedInboxACLStaleVersionAndGovernanceGuard` (`internal/api/task_mail_test.go:305`) previously used a raw substring check `!strings.Contains(rawThread, createdPage.Page.ID)` that only passed on `MemoryStore` because `MemoryStore.ListTaskMessages` failed to resolve `ActionPageID` from `action_pages.parent_message_id`. With coordinator approval, updated `internal/api/task_mail_test.go` to unmarshal `messages[]` and assert `len(messages) == 2`, `messages[0].ActionPageID == createdPage.Page.ID`, and zero synthetic page-response echo in message bodies. KEEP `MemoryStore` `ActionPageID` resolution matching `PGStore`.

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-11 (Pass 1, Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=4 (1 high, 2 medium, 1 low), defer=2, reject=0`.
  - Addressed `patch` (high): derived `ActionPageID` unconditionally from `m.resolveMessageActionPageIDLocked(msg.ID)` in `MemoryStore` (`GetTaskMessage`, `ListTaskMessages`, `PostTaskMessage` idempotent replay, `canActorViewTaskMessageLocked`) so re-linking an `ActionPage` clears stale `ActionPageID` on the previous parent message.
  - Addressed `patch` (medium): trimmed `in.SpecSlug` in `PGStore.CommitSourceVersion` dedup path (`strings.TrimSpace(in.SpecSlug) != ""`).
  - Addressed `patch` (low): used `m.nowUTC()` in `MemoryStore.CreateActionPage` and auto-subscribed `actor` via `ensureHumanTaskSubscriptionLocked` when binding an existing unbound task in `MemoryStore.ResolveProjectTask`.
  - Addressed `patch` (medium): expanded `internal/store/handoffs_test.go` to cover `ActionPage` re-linking and `PostTaskMessage` with `ActionPageID`, subscription exclusion after rejected `AcceptTaskHandoff` `ErrConflict`, `DeclineTaskHandoff` injected clock, zero-row assertions after failed `CreateRecoverySnapshot`, whitespace `SpecSlug` dedup replay, and concurrent `CreateActionPage` `23505` deduplication.
  - Deferred (2): post-`DeleteTaskSubscription` creator/assignee ACL fallback semantics; non-unique `idx_proposals_task_uuid` concurrent 1:1 constraint requiring a dedicated SQL migration.
