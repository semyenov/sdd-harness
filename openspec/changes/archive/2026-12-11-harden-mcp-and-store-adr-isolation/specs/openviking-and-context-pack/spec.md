# Delta: openviking-and-context-pack (harden-mcp-and-store-adr-isolation)

## MODIFIED Requirements

### Requirement: Изоляция скоупа `ProjectID` и `RepoName` в MCP-инструментах `sdd_list_adrs` и `sdd_get_adr`

MCP tools `sdd_list_adrs` and `sdd_get_adr` (`internal/mcp/server.go`) MUST enforce project isolation, support the `repo_id` alias alongside `repo_name` (preferring explicit `repo_id`, then explicit `repo_name`), and preserve platform ADR accessibility for service-repo agents carrying `X-CTX-Repo-ID`:
- When `sdd_list_adrs` is called with an empty or whitespace-only `project_id`, the handler MUST reject the call with a clear validation error without querying `repo.ListADRs`.
- When `sdd_list_adrs` is called with `scope == "platform"` (`contracts.ADRScopePlatform`) and neither explicit `repo_id` nor `repo_name` is supplied, the handler MUST NOT apply the `X-CTX-Repo-ID` header/context filter (`ADRFilter.RepoName` MUST remain empty) so service-repo agents can list platform ADRs within their `project_id`. If explicit `repo_id` or `repo_name` IS supplied, the handler MUST filter by that explicit repository.
- When `sdd_list_adrs` is called with any other `scope` (empty or `"service"`), the handler MUST apply `effectiveRepoID(ctx, in.RepoID, in.RepoName)` (falling back to `X-CTX-Repo-ID`) alongside the trimmed `project_id`.
- When `sdd_get_adr` is called with a non-empty `id` (`repo.GetADR`):
  - If `project_id` is supplied and does not match `rec.ProjectID` (case-insensitive trimmed comparison), the handler MUST reject with `store.ErrNotFound` without disclosing cross-project ADR existence.
  - If `rec.Scope == contracts.ADRScopePlatform` and `strings.TrimSpace(rec.RepoName) == ""` and no explicit `repo_id` or `repo_name` argument was supplied, the handler MUST NOT reject the ADR solely because `X-CTX-Repo-ID` is set on the request (while still enforcing `project_id`).
  - Otherwise, if an explicit `repo_id`/`repo_name` or header-derived `X-CTX-Repo-ID` is present and does not match `rec.RepoName`, the handler MUST reject with `store.ErrNotFound`.
- When `sdd_get_adr` is called without `id` (lookup by `source_path`), the handler MUST require non-empty trimmed `project_id` and non-empty trimmed `source_path`, returning a validation error if either is missing, and MUST pass resolved `project_id` and `effectiveRepoID(ctx, in.RepoID, in.RepoName)` to `repo.GetADRBySource`.

#### Scenario: sdd_list_adrs rejects empty project_id
- **GIVEN** ADRs exist in `proj-a` and `proj-b`
- **WHEN** an MCP client calls `sdd_list_adrs` with an empty or whitespace-only `project_id`
- **THEN** the tool returns a validation error stating `project_id` is required and returns no ADRs from any project

#### Scenario: sdd_list_adrs allows service-repo agents to list platform ADRs under X-CTX-Repo-ID
- **GIVEN** a `scope=platform` ADR with empty `RepoName` in `proj-a`, a `scope=platform` ADR in `proj-b`, and a service-repo MCP request with `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_list_adrs` with `project_id: "proj-a"`, `scope: "platform"`, and no explicit `repo_name` or `repo_id`
- **THEN** the `proj-a` platform ADR is returned without being filtered out by `X-CTX-Repo-ID`
- **AND** the `proj-b` platform ADR is excluded

