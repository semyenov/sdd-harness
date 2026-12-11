---
wave: 1
owned_paths:
  - internal/mcp/server.go
  - internal/mcp/adr_scope_test.go
  - internal/mcp/server_test.go
  - internal/store/adrs_postgres.go
  - internal/store/adrs_memory.go
  - internal/store/adrs_pg_test.go
---
# Proposal: harden-mcp-and-store-adr-isolation

## Why

Audit of the Streamable HTTP MCP server (`internal/mcp/server.go`) and the PostgreSQL 17 ADR persistence layer (`internal/store/adrs_postgres.go`) identified concrete project-isolation, usability, input-validation, and parity defects:

1. **Cross-project ADR leakage in MCP tools:** `sdd_list_adrs` passes an empty `project_id` directly to `repo.ListADRs`, which omits the `project_id` predicate and returns ADRs across all projects. `sdd_get_adr` by `source_path` does not validate non-empty `project_id` or `source_path`.
2. **Broken platform ADR access under `X-CTX-Repo-ID`:** Service-repo agents always send `X-CTX-Repo-ID`, which `sdd_list_adrs` and `sdd_get_adr` unconditionally apply as a `repo_name` filter. As a result, agents cannot list `scope: "platform"` ADRs or fetch a `scope: "platform"` ADR with empty `RepoName` by ID unless they omit the repository header. Additionally, `sdd_list_adrs` and `sdd_get_adr` only accept `repo_name` and lack the `repo_id` alias supported by other MCP tools.
3. **Unbounded MCP limits, empty spec slug, and `NewHandler` erosion:** `sdd_list_adrs` and `sdd_list_decisions` do not clamp `limit` (allowing unbounded queries or negative slice bounds), `sdd_get_spec` does not reject empty `slug`, and `NewHandler` is 220 LOC (exceeding the 120 LOC non-test function erosion budget).
4. **PostgreSQL ADR store parity and cross-project link gaps:** Unlike `MemoryStore.CreateADRLink`, `PGStore.CreateADRLink` inserts directly into `adr_links` without validating UUIDs, verifying both ADRs exist, or enforcing `from.ProjectID == to.ProjectID`, allowing cross-project ADR links and leaking raw `pgconn.PgError` on invalid UUIDs or missing rows. `PGStore.GetADR`, `ApproveADR`, and `SupersedeADR` also leak raw `pgconn.PgError` on malformed UUIDs. Finally, `PGStore.ListADRs` does not escape `%`/`_` wildcards in `filter.Query` and omits `ticket_key` from text search, diverging from `MemoryStore.ListADRs`.

## What Changes

1. **MCP ADR isolation, platform ADR accessibility, and `repo_id` alias (`internal/mcp/server.go`):**
   - Require non-empty `project_id` in `sdd_list_adrs` and in `sdd_get_adr` by `source_path` (plus non-empty `source_path`), and preserve `store.ErrNotFound` rejection on cross-project `id` lookup when `project_id` is supplied.
   - Do not apply `X-CTX-Repo-ID` header filtering in `sdd_list_adrs` when `scope == "platform"` and no explicit `repo_id`/`repo_name` is supplied, and do not reject a `scope == "platform"` ADR with empty `RepoName` in `sdd_get_adr` by `id` solely because `X-CTX-Repo-ID` is set (while still enforcing `project_id`).
   - Accept `repo_id` alongside `repo_name` on both `sdd_list_adrs` and `sdd_get_adr`.
2. **MCP input validation and `NewHandler` modularization (`internal/mcp/server.go`):**
   - Clamp `limit` on `sdd_list_adrs` and `sdd_list_decisions` (default `20`, max `100`, values `<= 0` defaulted to `20`).
   - Reject empty or whitespace-only `slug` in `sdd_get_spec`.
   - Split `NewHandler` into cohesive per-tool registration helpers so every non-test function in `internal/mcp/server.go` stays within `<= 120 LOC`.
3. **PostgreSQL ADR store parity and cross-project link enforcement (`internal/store/adrs_postgres.go`, `internal/store/adrs_memory.go`):**
   - Validate UUIDs, verify both source and target ADRs exist (`store.ErrNotFound` if missing or invalid UUID), and enforce `from.ProjectID == to.ProjectID` in `PGStore.CreateADRLink` matching `MemoryStore`.
   - Validate UUID inputs and return `store.ErrNotFound` for malformed UUIDs in `PGStore.GetADR`, `PGStore.ApproveADR`, and `PGStore.SupersedeADR`.
   - Escape `filter.Query` via `escapeLikePattern` with `ESCAPE '\'` and include `COALESCE(ticket_key, '')` in `PGStore.ListADRs` to match `MemoryStore.ListADRs`.
4. **Automated verification (`internal/mcp/adr_scope_test.go`, `internal/mcp/server_test.go`, `internal/store/adrs_pg_test.go`):**
   - Add hermetic MCP unit tests and isolated PostgreSQL 17 integration tests covering every new and modified scenario.

## Boundaries & Constraints

- **Always:** Keep pure Go 1.26+, single `go.mod`, PostgreSQL 17 with `pgx/v5`, existing C3 import boundaries in `openspec/architecture.yaml`, and hermetic tests (with `openIsolatedPostgresStore(t)` for `internal/store/adrs_pg_test.go`). Keep every non-test function in `internal/mcp/server.go` within 120 LOC.
- **Ask First:** Any SQL schema migration, new database constraint, or breaking change to existing MCP tool names or REST endpoints.
- **Never:** Modify files outside `owned_paths` and `openspec/changes/harden-mcp-and-store-adr-isolation/`, bypass SDD phase gates, weaken existing tests in `internal/mcp/adr_scope_test.go` / `repo_isolation_test.go` / `wired_scoping_test.go`, or log raw PII, credentials, or secrets.

## Non-Goals

- Adding PostgreSQL SQL migrations or triggers for `adr_links` (cross-project link enforcement is implemented at the `PGStore` layer for parity with `MemoryStore`).
- Changing Huma v2 REST API endpoints under `/api/v1/adrs`, SSR Web UI templates under `/adrs`, or `internal/contextpack`.
- Changing `sdd_search_context` default limit (`10`) or `sdd_propose_note` governance behavior.
