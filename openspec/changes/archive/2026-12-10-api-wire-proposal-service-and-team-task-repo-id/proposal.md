# Proposal: Wire ProposalService in MCP and Accept repo_id in Project Task Ensure

## Problem

1. `internal/mcp/server.go` duplicates RBAC checks, fail-closed secret scanning (`scanner.SanitizeForIngestion`), `CreateProposalForRepo`, `AuditEvent` persistence, and `AppendEvent` publication for `sdd_propose_note`, instead of delegating to `internal/service.ProposalService`.
2. `PUT /api/v1/projects/{project}/tickets/{ticket}` (`resolve-project-task`, invoked by `ctx agent team-task ensure`) does not declare an optional `repo_id` field in `ResolveProjectTaskInput.Body`. Because Huma v2 rejects unknown JSON properties by default, running `ctx agent team-task ensure` without `--all-repos` sends `body.repo_id` and fails with `HTTP 422 unexpected property: body.repo_id`.

## Proposed Change

- Wire `internal/service.ProposalService` inside `sddmcp.NewHandler` for `sdd_propose_note`, removing the duplicated proposal creation logic while preserving existing MCP behavior, executor metadata, and response payloads.
- Add an optional `RepoID string` (`json:"repo_id,omitempty"`) field to `ResolveProjectTaskInput.Body` in `internal/api/project_tasks.go` so `ctx agent team-task ensure` succeeds with `repo_id` in the request body.
- Add unit tests verifying `ResolveProjectTask` with `repo_id` in the body and existing MCP proposal tests.

## Scope

- `openspec/changes/api-wire-proposal-service-and-team-task-repo-id/`
- `internal/mcp/server.go`
- `internal/api/project_tasks.go`
- `internal/api/project_tasks_test.go`
