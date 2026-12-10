# Proposal: Decompose FinishChange Preflight in internal/ctxclient

## Why

`FinishChange` in `internal/ctxclient/agent_ops.go` is 439 lines long, mixing 145 lines of preflight validation (options, session binding, `.task-id` lookup, `LOCAL SPEC CHANGED` guard, merge target preflight, forbidden/foreign staged entries, and review snapshot verification) with archiving, committing, merging, syncing, and cleanup. Extracting the preflight stage into `internal/ctxclient/agent_ops_preflight.go` makes `FinishChange` easier to read, audit, and maintain.

## What Changes

1. Extract `finishPreflightState` and `prepareFinishPreflight(ctx, opts)` from `FinishChange` into `internal/ctxclient/agent_ops_preflight.go`.
2. Keep `FinishChange` in `internal/ctxclient/agent_ops.go` focused on execution (archive, commit, merge, sync, cleanup) with 100% identical error messages and fail-closed checks.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical fail-closed checks, error messages, and CLI behavior.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/ctxclient/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Any change to `FinishChangeOptions`, `FinishChangeResult`, or fail-closed guard conditions.
- **Never:**
  - Weaken, skip, or delete any existing `ctxclient` tests.

## Non-Goals

- Changing `FinishChange` semantics or adding new CLI flags.
