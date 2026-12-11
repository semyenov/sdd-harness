# Capability: data-model

## ADDED Requirements

### Requirement: Atomic Multi-Write Transactions for Task Creation
`PGStore.CreateTask` SHALL execute active assignee validation, automatic `ticket_key` allocation, task insertion, optional proposal-task linking, `task_material_pins` insertion, and participant `task_subscriptions` upserts (`created_by` and `assignee_actor_id`) within a single `pgx.Tx` using `s.q.WithTx(tx)`. `PGStore.CreateTask` MUST NOT rely on a post-insert compensating `DELETE` for proposal linking; if any write in the sequence fails, the transaction MUST roll back so no partial task, pin, or subscription rows persist.

#### Scenario: CreateTask rolls back task, pins, and subscriptions on proposal link failure
- **GIVEN** a PostgreSQL 17 database with an active actor `dev-1`, a confirmed material with `viking_uri = "viking://resources/docs/tx.md"`, and a proposal `P1` already linked to an existing task `T0` (or a nonexistent proposal ID)
- **WHEN** `PGStore.CreateTask` is called with `CreatedBy = "dev-1"`, `PinnedURIs = ["viking://resources/docs/tx.md"]`, and `SourceProposalID = P1` (or the nonexistent proposal ID)
- **THEN** `PGStore.CreateTask` returns `ErrConflict` for the already-linked proposal and `ErrNotFound` for the missing proposal, and zero new rows exist in `tasks`, `task_material_pins`, or `task_subscriptions` for the aborted task

### Requirement: Fail-Closed Cursor and Serialization Error Propagation in Recovery Snapshots
When capturing `materials` and `specs` inside `PGStore.CreateRecoverySnapshot`, the store SHALL check `mRows.Err()` and `sRows.Err()` before closing each cursor and MUST return any cursor iteration error without committing the snapshot transaction. When serializing present recovery item payloads for `recovery_snapshot_items`, `PGStore.CreateRecoverySnapshot` MUST propagate `json.Marshal` errors and roll back the transaction rather than ignoring marshaling failures.

#### Scenario: CreateRecoverySnapshot propagates cursor and marshal errors
- **GIVEN** a `PGStore` recovery snapshot operation where either cursor iteration terminates with an error or a recovery item value cannot be serialized with `json.Marshal`
- **WHEN** `PGStore.CreateRecoverySnapshot` (or its item serialization helper) runs
- **THEN** the error is returned fail-closed and no committed `recovery_snapshots`, `recovery_leases`, or `recovery_snapshot_items` rows are left behind

### Requirement: Fail-Closed Error Propagation on Deduplicated Source Version Commits
When `PGStore.CommitSourceVersion` detects an existing `publication_intents` row matching `in.TransitionKey`, it SHALL propagate errors returned by `getURIOwnershipTx`, event row lookup/JSON unmarshaling (excluding `pgx.ErrNoRows`), `tx.Commit`, `GetMaterial`, and (when `in.SpecSlug != ""`) `GetSpecByRepoSlug` instead of discarding those errors and returning `Deduplicated: true` with nil entities.

#### Scenario: CommitSourceVersion deduplication path propagates store errors
- **GIVEN** a PostgreSQL 17 database containing a `publication_intents` row for `transition_key = "k-dedup"` whose referenced `uri_ownership` row, material, or requested spec lookup fails (or whose transaction context is canceled before commit/read)
- **WHEN** `PGStore.CommitSourceVersion` is called with `TransitionKey = "k-dedup"`
- **THEN** `PGStore.CommitSourceVersion` returns a non-nil error and a nil `*AtomicIngestResult` rather than silently returning `Deduplicated: true` with a nil `Material` or `Spec`

