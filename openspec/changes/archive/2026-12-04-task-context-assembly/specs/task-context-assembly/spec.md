# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Hybrid Task Context Pack Assembly API and MCP Tool
The `control-plane` SHALL expose `POST /api/v1/context/pack` and MCP tool `sdd_get_context_pack` that assemble a deduplicated, byte-budgeted set of active `confirmed` and `team` materials combining pinned URIs, active team decisions, Postgres FTS/exact-ID search, and best-effort OpenViking semantic search.

#### Scenario: Hybrid context pack merges team decisions, Postgres FTS, and OpenViking semantic hits
- **GIVEN** active `confirmed` materials and an approved `team` decision exist in `control-plane` and OpenViking returns a semantic hit
- **WHEN** an authenticated actor calls `POST /api/v1/context/pack` with a query and `max_bytes` budget
- **THEN** `control-plane` returns HTTP `200 OK` with deduplicated materials ordered by priority (pinned, team decisions, hybrid search) whose cumulative size respects `max_bytes`

#### Scenario: Context pack degrades cleanly when OpenViking semantic search is unavailable
- **GIVEN** OpenViking semantic search returns an error or is unconfigured
- **WHEN** an authenticated actor calls `POST /api/v1/context/pack`
- **THEN** `control-plane` returns HTTP `200 OK` with Postgres FTS and team decision materials and sets `semantic_used = false`

### Requirement: Local Worktree MCP Auto-Wiring for SDD Agents
`ctxclient.BuildAgentCommand` SHALL generate git-excluded MCP configurations pointing to `control-plane` (`/mcp`) and `OpenViking` (`/mcp`) alongside hook configurations for `agy`, `codex`, and `pigo` without dirtying `git status`.

#### Scenario: Launching agy, codex, or pigo configures hooks and MCP excluded from git
- **GIVEN** a clean git worktree and `CONTROL_PLANE_URL`
- **WHEN** `ctxclient.BuildAgentCommand` prepares `agy`, `codex`, or `pigo`
- **THEN** the corresponding MCP config file is written under `.agents/mcp_config.json`, `.codex/config.toml`, or `.pi-go/config.json`, registered in `.git/info/exclude`, and `git status --porcelain` remains empty

### Requirement: Automatic Worktree Materialization of Task Context Pack
`ctxclient.PrepareWorktree` and `ctxclient.SyncWorktreeContext` SHALL fetch a Task Context Pack from `control-plane` when reachable and materialize it into `.context/{brief.md,spec.md,materials/}` with automatic H2 sharding for large documents.

#### Scenario: SyncWorktreeContext populates .context/materials/ from control-plane context pack
- **GIVEN** a worktree with `.context/session.json` and reachable `control-plane` containing relevant materials
- **WHEN** `SyncWorktreeContext` runs
- **THEN** `.context/materials/` is populated with sanitized Markdown files referenced in `.context/brief.md` while keeping `git status` clean

### Requirement: Rich SessionStart Orientation and Just-in-Time BeforeTurn Ticket Hints
The `harnessd` engine SHALL inject a bounded `SessionStart` orientation summary (phase, pinned spec, open `tasks.md` items, `.context/materials/` index, and MCP hints) and perform a bounded (<= 150 ms) ticket-ID context lookup on `BeforeTurn` when the prompt mentions a ticket or ADR identifier.

#### Scenario: SessionStart surfaces open tasks.md items and materialized context index
- **GIVEN** a worktree containing an active OpenSpec `tasks.md` with unchecked items and materialized files in `.context/materials/`
- **WHEN** `SessionStart` fires
- **THEN** `harnessd` returns `InjectContext` containing the active phase, unchecked task lines, materialized file names, and MCP guidance within the size budget

#### Scenario: BeforeTurn injects concise context hints for ticket IDs in prompt
- **GIVEN** `harnessd` is configured with a context lookup callback returning matching materials for `RISKINT-168`
- **WHEN** `BeforeTurn` receives a prompt mentioning `RISKINT-168`
- **THEN** `harnessd` injects concise matching titles and `viking://` URIs into `InjectContext` without blocking the turn
