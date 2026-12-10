# Proposal: mechanical-task-execution-reports

## Summary

Add mechanical guarantees for task execution reporting on task close and deterministic reconciliation of `in_review` tasks that have already been merged or archived:
1. Optional `execution_report` payload on `PATCH /api/v1/tasks/{id}` that atomically publishes a structured Markdown `task_message` (`kind="status_note"`, `to_address="team@all"`) to the task thread when transitioning a task to `done`.
2. `ctx agent close` CLI command that inspects a git commit (`git diff-tree --no-commit-id --name-only -r <sha>`), resolves the task (by UUID or ticket key), and calls `PATCH /api/v1/tasks/{id}` with `status="done"` and `execution_report`.
3. Pure-Go deterministic `ReconcileMergedInReviewTasks` helper in `internal/openspec` to identify `in_review` task slugs that already appear in `openspec/changes/archive/` or merged commit subjects on `main`.

## Motivation

Relying on agents to manually remember to post execution summaries before closing tasks leads to missing commit SHAs, missing file lists, and stale `in_review` tasks after merges. Moving execution report publication into the `PATCH /api/v1/tasks/{id}` boundary and providing `ctx agent close` + deterministic `in_review` reconciliation makes execution reporting mechanical and auditable.

## Scope

- `openspec/changes/mechanical-task-execution-reports/`: OpenSpec proposal, design, tasks, and capability spec.
- `internal/contracts/execution_report.go` and `internal/contracts/execution_report_test.go`: `ExecutionReport` struct and `FormatExecutionReportMarkdown`.
- `internal/api/tasks.go` and `internal/api/task_execution_report_test.go`: `ExecutionReport` field in `PatchTaskInput` and automatic `task_message` publication on transition to `done`.
- `cmd/ctx/agent_close.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/agent_close_test.go`: `ctx agent close` subcommand.
- `internal/openspec/task_sync_reconcile.go` and `internal/openspec/task_sync_reconcile_test.go`: `ReconcileCandidate` and `ReconcileMergedInReviewTasks`.