### Requirement: Wave 1-3 MemoryStore and PGStore Parity for Subscriptions, Foreign Keys, Pins, and Project Assignments
`MemoryStore` and `PGStore` SHALL maintain parity across Wave 1-3 data-model behaviors:
- `MemoryStore` SHALL auto-subscribe human participants via `ensureHumanTaskSubscriptionLocked` in `CreateTask` (`created_by`, `assignee_actor_id`), `UpdateTask` (`assignee_actor_id`), and `WriteWorkflow` (assignment assignees and pending reviewer), and `MemoryStore.canActorViewTaskLocked` SHALL grant restricted visibility when the actor has a subscription in `m.taskSubscriptions[taskID]`.
- `PGStore.ResolveProjectTask` SHALL auto-subscribe the creating actor via `ensureHumanTaskSubscription` inside its transaction.
- `MemoryStore.CreateTask` with `SourceProposalID` SHALL set `m.proposals[id].TaskUUID` to the new task ID, and `PGStore.LinkProposalTask` SHALL return `ErrNotFound` when the proposal or task does not exist and `ErrConflict` when already linked to a different task or proposal.
- `MemoryStore` SHALL synchronize `m.pins[taskID]` with matching seeded materials whenever `PinnedURIs` is provided on `CreateTask` or updated via `UpdateTask`.
- `MemoryStore.MyProjectAssignments` SHALL scan `m.tasks` by `t.ProjectKey` (not solely `m.projectTasks`), include assignments matching `a.Assignee == actor && a.Status != "withdrawn" && (a.Status != "accepted" || len(a.Coverage) == 0)`, and mark empty-coverage items via `markUnknownCoverage()`, matching `PGStore.MyProjectAssignments`.

#### Scenario: Participant auto-subscriptions and ACL parity across MemoryStore and PGStore
- **GIVEN** active actors `dev-1`, `dev-2`, `dev-3`, and `outsider`
- **WHEN** a task is created by `dev-1`, updated to assign `dev-2`, updated via `WriteWorkflow` with reviewer `dev-3`, and queried for restricted messages and action pages with `EnforceACL = true`, and a project task is created via `PGStore.ResolveProjectTask` by `dev-1`
- **THEN** `dev-1`, `dev-2`, and `dev-3` appear in `ListTaskSubscriptions` and can view restricted task messages/action pages in `MemoryStore`, an explicitly subscribed actor via `UpsertTaskSubscription` can also view restricted items while `outsider` cannot, and `PGStore.ResolveProjectTask` records `dev-1@human` in `task_subscriptions`

#### Scenario: Proposal link ErrNotFound vs ErrConflict, proposal TaskUUID, and pin sync parity
- **GIVEN** a seeded proposal `P1`, a seeded confirmed material `M1` with `viking_uri = "viking://resources/docs/pin.md"`, and a task `T1`
- **WHEN** `MemoryStore.CreateTask` links `SourceProposalID = P1` and `PinnedURIs = [M1.VikingURI]`, `MemoryStore.UpdateTask` updates `PinnedURIs` to `[]`, and `PGStore.LinkProposalTask` is called first with a nonexistent proposal ID and then with a proposal already linked to another task
- **THEN** `MemoryStore.GetProposal(P1).TaskUUID` equals `T1.ID`, `MemoryStore.TaskPins(T1.ID)` contains `M1` after create and is empty after update, and `PGStore.LinkProposalTask` returns `ErrNotFound` for the missing proposal and `ErrConflict` for the already-linked proposal

#### Scenario: MyProjectAssignments scans tasks by ProjectKey and keeps empty-coverage accepted items
- **GIVEN** a task created directly with `ProjectKey = "alpha"` (without calling `ResolveProjectTask`) and a workflow containing an `accepted` assignment with empty coverage, an `accepted` assignment with non-empty coverage, a `pending` assignment, and a `withdrawn` assignment for `dev-1`
- **WHEN** `MyProjectAssignments(ctx, "alpha", "dev-1")` is called on both `MemoryStore` and `PGStore`
- **THEN** both backends return the `pending` assignment and the empty-coverage `accepted` assignment (with unknown coverage marked) and exclude the covered `accepted` and `withdrawn` assignments
