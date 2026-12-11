# Capability: strict-go-linters-and-ci

## ADDED Requirements

### Requirement: Wave 1 golangci-lint remediation across backup, mcp, and store
The codebase SHALL satisfy all enabled `golangci-lint` v2 analyzers in `.golangci.yml` across `internal/backup/backup_test.go`, `internal/backup/dsn.go`, `internal/mcp/server.go`, and `internal/store/adrs_postgres.go` without adding `//nolint` directives and without altering existing runtime behavior.

#### Scenario: Clean golangci-lint execution on owned packages
- **GIVEN** the `.golangci.yml` v2 configuration with `misspell`, `modernize`, `revive`, and `nilerr` enabled
- **WHEN** `golangci-lint run ./internal/backup/... ./internal/mcp/... ./internal/store/...` is executed
- **THEN** the command SHALL exit with code 0 and report zero findings across the 4 owned files without relying on `//nolint` suppressions

#### Scenario: Backup tests pass with modernized WaitGroup and US spelling
- **GIVEN** `internal/backup/backup_test.go`
- **WHEN** `TestCreateSameSecondUniquenessAndTempContainment` uses `wg.Go(...)` and `TestCommandTimeoutsAndManagerOpMuRecovery` uses US-English `canceled` spelling
- **THEN** `misspell` and `modernize` (`waitgroupgo`) SHALL report zero findings and both tests SHALL pass under `go test -race ./internal/backup`

#### Scenario: DSN secret redaction preserves behavior with slices.Contains
- **GIVEN** a `ConnParams` value containing a password with special characters
- **WHEN** `ConnParams.RedactSecret` deduplicates candidate encodings using `slices.Contains`
- **THEN** `modernize` (`slicescontains`) SHALL report zero findings and `RedactSecret` SHALL continue to redact raw, query-escaped, and path-escaped password forms

#### Scenario: MCP limit clamping preserves behavior without shadowing builtin max
- **GIVEN** `clampMCPLimit(limit, def, maxLimit int) int` in `internal/mcp/server.go`
- **WHEN** `clampMCPLimit` is evaluated with non-positive, in-range, or above-maximum limits
- **THEN** `revive` (`redefines-builtin-id`) SHALL report zero findings and `clampMCPLimit` SHALL return `def` for `limit <= 0`, `maxLimit` for `limit > maxLimit`, and `limit` otherwise

#### Scenario: PGStore.DeleteADRLink handles malformed and valid UUIDs without nilerr
- **GIVEN** `PGStore.DeleteADRLink` in `internal/store/adrs_postgres.go` using `parseADRUUIDOptional`
- **WHEN** `DeleteADRLink` is called with a malformed `fromID` or `toID`, or with valid canonical/uppercase UUIDs
- **THEN** `nilerr` SHALL report zero findings, malformed UUID inputs SHALL return `(false, nil)` matching `MemoryStore.DeleteADRLink`, and valid existing links SHALL be deleted returning `(true, nil)`
