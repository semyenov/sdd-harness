# Proposal: Harness Policy Engine Decomposition

## Why

`internal/harness/policy.go` has grown to 992 lines, mixing core CEL/SDD policy evaluation (`PolicyEngine.Evaluate`, `EvaluateProductionWriteGuard`), shell command tokenization and read-only command allowlisting (`isReadOnlyShellCommand`, `splitReadOnlyShellSegments`, `isReadOnlyGitArgs`, `isReadOnlyDockerArgs`, `isReadOnlyGoArgs`), and filesystem path/tool classification helpers. Splitting it into cohesive domain files improves readability, reviewability, and maintainability on the critical `<25 ms` hook path.

## What Changes

1. Extract shell command parsing and read-only shell allowlisting (~470 LOC) from `internal/harness/policy.go` into `internal/harness/policy_shell.go`.
2. Extract path resolution, tool classification, and sensitive file checks (~150 LOC) from `internal/harness/policy.go` into `internal/harness/policy_paths.go`.
3. Keep `internal/harness/policy.go` (~350 LOC) focused on `PolicyEngine`, `ToolCheckInput`, `EvaluateProductionWriteGuard`, `DefaultCELRules`, and `Evaluate`.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical policy decisions, fail-closed semantics, and `<25 ms` hook latency budget.
  - Keep all code in package `harness` (`internal/harness/`), pure Go 1.26+.
  - Pass `go vet ./...`, `go test -race ./internal/harness/...`, `ctx agent spec validate`, and `ctx agent arch check --dir .`.
- **Ask First:**
  - Any change to policy rules, deny/allow behavior, or exported types/signatures in `internal/harness`.
- **Never:**
  - Weaken, skip, or delete any existing policy or fail-closed tests.

## Non-Goals

- Changing policy semantics, CEL rules, or hook IPC wire format.
- Refactoring `audit_spool.go` or `engine.go` (tracked in subsequent Wave 3 changes).
