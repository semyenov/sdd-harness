# Delta Specification: Data Model Wave 3 (Remove Cyclic FKs and pinned_uris_json)

## ADDED Requirements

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
