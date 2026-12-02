# Design: Task Context Assembly (`task-context-assembly`)

## Architecture Overview

Context flows through four bounded layers:

1. **Push L0/L1 at `SessionStart` (`internal/harness/engine.go`):**
   - Reads `.context/session.json`, active change `tasks.md` open `- [ ]` lines (up to 10), and `.context/materials/` filenames.
   - Injects a compact orientation block (<= 1800 bytes) reminding the agent of phase constraints, open tasks, materialized files, and available MCP servers (`sdd-control-plane`, `openviking`).
2. **Hybrid Context Pack (`POST /api/v1/context/pack` + MCP `sdd_get_context_pack`):**
   - Request fields: `query`, `spec_slug`, `pinned_uris`, `include_team_decisions` (default true), `limit` (default 8, max 16), `max_bytes` (default 120000).
   - Candidate sources merged and deduplicated by `viking_uri`:
     1. Explicit `pinned_uris` (highest priority)
     2. Active `zone=team` decisions (`ListActiveMaterials([ZoneTeam])`)
     3. Postgres FTS + exact-ID hits (`SearchMaterials`)
     4. OpenViking semantic hits (`Searcher.Find`, best-effort with graceful fallback if OpenViking is offline or returns an error) resolved to full active materials in Postgres by `viking_uri`.
   - Applies strict item count (`limit`) and cumulative byte budget (`max_bytes`) before returning `ContextPack` (`spec`, `materials`, `total_bytes`, `semantic_used`).
3. **Worktree Materialization (`internal/ctxclient/worktree.go`):**
   - Extracts task query from `specSlug`, branch name, and active `openspec/changes/*/proposal.md` heading/ticket IDs.
   - Calls `Client.BuildContextPack` when `control-plane` is reachable and passes resulting `[]harness.ContextMaterial` into `harness.MaterializeContext` (preserving `.git/info/exclude` cleanliness and automatic >12 KB H2 sharding).
   - Degrades gracefully when offline (keeps existing `.context/spec.md` and writes `.context/brief.md` without failing).
4. **Local Agent MCP Auto-Wiring (`internal/ctxclient/chat.go`):**
   - Writes git-excluded, `0600`-permissioned MCP configurations alongside hooks:
     - `agy`: `.agents/mcp_config.json`
     - `codex`: `.codex/config.toml` (only if absent or managed by `sdd-harness`, using `bearer_token_env_var = "CONTROL_PLANE_TOKEN"` so no raw token is written to TOML)
     - `pigo`: `mcp.servers` merged into `.pi/config.json`
   - Passes `OPENVIKING_URL`, `OPENVIKING_API_KEY`, `CONTROL_PLANE_URL`, and `CONTROL_PLANE_TOKEN` in child env.
5. **Just-in-Time Ticket Lookup on `BeforeTurn` (`internal/harness/daemon.go`, `internal/harness/engine.go`):**
   - Extracts unique ticket/ADR identifiers (`\b[A-Z]{2,12}-\d+\b`) from `req.Prompt` (max 3 per turn).
   - Invokes optional `OnLookupContext(ctx, query)` callback with a strict 150 ms deadline; if hits are returned, appends compact `Relevant context for <ID>: <title> (<viking_uri>)` hints to `InjectContext`.

## Safety & Invariants

- `cmd/harness-hook`, `internal/hookwire`, and `internal/adapters/*` remain 100% Go standard library.
- All generated `.context/`, `.agents/`, `.codex/`, and `.pi/` files are registered in `.git/info/exclude` so `git status` remains clean.
- Secret scanning and PII redaction remain fail-closed at ingestion and prompt boundaries; context packs only serve active, already-sanitized `confirmed` and `team` materials.
