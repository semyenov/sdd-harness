# Tasks: fix-wave1-golangci-lint

## Phase 1: Implementation

- [x] **1.1 Fix misspell and modernize waitgroupgo in internal/backup/backup_test.go**
  - Replace `cancelled` with `canceled` at lines 1043, 1047, and 1050 in `TestCommandTimeoutsAndManagerOpMuRecovery`.
  - Replace `wg.Add(1); go func() { defer wg.Done(); ... }()` with `wg.Go(func() { ... })` at line 422 in `TestCreateSameSecondUniquenessAndTempContainment`.
- [x] **1.2 Fix modernize slicescontains in internal/backup/dsn.go**
  - Import `slices` and replace the manual duplicate-check loop in `ConnParams.RedactSecret` (line 146) with `slices.Contains(candidates, s)`.
- [x] **1.3 Fix revive redefines-builtin-id in internal/mcp/server.go**
  - Rename parameter `max` to `maxLimit` in `clampMCPLimit(limit, def, maxLimit int) int` (line 89) and update references inside the function body.
- [x] **1.4 Fix nilerr in internal/store/adrs_postgres.go**
  - Add `parseADRUUIDOptional(raw string) (string, bool)` backed by `uuid.Parse(strings.TrimSpace(raw))`.
  - Update `(*PGStore).DeleteADRLink` (lines 491, 495) to check `ok` from `parseADRUUIDOptional` and return `(false, nil)` when `!ok`.

## Phase 2: Verification

- [x] **2.1 Run linter, unit tests, and architecture checks**
  - Run `golangci-lint run ./internal/backup/... ./internal/mcp/... ./internal/store/...` and verify exit code 0 with zero findings and no `//nolint` directives added.
  - Run `make check` and `ctx agent arch check --dir .`.
- [x] **2.2 Verify PostgreSQL 17 ADR link deletion behavior**
  - Run `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` (and `make test-postgres`) against a disposable PostgreSQL 17 container and remove the temporary container afterward.
