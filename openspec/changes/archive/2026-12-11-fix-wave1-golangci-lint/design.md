# Design: fix-wave1-golangci-lint

## Architecture

This change is a behavior-preserving static-analysis remediation under the `strict-go-linters-and-ci` capability across three existing internal packages (`internal/backup`, `internal/mcp`, `internal/store`). No public HTTP/MCP contracts, database migrations, or linter configuration rules change.

1. `internal/backup/backup_test.go`:
   - `TestCommandTimeoutsAndManagerOpMuRecovery` updates comment and assertion strings from `cancelled` to `canceled` to comply with `misspell` (`locale: US`).
   - `TestCreateSameSecondUniquenessAndTempContainment` uses Go 1.25+ `sync.WaitGroup.Go` instead of manual `wg.Add(1)` / `defer wg.Done()` to comply with `modernize` (`waitgroupgo`).
2. `internal/backup/dsn.go`:
   - `ConnParams.RedactSecret` imports standard-library `slices` and uses `slices.Contains(candidates, s)` inside `addCandidate` to deduplicate password encodings while preserving longest-first replacement order.
3. `internal/mcp/server.go`:
   - `clampMCPLimit(limit, def, maxLimit int) int` renames parameter `max` to `maxLimit` to avoid shadowing the Go built-in `max` function (`revive` `redefines-builtin-id`), keeping identical clamping logic (`limit <= 0 -> def`, `limit > maxLimit -> maxLimit`, else `limit`).
4. `internal/store/adrs_postgres.go`:
   - Adds unexported helper `parseADRUUIDOptional(raw string) (string, bool)` that parses `strings.TrimSpace(raw)` via `uuid.Parse` and returns `(parsed.String(), true)` on success or `("", false)` on malformed input.
   - `(*PGStore).DeleteADRLink` calls `parseADRUUIDOptional(fromID)` and `parseADRUUIDOptional(toID)` and returns `(false, nil)` when `!ok`. Because no non-nil `error` variable is in scope at the return sites, `nilerr` passes cleanly while preserving exact `MemoryStore.DeleteADRLink` parity for malformed and valid uppercase/trimmed UUIDs.

## Code Map

- `internal/backup/backup_test.go` -- fix 3 `misspell` findings in `TestCommandTimeoutsAndManagerOpMuRecovery` (lines 1043, 1047, 1050) and 1 `modernize` (`waitgroupgo`) finding in `TestCreateSameSecondUniquenessAndTempContainment` (line 422).
- `internal/backup/dsn.go` -- import `slices` and replace manual duplicate check loop in `ConnParams.RedactSecret` (line 146) with `slices.Contains(candidates, s)`.
- `internal/mcp/server.go` -- rename parameter `max` to `maxLimit` in `clampMCPLimit` (line 89) and update its body references.
- `internal/store/adrs_postgres.go` -- add `parseADRUUIDOptional(raw string) (string, bool)` and use it in `(*PGStore).DeleteADRLink` (lines 491, 495) instead of returning `(false, nil)` inside `if err != nil`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

### Scenario -> Test

| OpenSpec Scenario | Automated Test / Command |
| --- | --- |
| Clean golangci-lint execution on owned packages | `golangci-lint run ./internal/backup/... ./internal/mcp/... ./internal/store/...` |
| Backup tests pass with modernized WaitGroup and US spelling | `go test -race -run 'TestCreateSameSecondUniquenessAndTempContainment\|TestCommandTimeoutsAndManagerOpMuRecovery' ./internal/backup` |
| DSN secret redaction preserves behavior with slices.Contains | `go test -race -run TestParseDSNAndSafeEnvTLSParameters ./internal/backup` |
| MCP limit clamping preserves behavior without shadowing builtin max | `go test -race -run TestMCPListDecisionsLimitClampingAndEmptySpecSlug ./internal/mcp` |
| PGStore.DeleteADRLink handles malformed and valid UUIDs without nilerr | `SDD_TEST_POSTGRES_DSN='postgres://...' go test -race -run TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity ./internal/store` |

- Full pre-commit verification: `make check`, `ctx agent arch check --dir .`, `golangci-lint run ./...`, and disposable PostgreSQL 17 run via `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (removing the temporary container afterward).
