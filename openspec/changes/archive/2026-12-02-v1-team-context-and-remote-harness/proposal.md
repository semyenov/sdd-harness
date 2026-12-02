# Proposal: v1 Team Context Hub and Remote SDD Harness

## Why

Engineering teams using AI coding agents suffer from two recurring failure modes observed across earlier local workspace prototypes (`rint-workspace-new` and `herdr-workspace`):

1. **Fragmented and unverified team context:** Specifications, architecture decisions, Git documentation, and Confluence Data Center pages live in disconnected tools. Agents either miss current decisions, suffer prompt bloat from manual copy-paste, or risk mixing private drafts with authoritative team truth.
2. **Unenforced SDD discipline on remote/containerized agents:** Prompt-only instructions cannot guarantee that an agent stays inside its assigned `git worktree`, respects Spec-Driven Development phase boundaries (`spec` vs `implement` vs `review`), avoids leaking secrets, or passes deterministic tests before claiming completion.

Previous prototypes also grew to 60k+ LOC because UI layers, personal mail/chat feeds, and multi-store synchronization eclipsed the core infrastructure.

## What Changes

Introduce a clean, 100% Go platform (`sdd-harness`) deployed via Docker Compose (and portable directly to a remote Linux VM) that implements **strictly two capabilities** plus their Docker runtime/proxy foundation:

1. **Shared Team Context (`team-context-hub`):**
   - `control-plane` service in Go (Huma v2 OpenAPI 3.1 + `humachi` + `huma/v2/sse`, PostgreSQL 17 with `pgvector`/`pg_trgm`/Russian FTS/`LISTEN/NOTIFY`, `riverqueue/river` background jobs, and Streamable HTTP MCP `/mcp`).
   - Deterministic synchronization of **Git repositories** (code docs, ADRs, `openspec/` specs with exact `commit_sha`) and **Confluence Data Center** (internal URL, PAT/Basic auth, custom CA support, `body.view` HTML-to-Markdown via `html-to-markdown/v2`, `page_id + version`).
   - Integration with **OpenViking** (`ghcr.io/volcengine/openviking:latest`, `viking://` virtual filesystem with L0/L1/L2 progressive loading and `/mcp`) using its Go HTTP client, behind strict PII redaction, fail-closed secret scanning, and explicit human SHA-256 approval for agent proposals.
2. **Remote SDD Harness (`remote-sdd-harness`):**
   - Local daemon `harnessd` (Unix domain socket `/run/harness/harnessd.sock`) and stdlib-only `harness-hook` binary (<5 ms startup) running inside the `agent-host` container.
   - Unified hook protocol with native adapters for **`pi-go`** (`dimetron/pi-go`, primary pure-Go agent), **`codex` CLI**, and **`agy` (Antigravity CLI)**.
   - Deterministic enforcement of SDD phases (`spec`, `implement`, `review`), `git worktree` isolation, `cel-go` policy rules, secret blocking, SHA-256 file write provenance (`O_NOFOLLOW`), live `.context/` worktree synchronization on SSE `spec.updated` / `context.updated` events, and a `Stop` verification gate (`.harness/checks.json` + circuit breaker + `admission.json`).
3. **Docker Runtime and LLM Proxy (`docker-runtime-and-proxy`):**
   - Five-service `docker-compose.yml`: `postgres` (PG 17 + `pgvector`), `llm-proxy` (`maximhq/bifrost`, Go), `openviking`, `control-plane`, and `agent-host` (with `pi-go`, `codex`, `agy`, `herdr-core` `hc`, `harnessd`, `harness-hook`).
   - Unified LLM virtual keys and budget caps through `llm-proxy` covering `pi-go`, `codex`, and OpenViking's `embedding`/`vlm` calls.

## Non-Goals (Explicitly Excluded from v1)

- No custom desktop app, GPUI mod, React SPA, or SSR web workbench (operators use CLI `ctx`, OpenAPI `/docs`, and native agent terminals via `hc` / SSH).
- No personal mail (OWA), corporate chat archives, calendars, daily timeline feeds, or people dossiers.
- No custom issue tracker or bidirectional Jira/Plane status synchronization (external trackers remain out of v1; Git + Confluence Data Center are the authoritative sources).
- No TypeScript, Node.js, or Python code in first-party binaries or hooks.
- No migration tooling for historical SQLite v3, Gel, or Archon databases in v1.

## Risks and Early Spikes

1. **`pi-go` hook semantics:** Verify in `dimetron/pi-go` source whether shell hooks natively support hard tool denial (`exit 2`) and stop-continuation forcing; record exact config format before implementing the `pigo` adapter.
2. **Bifrost compatibility with `codex` `/v1/responses`:** Verify `maximhq/bifrost` routing for OpenAI Responses API used by `codex` CLI; keep LiteLLM documented as a drop-in Compose fallback if needed.
3. **OpenViking AGPL-3.0 boundary:** Run OpenViking strictly as an unmodified internal Docker container accessed over HTTP/MCP; do not fork or statically link AGPL code into Go binaries.
