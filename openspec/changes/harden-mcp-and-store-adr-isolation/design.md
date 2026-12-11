# Design: harden-mcp-and-store-adr-isolation

## Architecture

This change hardens ADR tenant/project isolation, platform ADR accessibility, MCP input validation, and PostgreSQL/MemoryStore ADR parity strictly within the existing C3 components `mcp` (`internal/mcp`) and `store` (`internal/store`) declared in `openspec/architecture.yaml`. No new component dependencies, external libraries, or SQL migrations are introduced.

### 1. MCP ADR Isolation, Platform Accessibility, and `repo_id` Alias (`internal/mcp/server.go`)

- **Shared explicit repository helper:** Add a small helper `explicitRepoID(candidates ...string) string` that returns the first non-empty sanitized repository ID from explicit tool arguments (`in.RepoID`, `in.RepoName`) without falling back to `X-CTX-Repo-ID` context. `effectiveRepoID(ctx, candidates...)` delegates to `explicitRepoID` and then falls back to `repoIDFromContext(ctx)`.
- **`sdd_list_adrs` (`listADRsIn`):**
  - Add `RepoID string` (`json:"repo_id,omitempty"`) alongside `RepoName string` (`json:"repo_name,omitempty"`).
  - Trim `in.ProjectID`; if empty, return `errors.New("project_id is required")` before calling `repo.ListADRs`.
  - Resolve `scope := contracts.ADRScope(strings.ToLower(strings.TrimSpace(in.Scope)))`.
  - Compute `repoName`:
    - If `scope == contracts.ADRScopePlatform`: use `explicitRepoID(in.RepoID, in.RepoName)` (leaving `repoName == ""` when the caller omits both `repo_id` and `repo_name`, even when `X-CTX-Repo-ID` is set on the request).
    - Otherwise: use `effectiveRepoID(ctx, in.RepoID, in.RepoName)` (preserving strict repo isolation from `X-CTX-Repo-ID` for service-scoped and unscoped queries).
  - Clamp `in.Limit` via `clampMCPLimit(in.Limit, defaultMCPListLimit, maxMCPListLimit)` (`20`, `100`).
- **`sdd_get_adr` (`getADRIn`):**
  - Add `RepoID string` (`json:"repo_id,omitempty"`) alongside `RepoName string` (`json:"repo_name,omitempty"`).
  - Compute `projectID := strings.TrimSpace(in.ProjectID)`, `explicitRepo := explicitRepoID(in.RepoID, in.RepoName)`, `headerRepo := repoIDFromContext(ctx)`, and `effectiveRepo := effectiveRepoID(ctx, in.RepoID, in.RepoName)`.
  - **By `id` (`strings.TrimSpace(in.ID) != ""`):**
    - Fetch `rec, err := repo.GetADR(ctx, id)`.
    - If `projectID != ""` and `!strings.EqualFold(strings.TrimSpace(rec.ProjectID), projectID)`: return `store.ErrNotFound`.
    - Repository check:
      - If `explicitRepo != ""`: require `strings.EqualFold(strings.TrimSpace(rec.RepoName), explicitRepo)`, else return `store.ErrNotFound`.
      - Else if `headerRepo != ""`: when `rec.Scope == contracts.ADRScopePlatform && strings.TrimSpace(rec.RepoName) == ""`, allow access (do not reject solely due to `X-CTX-Repo-ID`); otherwise require `strings.EqualFold(strings.TrimSpace(rec.RepoName), headerRepo)`, else return `store.ErrNotFound`.
  - **By `source_path` (`strings.TrimSpace(in.ID) == ""`):**
    - Require non-empty `projectID` (else return `errors.New("project_id is required when querying ADR by source_path")`) and non-empty `sourcePath := strings.TrimSpace(in.SourcePath)` (else return `errors.New("id or source_path is required")`).
    - Call `repo.GetADRBySource(ctx, projectID, effectiveRepo, sourcePath)`.

### 2. MCP Limit Clamping, Empty-Slug Validation, and `NewHandler` Decomposition (`internal/mcp/server.go`)

- **Limit clamping (`defaultMCPListLimit = 20`, `maxMCPListLimit = 100`):**
  - Helper `clampMCPLimit(limit, def, max int) int`: if `limit <= 0` return `def`; if `limit > max` return `max`; otherwise return `limit`.
  - Apply in both `sdd_list_adrs` (passed as `ADRFilter.Limit`) and `sdd_list_decisions` (applied to truncate `mats` after repo filtering).
- **Empty slug rejection in `sdd_get_spec`:**
  - After `slug := strings.TrimSpace(in.Slug)`, if `slug == ""`, return `errors.New("slug is required")` before calling `repo.GetSpecByRepoSlug` or `repo.GetSpecBySlug`.
