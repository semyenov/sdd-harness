# sdd-harness

Team context platform and remote hook-enforced Spec-Driven Development (SDD) harness written in Go.

## Scope

The project focuses strictly on two pillars:

1. **Shared Team Context (`control-plane` + OpenViking):**
   - Deterministic Git and Confluence Data Center synchronization via River jobs on PostgreSQL 17.
   - Hierarchical context storage (`viking://`) with L0/L1/L2 progressive loading via OpenViking.
   - Explicit governance boundary: agents propose notes/decisions; humans approve exact SHA-256 versions before publication to shared team context.
   - OpenAPI 3.1 REST API (Huma v2), persistent SSE stream (`LISTEN/NOTIFY`), and Streamable HTTP MCP (`/mcp`).
2. **Remote SDD Harness (`harnessd` + `harness-hook`):**
   - Runs inside a Docker container (portable to any remote Linux VM) alongside `pi-go` (primary pure-Go runtime), `codex`, and `agy`.
   - Enforces SDD phases (`spec`, `implement`, `review`), `git worktree` isolation, `cel-go` policy gates, secret/PII redaction, SHA-256 file write evidence, and deterministic `Stop` verification (`checks.json` + circuit breaker + `admission.json`).
   - Routes model traffic and OpenViking indexing calls through a unified Go LLM proxy (`maximhq/bifrost`).

## Spec-Driven Workflow (OpenSpec)

All changes start in `openspec/`:

- `openspec/config.yaml` -- project OpenSpec configuration and rules.
- `openspec/specs/` -- living baseline capability specifications (populated when changes are archived).
- `openspec/changes/` -- active change proposals (`proposal.md`, `design.md`, `tasks.md`, and delta `specs/`).

Current active initial change:
- `openspec/changes/v1-team-context-and-remote-harness/proposal.md`
- `openspec/changes/v1-team-context-and-remote-harness/design.md`
- `openspec/changes/v1-team-context-and-remote-harness/tasks.md`
