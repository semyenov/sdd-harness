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