- **Modularization of `NewHandler`:**
  - Move `listADRsIn`, `listADRsOut`, `getADRIn`, and `getADROut` to package-level private structs alongside the other tool input/output types.
  - Extract cohesive per-tool registration helpers:
    - `registerGetSpecTool(server *mcp.Server, repo store.Repository)`
    - `registerSearchContextTool(server *mcp.Server, repo store.Repository, ov openviking.Publisher)`
    - `registerListDecisionsTool(server *mcp.Server, repo store.Repository)`
    - `registerListADRsTool(server *mcp.Server, repo store.Repository)`
    - `registerGetADRTool(server *mcp.Server, repo store.Repository)`
    - `registerGetContextPackTool(server *mcp.Server, repo store.Repository, ov openviking.Publisher)`
    - `registerProposeNoteTool(server *mcp.Server, proposalSvc *service.ProposalService)`
  - `NewHandler` becomes a short wiring function (< 40 LOC), and every non-test function in `internal/mcp/server.go` remains well below the `120 LOC` erosion budget.

### 3. PostgreSQL ADR Store Parity and Cross-Project Link Enforcement (`internal/store/adrs_postgres.go`, `internal/store/adrs_memory.go`)

- **UUID pre-validation helper (`parseADRUUID`):**
  - Trim `id` and validate via `uuid.Parse`. Return `"", ErrNotFound` on parse failure so callers (`PGStore.GetADR`, `PGStore.ApproveADR`, `PGStore.SupersedeADR`, `PGStore.CreateADRLink`) never leak raw PostgreSQL `22P02` (`pgconn.PgError`) cast errors.
  - In `PGStore.SupersedeADR`, keep the `oldID == newID` self-supersede check before UUID parsing so self-supersede semantics remain identical to `MemoryStore.SupersedeADR`.
- **Cross-project and existence enforcement in `PGStore.CreateADRLink`:**
  - Keep `contracts.ValidADRLinkKind(kind)` and `fromID == toID` self-link checks first (matching `MemoryStore.CreateADRLink`).
  - Parse both `fromID` and `toID` via `parseADRUUID`; return `ErrNotFound` if either is malformed.
  - Query `SELECT id::text, project_id FROM adrs WHERE id IN ($1::uuid, $2::uuid)` (or two single-row lookups inside the method) to fetch `fromProjectID` and `toProjectID`.
  - If either ADR row is absent, return `ErrNotFound`.
  - If `fromProjectID != toProjectID`, return `errors.New("cannot link ADRs across different projects")` (matching `MemoryStore.CreateADRLink` verbatim, and mapping to HTTP 400 in `internal/api/routes_adrs.go` while `ErrNotFound` maps to HTTP 404).
  - Execute the `INSERT INTO adr_links ... ON CONFLICT ... RETURNING ...`; if a concurrent deletion triggers PostgreSQL FK violation `23503` (`isForeignKeyViolation(err)`), return `ErrNotFound`.
- **Safe `ILIKE` search and `ticket_key` parity in `PGStore.ListADRs`:**
  - Reuse package-local `escapeLikePattern` (from `internal/store/tasks_sessions_postgres.go`) on `q := strings.TrimSpace(filter.Query)`:
    `pArg := addArg("%" + escapeLikePattern(q) + "%")`.
  - Replace the search predicate with:
    `(title ILIKE %s ESCAPE '\' OR body_md ILIKE %s ESCAPE '\' OR source_path ILIKE %s ESCAPE '\' OR COALESCE(ticket_key, '') ILIKE %s ESCAPE '\')`.
  - `MemoryStore.ListADRs` already matches `Title`, `BodyMD`, `SourcePath`, and `TicketKey` via literal case-insensitive `strings.Contains`, ensuring parity across both implementations.

## Code Map

