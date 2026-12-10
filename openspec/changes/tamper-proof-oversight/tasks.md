# Tasks: Tamper-Proof Oversight

- [x] Create OpenSpec change `openspec/changes/tamper-proof-oversight/` (`proposal.md`, `design.md`, `tasks.md`, `specs/harness-oversight/spec.md`).
- [x] Implement `internal/harness/oversight.go` with protected control-plane path guard and O(N) shell obfuscation detector.
- [x] Integrate oversight checks into `PolicyEngine.Evaluate` in `internal/harness/policy.go`.
- [x] Add unit tests and `<25 ms` fast-path benchmark in `internal/harness/oversight_test.go`.
- [x] Run `go test -race ./internal/harness/...` and `go run ./cmd/ctx agent arch check --dir .`.
