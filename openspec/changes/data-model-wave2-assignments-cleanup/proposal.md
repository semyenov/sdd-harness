# Proposal: Data Model Wave 2 -- tasks.project_key and Normalized task_assignments

## Problem

1. Project-scoped ticket lookup uses a separate `project_task_keys` junction table instead of storing `project_key` directly on `tasks`, adding extra joins and duplicate key state.
2. Hot read paths (`MyProjectAssignments`, and ACL checks in `ListTaskMessages` and `ListActionPages`) expand `task_workflows.record->'assignments'` via `jsonb_each` on every query, preventing index usage.

## Proposed Solution

Implement Wave 2 of data model simplification:

1. Add `project_key TEXT NOT NULL DEFAULT ''` to `tasks` with unique partial index `uq_tasks_project_ticket_key ON tasks (project_key, ticket_key) WHERE ticket_key <> ''`, backfill `tasks.project_key` from `project_task_keys`, switch `project_task.go`, `tasks_sessions_postgres.go`, and `workflow_inbox.go` to `tasks.project_key`, and drop `project_task_keys`.
2. Create normalized table `task_assignments(task_id, requirement_ref, assignee_actor_id, reviewer_actor_id, status, coverage_json, updated_at)` with indexes `idx_task_assignments_assignee (assignee_actor_id, status)` and `idx_task_assignments_reviewer (reviewer_actor_id, status)`.
3. Backfill `task_assignments` from `task_workflows.record->'assignments'` and backfill workflow assignees/reviewers into `task_subscriptions` with `source = 'acl_backfill'`.
4. Keep `task_assignments` and `task_subscriptions` synchronized in `PGStore.WriteWorkflow`, and switch `MyProjectAssignments`, `ListTaskMessages`, and `ListActionPages` to query `task_assignments` and `task_subscriptions` directly without `jsonb_each`.

## Non-Goals

- Removing `task_workflows` (still stores full workflow versions, events, receipts, and assignment metadata).
- Changing HTTP API or `MemoryStore` contracts.