#### Scenario: sdd_list_adrs applies X-CTX-Repo-ID for service scope and honors repo_id alias
- **GIVEN** service ADRs exist for `org/repo-a` and `org/repo-b` in `proj-a` and the request carries `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_list_adrs` with `project_id: "proj-a"` and omitted `repo_name`/`repo_id`, and then calls `sdd_list_adrs` with `project_id: "proj-a"` and `repo_id: "org/repo-b"`
- **THEN** the first call returns only `org/repo-a` ADRs and the second call returns only `org/repo-b` ADRs

#### Scenario: sdd_get_adr by id allows platform ADR with empty RepoName under X-CTX-Repo-ID while enforcing project_id
- **GIVEN** a `scope=platform` ADR `adrPlatA` with empty `RepoName` in `proj-a`, a `scope=platform` ADR `adrPlatB` with empty `RepoName` in `proj-b`, and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `id: adrPlatA.ID, project_id: "proj-a"` and then with `id: adrPlatB.ID, project_id: "proj-a"`
- **THEN** the first call succeeds and returns `adrPlatA`, while the second call is rejected with `store.ErrNotFound`

#### Scenario: sdd_get_adr by id rejects cross-repo service ADR and cross-project ADR
- **GIVEN** a service ADR `adrB` in `(proj-a, org/repo-b)` and an ADR `adrOtherProj` in `(proj-b, org/repo-a)`, and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `id: adrB.ID, project_id: "proj-a"` or `id: adrOtherProj.ID, project_id: "proj-a"`
- **THEN** both calls return `store.ErrNotFound` without disclosing ADR content

#### Scenario: sdd_get_adr by source_path requires project_id and supports repo_id alias
- **GIVEN** an ADR at `(proj-a, org/repo-b, docs/adr/0001-b.md)` and a request carrying `X-CTX-Repo-ID: org/repo-a`
- **WHEN** the client calls `sdd_get_adr` with `source_path: "docs/adr/0001-b.md"` and empty `project_id`, and then calls with `project_id: "proj-a"`, `repo_id: "org/repo-b"`, `source_path: "docs/adr/0001-b.md"`
- **THEN** the first call fails with a validation error requiring `project_id`, and the second call returns the `org/repo-b` ADR

## ADDED Requirements

### Requirement: MCP Limit Clamping, Empty-Slug Validation, and NewHandler Modularization

The MCP server (`internal/mcp/server.go`) MUST bound list limits, validate required spec slugs, and keep handler construction modular:
- When `sdd_list_adrs` or `sdd_list_decisions` is called, the handler MUST normalize `limit` so that values `<= 0` (omitted, zero, or negative) default to `20` and values `> 100` are clamped to `100`.
- When `sdd_get_spec` is called with an empty or whitespace-only `slug`, the handler MUST return a clear validation error without querying the store.
- `NewHandler` in `internal/mcp/server.go` MUST be decomposed into cohesive per-tool registration helpers so every non-test function in `internal/mcp/server.go` remains within the `120 LOC` erosion budget while preserving all registered MCP tool names and contracts.

#### Scenario: sdd_list_adrs and sdd_list_decisions clamp omitted, negative, and oversized limits
- **GIVEN** more than 105 ADRs in `proj-a` and more than 105 team decisions in the store
- **WHEN** a client calls `sdd_list_adrs` and `sdd_list_decisions` with `limit: 0`, `limit: -5`, and `limit: 500`
- **THEN** calls with `limit: 0` and `limit: -5` each return at most 20 items without error, and calls with `limit: 500` return at most 100 items

#### Scenario: sdd_get_spec rejects empty or whitespace-only slug
- **GIVEN** a running MCP handler backed by a store containing specs
- **WHEN** a client calls `sdd_get_spec` with `slug: ""` or `slug: "   "`
- **THEN** the tool returns a validation error indicating `slug` is required

#### Scenario: NewHandler decomposition satisfies 120 LOC non-test function budget
- **GIVEN** the refactored `internal/mcp/server.go` with per-tool registration helpers
- **WHEN** `ctx agent arch check --dir .` evaluates function line-count erosion budgets
- **THEN** `NewHandler` and every other non-test function in `internal/mcp/server.go` are at most 120 LOC and all existing MCP tools remain registered and functional
