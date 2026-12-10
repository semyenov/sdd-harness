# Proposal: Mechanical Acceptance Checkpoint Gate

## Summary
Enforce a mechanical server-side gate on `PATCH /api/v1/tasks/{id}` that prevents transitioning a task to status `done` unless the task has at least one answered/approved acceptance checkpoint (`action_page` with `status = "answered"`). Provide an admin-only `force: true` override for emergency closures and backfill, exposed via `ctx agent close --force`.

## Motivation
Currently, any agent or user can transition a task directly to `done` without publishing and receiving approval on `CHECKPOINT 2` (`checkpoint --stage review`). A mechanical gate in the API ensures acceptance review cannot be bypassed accidentally.

## Scope
- `internal/api/tasks.go`: add `Force bool` (`json:"force,omitempty"`) to `PatchTaskInput.Body` and enforce the acceptance checkpoint gate before transitioning a task to `done`.
- `cmd/ctx/agent_close.go`: add `--force` flag to pass `force: true` in `PATCH /api/v1/tasks/{id}`.
- Regenerate OpenAPI / `hubclient` (`make gen-hubclient`).
- Add unit tests covering gate enforcement and admin override.
