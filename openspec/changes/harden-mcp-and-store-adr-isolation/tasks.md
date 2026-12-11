# Tasks: harden-mcp-and-store-adr-isolation

## Phase 1: PostgreSQL ADR Store Parity and Isolation

- [x] **1.1 Add UUID validation and cross-project link enforcement in `internal/store/adrs_postgres.go`**
  - Add a `parseADRUUID` helper returning `ErrNotFound` for malformed UUIDs.
  - Validate UUID inputs in `PGStore.GetADR`, `PGStore.ApproveADR`, `PGStore.SupersedeADR` (preserving `oldID == newID` self-supersede error), and `PGStore.CreateADRLink`.
  - In `PGStore.CreateADRLink`, verify both source and target ADRs exist (`ErrNotFound` if missing or FK `23503`) and enforce `from.ProjectID == to.ProjectID` returning `cannot link ADRs across different projects` matching `internal/store/adrs_memory.go`.
- [x] **1.2 Fix ILIKE wildcard escaping and `ticket_key` search parity in `internal/store/adrs_postgres.go`**
  - Escape `filter.Query` via `escapeLikePattern` with `ESCAPE '\'` on every `ILIKE` clause in `PGStore.ListADRs`.
  - Include `COALESCE(ticket_key, '') ILIKE $n ESCAPE '\'` alongside `title`, `body_md`, and `source_path` matching `internal/store/adrs_memory.go`.
- [x] **1.3 Add isolated PostgreSQL 17 ADR store tests in `internal/store/adrs_pg_test.go`**
  - Add `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` using `openIsolatedPostgresStore(t)` covering cross-project `CreateADRLink` rejection, missing/malformed UUID `ErrNotFound` for `CreateADRLink`/`GetADR`/`ApproveADR`/`SupersedeADR`, literal `%`/`_` escaping in `ListADRs`, and `ticket_key` search parity with `MemoryStore`.

## Phase 2: MCP ADR Isolation, Validation, and `NewHandler` Modularization

- [x] **2.1 Harden MCP ADR scoping, platform ADR access, `repo_id` alias, limit clamping, and slug validation in `internal/mcp/server.go`**
  - Require non-empty `project_id` in `sdd_list_adrs` and require non-empty `project_id` and `source_path` in `sdd_get_adr` when `id` is empty.
  - Add `repo_id` alias alongside `repo_name` in `listADRsIn` and `getADRIn` with `explicitRepoID` helper.
  - For `scope == "platform"` in `sdd_list_adrs` without explicit `repo_id`/`repo_name`, skip `X-CTX-Repo-ID` header fallback; in `sdd_get_adr` by `id`, do not reject `scope == "platform"` ADRs with empty `RepoName` solely because `X-CTX-Repo-ID` is set (while still enforcing `project_id`).
  - Add `clampMCPLimit(limit, 20, 100)` and apply to `sdd_list_adrs` and `sdd_list_decisions`.
  - Reject empty or whitespace-only `slug` in `sdd_get_spec`.
- [x] **2.2 Modularize `NewHandler` in `internal/mcp/server.go`**
  - Extract cohesive per-tool registration helpers (`registerGetSpecTool`, `registerSearchContextTool`, `registerListDecisionsTool`, `registerListADRsTool`, `registerGetADRTool`, `registerGetContextPackTool`, `registerProposeNoteTool`) so every non-test function stays within 120 LOC.
- [x] **2.3 Add MCP unit tests in `internal/mcp/adr_scope_test.go` and `internal/mcp/server_test.go`**
  - Add `TestMCPADRProjectValidationAndPlatformAccess` and `TestMCPADRLimitClamping` in `internal/mcp/adr_scope_test.go`.
  - Add `TestMCPListDecisionsLimitClampingAndEmptySpecSlug` in `internal/mcp/server_test.go`.
  - Confirm existing tests in `adr_scope_test.go`, `repo_isolation_test.go`, `wired_scoping_test.go`, and `server_test.go` pass without weakening.

## Phase 3: Full Verification

- [x] **3.1 Run all verification gates**
  - Run `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` against a disposable PostgreSQL 17 container and remove the container afterward.
  - Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
