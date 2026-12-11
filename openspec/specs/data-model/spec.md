# Data Model Specification

## Requirements

### Requirement: Targeted Indexes for Hot Query Paths
The PostgreSQL schema SHALL provide indexes for proposals by status and creation time, action pages by parent message, and events by spec ID.

#### Scenario: Migration creates targeted indexes
- GIVEN a PostgreSQL 17 database with prior Goose migrations applied
- WHEN migration `20261210020000_data_model_wave1_indexes_and_acl.sql` is applied
- THEN indexes `idx_proposals_status_created`, `idx_action_pages_parent_msg`, and `idx_events_spec_id` exist in `pg_indexes`.

### Requirement: Full-Text Search Vectors on Task Messages and Action Pages
`task_messages` and `action_pages` SHALL maintain stored generated `search_vec TSVECTOR` columns indexed with GIN, and `ListTaskMessages` and `ListActionPages` SHALL match queries using `search_vec @@ plainto_tsquery('simple', $q)` with a safe substring fallback.

#### Scenario: Search matches via search_vec and preserves substring fallback
- GIVEN a task with a `task_message` and an `action_page` containing Cyrillic and punctuation characters
- WHEN `ListTaskMessages` and `ListActionPages` are called with a full-word or special-character query
- THEN matching records are returned using `search_vec @@ plainto_tsquery('simple', $q)` and substring fallback without regression.

### Requirement: Unified Participant ACL via task_subscriptions
Existing task and action page participants SHALL be backfilled into `task_subscriptions` with `source = 'acl_backfill'`, newly created or updated tasks and action pages SHALL auto-subscribe their participants (`created_by`, `assignee_actor_id`, `recipient_actor_id`), and `ListTaskMessages` and `ListActionPages` SHALL evaluate task-level participant ACL via `task_subscriptions`.

#### Scenario: Task creator and assignee gain restricted visibility via task_subscriptions
- GIVEN a task created by `dev-1` and later assigned to `dev-2` with a `restricted` task message and `restricted` action page
- WHEN `ListTaskMessages` and `ListActionPages` are queried with `EnforceACL=true` for `dev-1` and `dev-2`
- THEN both `dev-1` and `dev-2` have rows in `task_subscriptions` and can see the restricted items, while an unsubscribed non-admin actor `outsider` cannot.

### Requirement: Project Key Stored Directly on Tasks
`tasks` SHALL store `project_key TEXT NOT NULL DEFAULT ''` with unique partial index `uq_tasks_project_ticket_key ON tasks (project_key, ticket_key) WHERE ticket_key <> ''`. Existing mappings in `project_task_keys` SHALL be backfilled into `tasks.project_key`, `project_task_keys` SHALL be dropped, and `LookupProjectTask`, `ResolveProjectTask`, and `UpdateTask` SHALL operate directly on `tasks.project_key`.

#### Scenario: Migration backfills tasks.project_key and drops project_task_keys
- GIVEN a PostgreSQL 17 database with `project_task_keys` rows
- WHEN migration `20261210030000_data_model_wave2_project_key_and_assignments.sql` is applied
- THEN `tasks.project_key` contains the backfilled project keys, `uq_tasks_project_ticket_key` exists, and `project_task_keys` no longer exists.

### Requirement: Normalized task_assignments Table and Indexed Hot Reads
The PostgreSQL schema SHALL provide `task_assignments(task_id, requirement_ref, assignee_actor_id, reviewer_actor_id, status, coverage_json, updated_at)` with indexes `idx_task_assignments_assignee` and `idx_task_assignments_reviewer`. Existing `task_workflows.record->'assignments'` entries SHALL be backfilled into `task_assignments` and workflow participants SHALL be backfilled into `task_subscriptions` with `source = 'acl_backfill'`. `WriteWorkflow` SHALL keep `task_assignments` and `task_subscriptions` synchronized, and `MyProjectAssignments`, `ListTaskMessages`, and `ListActionPages` SHALL query `task_assignments` and `task_subscriptions` without `jsonb_each`.

#### Scenario: Workflow assignments and ACL operate via task_assignments without jsonb_each
- GIVEN a project task with workflow assignments written via `WriteWorkflow`
- WHEN `MyProjectAssignments`, `ListTaskMessages`, and `ListActionPages` are queried for the assignee and reviewer
- THEN `task_assignments` contains the normalized rows, `MyProjectAssignments` returns active assignments for the assignee, and restricted messages/action pages are visible to the assignee and reviewer while hidden from unsubscribed outsiders.

### Requirement: Single-Direction Foreign Key Between Proposals and Tasks
`proposals.task_uuid` (indexed by `idx_proposals_task_uuid`) SHALL be the sole foreign key linking a proposal to its task. `tasks.source_proposal_id` and `uq_tasks_source_proposal_id` SHALL be dropped after backfilling any missing `proposals.task_uuid` values. Store operations (`CreateTask`, `GetTask`, `ListTasks`, `LinkProposalTask`) SHALL read and write the proposal-task link via `proposals.task_uuid`.

#### Scenario: Migration drops tasks.source_proposal_id after backfilling proposals.task_uuid
- GIVEN a PostgreSQL 17 database with a task linked via `tasks.source_proposal_id`
- WHEN migration `20261210040000_data_model_wave3_fk_and_dedup.sql` is applied
- THEN `proposals.task_uuid` contains the task ID, `tasks.source_proposal_id` and `uq_tasks_source_proposal_id` no longer exist, and `GetTask` / `LinkProposalTask` continue to resolve `SourceProposalID` via `proposals.task_uuid`.

### Requirement: Single-Direction Foreign Key Between Task Messages and Action Pages
`action_pages.parent_message_id` (indexed by `idx_action_pages_parent_msg`) SHALL be the sole foreign key linking an action page to its parent task message. `task_messages.action_page_id` SHALL be dropped after backfilling any missing `action_pages.parent_message_id` values. Store operations (`CreateTaskMessage`, `GetTaskMessage`, `ListTaskMessages`, `AttachTaskMessageActionPage`) SHALL resolve and persist the link via `action_pages.parent_message_id`.

#### Scenario: Migration drops task_messages.action_page_id after backfilling action_pages.parent_message_id
- GIVEN a PostgreSQL 17 database with a message linked via `task_messages.action_page_id`
- WHEN migration `20261210040000_data_model_wave3_fk_and_dedup.sql` is applied
- THEN `action_pages.parent_message_id` contains the message ID, `task_messages.action_page_id` no longer exists, and `GetTaskMessage` / `AttachTaskMessageActionPage` resolve `ActionPageID` via `action_pages.parent_message_id`.

### Requirement: Normalized Task Material Pins Without tasks.pinned_uris_json
`task_material_pins` SHALL be the sole source of truth for task pinned URIs. `tasks.pinned_uris_json` SHALL be dropped after backfilling any unmigrated URIs into `task_material_pins`. `CreateTask`, `GetTask`, `ListTasks`, and `UpdateTask` SHALL read and write pinned URIs exclusively through `task_material_pins`.

#### Scenario: Migration drops tasks.pinned_uris_json after backfilling task_material_pins
- GIVEN a PostgreSQL 17 database with URIs in `tasks.pinned_uris_json`
- WHEN migration `20261210040000_data_model_wave3_fk_and_dedup.sql` is applied
- THEN `task_material_pins` contains all backfilled URIs, `tasks.pinned_uris_json` no longer exists, and `GetTask` / `UpdateTask` read and write pinned URIs via `task_material_pins`.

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
