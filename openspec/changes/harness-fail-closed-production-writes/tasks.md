# Tasks: harness-fail-closed-production-writes

- [x] 1. Add OpenSpec proposal, design, tasks, and delta spec under `openspec/changes/harness-fail-closed-production-writes/`.
- [x] 2. Extend `ToolCheckInput` and add fail-closed production write guard in `internal/harness/policy.go`.
- [x] 3. Add hermetic unit tests in `internal/harness/policy_fail_closed_test.go`.
- [x] 4. Verify with `go vet ./internal/harness/...` and `go test -race ./internal/harness/...`.
