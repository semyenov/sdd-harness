# Proposal: Task Context Assembly for SDD Agents

## Why

Agents launched locally via `ctx chat` or `ctx tui` (`agy`, `codex`, `pigo`) currently start with minimal context:

1. **No MCP auto-wiring for local agents:** `ctxclient.BuildAgentCommand` writes hook files (`.agents/hooks.json`, `.codex/hooks.json`, `.pi/config.json`) but does not wire the `control-plane` (`/mcp`) or `OpenViking` (`/mcp`) MCP servers for local worktree runs.
2. **Empty `.context/materials/`:** `harness.MaterializeContext` supports deterministic H2 sharding under `.context/materials/`, yet `PrepareWorktree`, `UpdateWorktreePhase`, and `SyncWorktreeContext` never assemble or materialize relevant task documents.
3. **Sparse hook orientation:** `SessionStart` emits a single line without open `tasks.md` items, materialized material index, or MCP tool guidance, and `BeforeTurn` does not surface matching documents when the user references a new ticket ID (e.g., `RISKINT-168`).

## What Changes

Introduce a four-layer "Push L0/L1 + Pull L2" context delivery pipeline (`task-context-assembly`):

1. **Hybrid Task Context Pack API & MCP (`internal/openviking`, `internal/api`, `internal/mcp`):**
   - Add `Find(ctx, query, limit)` semantic retrieval to `internal/openviking/client.go` calling OpenViking `POST /api/v1/search/find` (`bge-m3` vectors).
   - Expose `POST /api/v1/context/pack` on `control-plane` assembling a budgeted, deduplicated pack from: pinned spec, active `zone=team` decisions, Postgres FTS/exact-ID search, and OpenViking semantic search (gracefully degrading to Postgres-only when OpenViking is unavailable).
   - Expose `sdd_get_context_pack` on `/mcp` so agents can pull a fresh task pack on demand.
2. **Local MCP Auto-Wiring (`internal/ctxclient/chat.go`):**
   - Automatically generate git-excluded MCP configs alongside hooks for `agy` (`.agents/mcp_config.json`), `codex` (`.codex/config.toml`), and `pigo` (`.pi/config.json`) with `0600` permissions and zero tracked secrets.
3. **Worktree Materialization (`internal/ctxclient/worktree.go`):**
   - Assemble and materialize `.context/{brief.md,spec.md,materials/}` (including H2 shards for large docs) in `PrepareWorktree`, `SyncWorktreeContext`, and `UpdateWorktreePhase` using spec slug, branch name, local `proposal.md` summary/ticket IDs, and pinned URIs.
4. **Rich `SessionStart` & Just-in-Time `BeforeTurn` Hooks (`internal/harness/engine.go`, `internal/harness/daemon.go`):**
   - Enrich `SessionStart` `InjectContext` (bounded <= 1800 bytes) with phase, pinned spec SHA, open `tasks.md` items, `.context/materials/` index, and MCP hints.
   - Add bounded (<= 150 ms timeout) ticket-ID lookup (`[A-Z]{2,12}-\d+`, `ADR-\d+`) in `BeforeTurn` surfacing relevant `viking://` URIs when mentioned in a user prompt.

## Non-Goals

- Injecting full L2 document bodies directly into system prompts (L2 lives on disk under `.context/materials/` or behind MCP tools).
- Modifying upstream OpenViking or Bifrost code.
- Adding third-party dependencies to `cmd/harness-hook`.
