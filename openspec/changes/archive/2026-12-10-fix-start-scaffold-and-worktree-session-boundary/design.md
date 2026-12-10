# Design: Fix ctx agent start Canonical Capability Fallback and Hook Worktree Session Boundary

## Architecture

- **`internal/ctxclient/openspec_workflow.go`**:
  - Add helper `firstCanonicalCapability(repoRoot string) string` that reads `openspec/config.yaml` (via `openspec.LoadCanonicalCapabilities` or lightweight YAML parse) and returns the first configured canonical capability when present.
  - In `ScaffoldOpenSpecChange`, if `capName == ""` after `inferCapabilityFromExistingSpecs`, use `firstCanonicalCapability(repoRoot)` before falling back to `slug`.
- **`internal/harness/engine_sessions.go`**:
  - In `findNearestSessionRoot(dir string) string`, after checking `HasSessionFile(cur)`, check `os.Stat(filepath.Join(cur, ".git")) == nil`; if so, stop walking upward and return `""`.

## Code Map

- `internal/ctxclient/openspec_workflow.go`: canonical capability fallback in `ScaffoldOpenSpecChange`.
- `internal/ctxclient/workflow_test.go`: test scaffolding with `canonical_capabilities` in `openspec/config.yaml`.
- `internal/harness/engine_sessions.go`: `.git` boundary check in `findNearestSessionRoot`.
- `internal/harness/engine_sessions_boundary_test.go`: test that `findNearestSessionRoot` does not escape a `.git` worktree into an ancestor directory with `.ctx/session.json`.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/ctxclient/... ./internal/harness/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
