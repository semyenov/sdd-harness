# Design: Decompose FinishChange Preflight in internal/ctxclient

## Architecture

Intra-package decomposition inside `package ctxclient` (`internal/ctxclient/`):
- `internal/ctxclient/agent_ops_preflight.go`: defines `finishPreflightState` and `prepareFinishPreflight(ctx context.Context, opts FinishChangeOptions) (*finishPreflightState, error)` plus `resolveFinishBoundTaskID(absDir, change string, sess *SessionBinding) string`.
- `internal/ctxclient/agent_ops.go`: `FinishChange` calls `prepareFinishPreflight(ctx, opts)` and proceeds with archive, commit, merge, sync, and cleanup using the validated state.

## Code Map

- `internal/ctxclient/agent_ops_preflight.go`: new file with preflight validation stage (~165 LOC).
- `internal/ctxclient/agent_ops.go`: `FinishChange` reduced by ~140 LOC.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/ctxclient/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
