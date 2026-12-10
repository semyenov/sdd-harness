# Tasks: Fast Deterministic Tests

- [x] 1. Create OpenSpec change `openspec/changes/fast-deterministic-tests/` with `proposal.md`, `design.md`, `tasks.md`, and `specs/test-performance/spec.md`.
- [x] 2. Move constant git test identity env vars to `internal/ctxclient/testmain_test.go` and add `t.Parallel()` to all safe independent tests in `internal/ctxclient/*_test.go`.
- [x] 3. Measure `go test -count=1 ./internal/ctxclient/...` before and after parallelization.
- [x] 4. Add deterministic `testing/synctest` (`synctest.Test`) tests for TTL and timer logic in `internal/harness/synctest_timers_test.go`.
- [x] 5. Verify with `go test -race ./internal/ctxclient/... ./internal/harness/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
