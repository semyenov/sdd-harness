# Design: Data Model Wave 2

## Migration (`20261210030000_data_model_wave2_project_key_and_assignments.sql`)

### 1. `tasks.project_key` and dropping `project_task_keys`
- `ALTER TABLE tasks ADD COLUMN IF NOT EXISTS project_key TEXT NOT NULL DEFAULT '';`
- Backfill `tasks.project_key` (and normalized `ticket_key`) from `project_task_keys`.
- `CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_project_ticket_key ON tasks (project_key, ticket_key) WHERE ticket_key <> '';`
- `DROP TABLE IF EXISTS project_task_keys;`
- Down migration recreates `project_task_keys`, repopulates it from `tasks WHERE project_key <> '' AND ticket_key <> ''`, drops `uq_tasks_project_ticket_key`, and drops `tasks.project_key`.

### 2. Normalized `task_assignments` table
```sql
CREATE TABLE IF NOT EXISTS task_assignments (
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    requirement_ref TEXT NOT NULL,
    assignee_actor_id TEXT NOT NULL DEFAULT '',
    reviewer_actor_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    coverage_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, requirement_ref)
);
CREATE INDEX IF NOT EXISTS idx_task_assignments_assignee
    ON task_assignments (assignee_actor_id, status);
CREATE INDEX IF NOT EXISTS idx_task_assignments_reviewer
    ON task_assignments (reviewer_actor_id, status);
```
- Backfill from `task_workflows.record->'assignments'` using `jsonb_each` one time during migration.
- Backfill assignees and pending reviewers from `task_workflows` into `task_subscriptions` (`source = 'acl_backfill'`) when the actor exists in `actors`.

## Go Store Changes

- `internal/store/project_task.go`: `LookupProjectTask` and `ResolveProjectTask` read/write `tasks.project_key` directly.
- `internal/store/tasks_sessions_postgres.go`: `UpdateTask` checks `curProjectKey != ""` instead of querying `project_task_keys`.
- `internal/store/workflow_storage.go`: `PGStore.WriteWorkflow` syncs `task_assignments` and auto-subscribes assignees/pending reviewers in `task_subscriptions` inside the same transaction.
- `internal/store/workflow_inbox.go`: `PGStore.MyProjectAssignments` joins `task_assignments`, `tasks`, and `task_workflows` with direct JSON key lookup `w.record->'assignments'->ta.requirement_ref` instead of `jsonb_each`.
- `internal/store/task_mail_postgres.go` & `internal/store/action_pages_postgres.go`: Replace `task_workflows` + `jsonb_each` ACL subqueries with `EXISTS (SELECT 1 FROM task_assignments ta WHERE ta.task_id = ... AND (ta.assignee_actor_id = $v OR ta.reviewer_actor_id = $v))`.