| File | Role and Planned Changes |
| --- | --- |
| `internal/mcp/server.go` | Require non-empty `project_id` in `sdd_list_adrs` and `sdd_get_adr` by `source_path`; allow platform ADR access under `X-CTX-Repo-ID`; add `repo_id` alias on ADR tools; clamp `limit` (`20` default, `100` max) on `sdd_list_adrs`/`sdd_list_decisions`; reject empty `slug` in `sdd_get_spec`; split `NewHandler` into per-tool helpers under 120 LOC |
| `internal/mcp/adr_scope_test.go` | Extend ADR MCP tests for empty `project_id` rejection, platform ADR listing/fetching under `X-CTX-Repo-ID`, cross-project platform ADR rejection, `repo_id` alias, `source_path` validation, and `sdd_list_adrs` limit clamping |
| `internal/mcp/server_test.go` | Add MCP tests for `sdd_list_decisions` limit clamping (default 20, max 100, negative/zero handling) and `sdd_get_spec` empty/whitespace `slug` rejection |
| `internal/store/adrs_postgres.go` | Add UUID validation returning `ErrNotFound` in `GetADR`, `ApproveADR`, `SupersedeADR`, `CreateADRLink`; enforce ADR existence and `from.ProjectID == to.ProjectID` in `CreateADRLink`; escape `filter.Query` via `escapeLikePattern` with `ESCAPE '\'` and add `COALESCE(ticket_key, '')` in `ListADRs` |
| `internal/store/adrs_memory.go` | Verify/align error semantics and trimming parity with `PGStore` (`CreateADRLink`, `SupersedeADR`, `ListADRs`) without breaking existing in-memory tests |
| `internal/store/adrs_pg_test.go` | Add isolated PostgreSQL 17 tests (using `openIsolatedPostgresStore(t)`) for cross-project `CreateADRLink` rejection, missing/malformed UUID `ErrNotFound` across `CreateADRLink`/`GetADR`/`ApproveADR`/`SupersedeADR`, `%`/`_` literal escaping in `ListADRs`, and `ticket_key` search parity |

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-11. Adversarial review pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=4 (1 high, 2 medium, 1 low), defer=3 (bound platform ADR get-by-id without explicit repo_id matches spec literally; pre-existing SupersedeADR cross-project error parity; pre-existing 155-LOC UpsertADR), reject=0`. Patched: (1) gated unbound platform ADR `headerRepo` exemption in `sdd_get_adr` on non-empty `projectID` to close cross-project bypass when `project_id` is omitted; (2) wrapped `PGStore.CreateADRLink` existence/project checks (`FOR SHARE` ordered deterministically by UUID) and `INSERT` in a single `pgx.Tx` to eliminate TOCTOU; (3) added `parseADRUUID` validation and canonical UUID comparison in `PGStore.DeleteADRLink` and `PGStore.ListADRLinks` (with `normalizeMemoryADRID` parity in `MemoryStore`); (4) closed MCP and store test coverage gaps (omitted `project_id` cross-project platform ADR rejection, bound platform ADR rejection/explicit access, `repo_id` vs `repo_name` precedence, limit boundaries `20`/`100`/`101`, backslash `\` ILIKE escaping, valid-UUID self-supersede, duplicate link idempotency, `DeleteADRLink`/`ListADRLinks` invalid & uppercase UUIDs, and fast non-DB `MemoryStore` parity test).

## Verification Strategy

### Scenario -> Test Mapping

| OpenSpec Scenario | Automated Test | File |
| --- | --- | --- |
| `sdd_list_adrs rejects empty project_id` | `TestMCPADRProjectValidationAndPlatformAccess` | `internal/mcp/adr_scope_test.go` |
| `sdd_list_adrs allows service-repo agents to list platform ADRs under X-CTX-Repo-ID` | `TestMCPADRProjectValidationAndPlatformAccess` | `internal/mcp/adr_scope_test.go` |
| `sdd_list_adrs applies X-CTX-Repo-ID for service scope and honors repo_id alias` | `TestMCPADRScopeIsolationAndEffectiveRepoID` & `TestMCPADRProjectValidationAndPlatformAccess` | `internal/mcp/adr_scope_test.go` |
| `sdd_get_adr by id allows platform ADR with empty RepoName under X-CTX-Repo-ID while enforcing project_id` | `TestMCPADRProjectValidationAndPlatformAccess` | `internal/mcp/adr_scope_test.go` |
| `sdd_get_adr by id rejects cross-repo service ADR and cross-project ADR` | `TestMCPADRScopeIsolationAndEffectiveRepoID` | `internal/mcp/adr_scope_test.go` |
| `sdd_get_adr by source_path requires project_id and supports repo_id alias` | `TestMCPADRProjectValidationAndPlatformAccess` | `internal/mcp/adr_scope_test.go` |
| `sdd_list_adrs and sdd_list_decisions clamp omitted, negative, and oversized limits` | `TestMCPADRLimitClamping` & `TestMCPListDecisionsLimitClampingAndEmptySpecSlug` | `internal/mcp/adr_scope_test.go`, `internal/mcp/server_test.go` |
| `sdd_get_spec rejects empty or whitespace-only slug` | `TestMCPListDecisionsLimitClampingAndEmptySpecSlug` | `internal/mcp/server_test.go` |
| `NewHandler decomposition satisfies 120 LOC non-test function budget` | `ctx agent arch check --dir .` (erosion fitness check) | `internal/mcp/server.go` |
| `PGStore.CreateADRLink rejects cross-project links matching MemoryStore` | `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` | `internal/store/adrs_pg_test.go` |
| `PGStore.CreateADRLink returns ErrNotFound for missing ADR or malformed UUID` | `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` | `internal/store/adrs_pg_test.go` |
| `PGStore.GetADR, ApproveADR, and SupersedeADR return ErrNotFound for malformed UUIDs` | `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` | `internal/store/adrs_pg_test.go` |
| `PGStore.ListADRs treats % and _ in query as literal characters` | `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` | `internal/store/adrs_pg_test.go` |
| `PGStore.ListADRs matches ADRs by ticket_key with MemoryStore parity` | `TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity` | `internal/store/adrs_pg_test.go` |

### Gate Verification Commands

1. `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
2. `ctx agent arch check --dir .` (C3 import boundaries and 120 LOC function erosion budget)
3. Disposable PostgreSQL 17 integration test run: `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (removing the temporary container afterward)
