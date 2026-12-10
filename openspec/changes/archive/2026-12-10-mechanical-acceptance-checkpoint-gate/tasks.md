# Tasks: Mechanical Acceptance Checkpoint Gate

- [x] Create OpenSpec change `mechanical-acceptance-checkpoint-gate`
- [x] Add `Force` field and acceptance checkpoint gate check in `internal/api/tasks.go`
- [x] Add `--force` flag in `cmd/ctx/agent_close.go`
- [x] Regenerate OpenAPI and `hubclient` via `make gen-hubclient`
- [x] Add unit tests in `internal/api/task_execution_report_test.go` and update any affected existing tests
- [x] Run `go test -race ./internal/api/... ./cmd/ctx/...`, `ctx agent spec validate`, and `ctx agent arch check --dir .`
