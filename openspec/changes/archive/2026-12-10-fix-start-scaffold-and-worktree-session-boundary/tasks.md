# Tasks: Fix ctx agent start Canonical Capability Fallback and Hook Worktree Session Boundary

- [x] 1. Add canonical capability fallback to `ScaffoldOpenSpecChange` in `internal/ctxclient/openspec_workflow.go` and a unit test in `internal/ctxclient/workflow_test.go`.
- [x] 2. Stop upward traversal at `.git` boundary in `findNearestSessionRoot` (`internal/harness/engine_sessions.go`) and add a unit test in `internal/harness/engine_sessions_boundary_test.go`.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/ctxclient/... ./internal/harness/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
