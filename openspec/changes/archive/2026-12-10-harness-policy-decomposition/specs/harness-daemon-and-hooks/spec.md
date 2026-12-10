## MODIFIED Requirements

### Requirement: Modular Harness Policy Organization

The `internal/harness` policy engine SHALL separate core evaluation (`policy.go`), shell read-only allowlist/tokenization (`policy_shell.go`), and path/tool classification (`policy_paths.go`) while preserving identical fail-closed policy decisions.

#### Scenario: All existing harness policy and fail-closed tests pass unchanged
- **GIVEN** the decomposed `policy.go`, `policy_shell.go`, and `policy_paths.go` in `internal/harness/`
- **WHEN** `go test -race ./internal/harness/...` is executed
- **THEN** all policy, fail-closed, shell allowlist, and C3 scope tests pass with zero regressions.
