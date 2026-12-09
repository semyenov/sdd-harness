# Tasks: refactor-tui-and-store-reliability-split

## Phase 1: Decomposition

- [x] **1.1 Split internal/tui/inlinehelper/helper.go by responsibility**
  - Extract `update.go`, `modes.go`, and `commands.go` from `internal/tui/inlinehelper/helper.go` without altering behavior, public types, or contracts.
  - Keep every resulting file at or below ~500 lines.
- [x] **1.2 Split internal/store/postgres_reliability.go by reliability domain**
  - Extract `postgres_publication.go`, `postgres_audit_stream.go`, and `postgres_recovery.go` from `internal/store/postgres_reliability.go` without altering behavior, SQL queries, or `PGStore` method signatures.
  - Keep every resulting file at or below ~500 lines.

## Phase 2: Formatting and Verification

- [x] **2.1 Format and verify packages and architecture**
  - Run `gofmt -s -w` on all touched Go files and verify line counts.
  - Run `go vet ./...`, `go test -race -count=1 ./internal/tui/... ./internal/store/...`, `ctx agent arch check`, and `ctx agent spec validate`.
