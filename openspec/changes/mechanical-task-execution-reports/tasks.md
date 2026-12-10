# Tasks: mechanical-task-execution-reports

- [x] Create OpenSpec change `mechanical-task-execution-reports` (`proposal.md`, `design.md`, `tasks.md`, `specs/task-execution-reports/spec.md`)
- [x] Add `ExecutionReport` and `FormatExecutionReportMarkdown` in `internal/contracts/execution_report.go` with unit tests
- [x] Extend `PATCH /api/v1/tasks/{id}` in `internal/api/tasks.go` to publish execution report `task_message` when closing a task to `done`, with API tests
- [x] Add `ctx agent close` CLI subcommand in `cmd/ctx/agent_close.go` and register in `cmd/ctx/agent_cmd.go`, with unit tests
- [x] Implement `ReconcileMergedInReviewTasks` in `internal/openspec/task_sync_reconcile.go` with unit tests
- [x] Run verification (`go test -race`, `ctx agent spec validate`, `ctx agent arch check`), commit, rebuild local binary and `ctx-serve`, and verify `/health`
