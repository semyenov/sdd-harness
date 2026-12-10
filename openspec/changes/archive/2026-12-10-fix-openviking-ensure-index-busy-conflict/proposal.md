# Proposal: Treat 409 ResourceBusyError in EnsureDirectoryIndex as Benign

## Why

When approving proposals in quick succession, `Client.EnsureDirectoryIndex` (`internal/openviking/batch.go`) calls `POST /api/v1/content/ensure_directory_index` with `Wait: false`. If OpenViking is already indexing that directory in the background, it returns `409 CONFLICT / ResourceBusyError`. Currently `EnsureDirectoryIndex` propagates that `409` as a fatal error, causing the UI to display `openviking unavailable; retry the reviewed revision` even though the proposal was already written and approved.

## What Changes

1. In `Client.EnsureDirectoryIndex` (`internal/openviking/batch.go`), detect `409` / `ResourceBusyError` / `CONFLICT` errors and treat them as benign (`return nil`) since directory indexing is already in progress.
2. Add a unit test in `internal/openviking/batch_test.go` verifying `EnsureDirectoryIndex` returns `nil` on `409 ResourceBusyError` while still failing on `500` errors.

## Boundaries & Constraints

- **Always:**
  - Fail-closed for real 5xx / network / auth errors.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/openviking/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Changing retry/circuit-breaker behavior for non-`EnsureDirectoryIndex` write operations.
- **Never:**
  - Ignore 5xx or 401/403 errors from OpenViking.

## Non-Goals

- Modifying OpenViking server code (AGPL-3.0 boundary).
