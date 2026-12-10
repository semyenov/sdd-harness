# Delta Specification: Data Model Wave 2 (tasks.project_key and Normalized task_assignments)

## ADDED Requirements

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
