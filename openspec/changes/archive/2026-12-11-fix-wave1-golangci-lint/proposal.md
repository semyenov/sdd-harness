---
wave: 2
owned_paths:
  - internal/backup/backup_test.go
  - internal/backup/dsn.go
  - internal/mcp/server.go
  - internal/store/adrs_postgres.go
---
# Proposal: fix-wave1-golangci-lint

## Why

Wave 1 changes introduced 8 `golangci-lint` v2 findings across `internal/backup`, `internal/mcp`, and `internal/store/adrs_postgres.go` (`misspell`, `modernize` `waitgroupgo`, `modernize` `slicescontains`, `revive` `redefines-builtin-id`, and `nilerr`). Resolving these 8 findings without `//nolint` suppressions restores clean `golangci-lint run ./...` execution required by `openspec/specs/strict-go-linters-and-ci/spec.md`.

## What Changes

- Update 3 US-English spellings (`cancelled` -> `canceled`) in `internal/backup/backup_test.go` (`TestCommandTimeoutsAndManagerOpMuRecovery`, lines 1043, 1047, 1050) to satisfy `misspell`.
- Modernize goroutine WaitGroup launch in `internal/backup/backup_test.go` (`TestCreateSameSecondUniquenessAndTempContainment`, line 422) from `wg.Add(1); go func() { defer wg.Done(); ... }()` to `wg.Go(func() { ... })` to satisfy `modernize` (`waitgroupgo`).
- Replace the manual deduplication loop in `internal/backup/dsn.go` (`ConnParams.RedactSecret`, line 146) with `slices.Contains(candidates, s)` to satisfy `modernize` (`slicescontains`).
- Rename the `max` parameter of `clampMCPLimit` in `internal/mcp/server.go` (line 89) to `maxLimit` so it does not shadow Go's built-in `max` (`revive` `redefines-builtin-id`).
- Replace the `if err != nil { return false, nil }` returns in `PGStore.DeleteADRLink` in `internal/store/adrs_postgres.go` (lines 491, 495) with an explicit `(string, bool)` UUID helper (`parseADRUUIDOptional`) backed by `uuid.Parse` so `nilerr` passes with zero behavior change.

## Boundaries & Constraints

- **Always:** Keep edits strictly within the 4 owned paths, preserve all existing runtime semantics and `MemoryStore`/`PGStore` parity, avoid `//nolint` directives, and verify with `golangci-lint`, `go test -race ./...`, and PostgreSQL 17 tests for `internal/store`.
- **Ask First:** Any change to public API contracts, database schema, `.golangci.yml` linter rules, or files outside `owned_paths` requires explicit human confirmation.
- **Never:** Suppress linter findings with `//nolint`, weaken `.golangci.yml`, alter behavior of malformed UUID handling or secret redaction, or touch other worktrees.

## Non-Goals

- Modifying `.golangci.yml`, CI workflows, or other packages outside the 4 owned paths.
- Changing ADR link deletion semantics, MCP limit clamping thresholds, or backup secret redaction rules.
