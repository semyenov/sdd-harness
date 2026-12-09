# Proposal: go-modernize-and-gofmt

## Why

After decomposing the largest API, TUI, and store monoliths, a repository-wide hygiene audit shows 40+ Go source files out of `gofmt` compliance and ~105 safe Go 1.26 modernization opportunities reported by `go fix ./...`. Bringing the entire `cmd/` and `internal/` tree to clean `gofmt -s` formatting and modern Go 1.26 idioms makes the codebase consistent, easier to read, and prevents noisy formatting diffs in future feature branches.

## What Changes

- Run `go fix ./...` in the worktree to apply safe, behavior-preserving Go 1.26 modernizations (skipping behavior-changing fixes such as `omitzero` as handled by `go fix` itself).
- Run `gofmt -s -w` across hand-written Go files in `cmd/` and `internal/` (preserving generated files such as `internal/hubclient/client_gen.go`, `internal/store/dbgen/*`, and `*_templ.go`).
- Verify zero regressions across the full Go test suite (`go vet ./...`, `go test ./...`, `ctx agent arch check`, and `ctx agent spec validate`).

## Boundaries & Constraints

- **Always:** Preserve 100% of existing runtime behavior, HTTP/OpenAPI contracts, CLI flags, SQL queries, and generated file stability.
- **Ask First:** Any semantic or behavior-changing refactor (such as changing JSON `omitempty` to `omitzero`).
- **Never:** Edit generated code (`client_gen.go`, `dbgen/*`, `*_templ.go`) manually or alter security/ACL/SHA-256 logic.

## Non-Goals

- Structural file decomposition or new runtime features.
- Changing generated OpenAPI, sqlc, or templ outputs.
