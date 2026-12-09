# Tasks: c4-enforceable-c3-gates

- [x] Add automatic `arch_fitness` C3 check in `harness.RunChecks` (`internal/harness/stop_gate.go`) with fail-closed violation reporting and graceful skip when `openspec/architecture.yaml` is absent or `go` is not in `PATH`.
- [x] Add pre-flight C3 architecture gate in `ctxclient.FinishChange` (`internal/ctxclient/agent_ops.go`) before archive, commit, and merge.
- [x] Add hermetic unit tests in `internal/harness/c4_stop_gate_test.go` covering Stop-gate blocking, clean admission, missing manifest, and missing `go` in `PATH`.
- [x] Add hermetic unit tests in `internal/ctxclient/c4_gates_test.go` covering `RunChecks` and `FinishChange` with C3 violations, clean Go modules, and missing `openspec/architecture.yaml`.
- [x] Run `gofmt -s -w`, `go vet ./...`, `go test -race -count=1 ./internal/ctxclient/... ./internal/harness/...`, `ctx agent arch check`, and `ctx agent spec validate`.
