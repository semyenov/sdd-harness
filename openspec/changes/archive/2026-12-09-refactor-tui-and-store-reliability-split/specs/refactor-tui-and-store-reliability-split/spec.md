# Capability: refactor-tui-and-store-reliability-split

## ADDED Requirements

### Requirement: Inline helper structural decomposition
The `internal/tui/inlinehelper` package SHALL decompose `helper.go` into focused files by responsibility (`helper.go`, `update.go`, `modes.go`, `commands.go`) so that each resulting file does not exceed ~500 lines, while preserving all exported types, functions, method signatures, and runtime behavior.

#### Scenario: Inline helper behavior and public API remain unchanged
- **GIVEN** `internal/tui/inlinehelper/helper.go` is split into `helper.go`, `update.go`, `modes.go`, and `commands.go`
- **WHEN** `go test -race -count=1 ./internal/tui/...` is executed
- **THEN** all existing inline helper tests pass without modification and no split file exceeds ~500 lines

### Requirement: PostgreSQL reliability store structural decomposition
The `internal/store` package SHALL decompose `postgres_reliability.go` into domain-focused files (`postgres_reliability.go`, `postgres_publication.go`, `postgres_audit_stream.go`, `postgres_recovery.go`) so that each resulting file does not exceed ~500 lines, while preserving all `PGStore` method signatures, SQL statements, transaction semantics, and error contracts.

#### Scenario: Store reliability behavior and PGStore contracts remain unchanged
- **GIVEN** `internal/store/postgres_reliability.go` is split into `postgres_reliability.go`, `postgres_publication.go`, `postgres_audit_stream.go`, and `postgres_recovery.go`
- **WHEN** `go vet ./...` and `go test -race -count=1 ./internal/store/...` are executed
- **THEN** compilation, vet checks, and store tests pass without data races and no split file exceeds ~500 lines

### Requirement: Workspace boundary isolation
The change SHALL modify only files inside `openspec/changes/refactor-tui-and-store-reliability-split/`, `internal/tui/inlinehelper/`, and `internal/store/`, leaving `internal/api/` and all other packages untouched.

#### Scenario: Architecture and spec checks pass within strict file boundaries
- **GIVEN** the decomposition and OpenSpec artifacts are complete
- **WHEN** `ctx agent arch check` and `ctx agent spec validate` are executed in the worktree
- **THEN** both checks succeed with zero errors and no files in `internal/api/` are modified
