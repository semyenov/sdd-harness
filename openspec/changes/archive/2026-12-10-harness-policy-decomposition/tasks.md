# Tasks: Harness Policy Engine Decomposition

- [x] 1. Extract shell command parsing and read-only allowlist helpers from `internal/harness/policy.go` into `internal/harness/policy_shell.go`.
- [x] 2. Extract path resolution, tool classification, and sensitive file helpers from `internal/harness/policy.go` into `internal/harness/policy_paths.go`.
- [x] 3. Verify `internal/harness/policy.go` is concise (<400 LOC) and run `go vet ./...`, `go test -race ./internal/harness/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
