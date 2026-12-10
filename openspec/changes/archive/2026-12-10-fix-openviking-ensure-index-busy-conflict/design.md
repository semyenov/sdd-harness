# Design: Treat 409 ResourceBusyError in EnsureDirectoryIndex as Benign

## Architecture

- In `internal/openviking/batch.go`:
  - Add helper `isDirectoryIndexBusyConflict(err error) bool` that checks if `err` is an HTTP `409` / `ResourceBusyError` / `CONFLICT` response from OpenViking.
  - In `Client.EnsureDirectoryIndex`, if `isDirectoryIndexBusyConflict(err)` is true, return `nil`.
- In `internal/openviking/batch_test.go`:
  - Add `TestEnsureDirectoryIndex_Ignores409ResourceBusy` using `httptest.NewServer` returning `409` (`ResourceBusyError`) -> expects `nil`, and `500` -> expects non-nil error.

## Code Map

- `internal/openviking/batch.go`: `isDirectoryIndexBusyConflict` + handling in `EnsureDirectoryIndex`.
- `internal/openviking/batch_test.go`: unit test for 409 vs 500 behavior.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/openviking/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
