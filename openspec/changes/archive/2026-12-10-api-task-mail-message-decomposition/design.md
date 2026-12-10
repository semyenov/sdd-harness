# Design: Decompose PostTaskMessage Handler (internal/api/task_mail_messages.go)

## Architecture

Intra-package decomposition in `internal/api/task_mail_messages.go`:
- `validatePostTaskMessageInput(deps Dependencies, actor *store.Actor, in *PostTaskMessageInput) error`: enforces viewer RBAC, fail-closed scanner availability, `maxActionPageBodyBytes`, and `scanTextClean`.
- `resolveParentTaskMessageContext(ctx context.Context, deps Dependencies, actor *store.Actor, taskID string, in *PostTaskMessageInput) (audience, reqRef, verRef, capability string, err error)`: resolves parent message with ACL check and inherits `AudienceRestricted` and empty refs.

## Code Map

- `internal/api/task_mail_messages.go`: decomposed into focused helpers.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/api -run TaskMail`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
