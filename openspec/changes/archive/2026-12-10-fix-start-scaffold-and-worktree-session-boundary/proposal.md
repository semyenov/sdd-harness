# Proposal: Fix ctx agent start Canonical Capability Fallback and Hook Worktree Session Boundary

## Why

Two real-world workflow bugs were observed during SDD execution:
1. `ScaffoldOpenSpecChange` (`internal/ctxclient/openspec_workflow.go`) falls back to `capName = slug` when `rawCapability` is empty and no existing spec matches, causing `ctx agent start <slug>` to fail immediately with `capability "<slug>" is not in canonical_capabilities` in repositories that enforce `canonical_capabilities` in `openspec/config.yaml`.
2. `findNearestSessionRoot` (`internal/harness/engine_sessions.go`) walks upward indefinitely past `.git` boundaries. For isolated subagent worktrees under `$HOME/.gemini/antigravity-cli/worktrees/...` that have no `.ctx/session.json` yet, it escapes the worktree and attaches to `$HOME` (`worktree=/Users/...`), blocking all writes inside the subagent worktree.

## What Changes

1. **Canonical capability fallback in `ScaffoldOpenSpecChange` (`internal/ctxclient/openspec_workflow.go`)**:
   - When `capName` is empty after `inferCapabilityFromExistingSpecs`, check `openspec/config.yaml` for `canonical_capabilities` and fall back to the first canonical capability if present (before falling back to `slug`).
   - Add unit test in `internal/ctxclient/workflow_test.go`.
2. **Git worktree boundary in `findNearestSessionRoot` (`internal/harness/engine_sessions.go`)**:
   - Stop walking upward once a directory containing `.git` (file or directory) is reached without finding a session file.
   - Add unit test in `internal/harness/engine_sessions_boundary_test.go`.

## Boundaries & Constraints

- **Always:**
  - Pure Go 1.26+, hermetically isolated tests (`t.TempDir()`), zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/ctxclient/... ./internal/harness/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Changing `canonical_capabilities` validation rules in `internal/openspec`.
- **Never:**
  - Weaken fail-closed SDD gates or existing tests.

## Non-Goals

- Adding new CLI flags to `ctx agent start`.
