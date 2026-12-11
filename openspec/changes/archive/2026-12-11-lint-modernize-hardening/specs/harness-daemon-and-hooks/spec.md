# Delta Specification: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Go 1.26 Lint Compliance for Harness Shell Policy and Release Hardening Tests

`internal/harness/policy_shell.go`, `internal/harness/engine_race_test.go`, and `cmd/ctx/apply_test.go` MUST pass `golangci-lint` (`modernize`) with zero findings while preserving identical shell policy and concurrency test semantics.

#### Scenario: Full ctx agent check passes with zero golangci-lint modernize findings

- **GIVEN** the merged `main` branch containing release-hardening changes in `internal/harness` and `cmd/ctx`
- **WHEN** `ctx agent check --dir .` is executed
- **THEN** `go-vet`, `golangci-lint`, `go-test`, `arch_fitness`, and `arch-c3` SHALL all exit with code 0
