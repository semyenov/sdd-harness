# Proposal: Decompose PostTaskMessage Handler (internal/api/task_mail_messages.go)

## Why

`makePostTaskMessageHandler` in `internal/api/task_mail_messages.go` is 398 lines long, mixing RBAC/fail-closed secret scanning, payload size validation, parent message ACL/inheritance resolution, recipient addressing, and persistence in a single closure. Extracting cohesive validation and parent-resolution helpers makes the handler easier to read and audit.

## What Changes

1. Extract `validatePostTaskMessageInput` (RBAC, fail-closed scanner check, payload size limit, PII/secret scan) in `internal/api/task_mail_messages.go`.
2. Extract `resolveParentTaskMessageContext` (parent lookup, ACL/existence-oracle-free 404 check, audience and ref inheritance) in `internal/api/task_mail_messages.go`.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical HTTP status codes (403, 404, 422, 500, 503), fail-closed secret scanning, and ACL non-existence-oracle semantics.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/api -run TaskMail`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Any change to `PostTaskMessageInput`, `PostTaskMessageOutput`, or ACL rules.
- **Never:**
  - Weaken, skip, or delete existing task mail or security tests.

## Non-Goals

- Changing recipient addressing or anti-ping-pong logic.
