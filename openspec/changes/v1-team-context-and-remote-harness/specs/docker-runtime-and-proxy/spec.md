# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Five-Service Docker Compose Stack
The project SHALL ship a reproducible `deploy/docker/docker-compose.yml` running five services on an isolated Docker network: `postgres` (`pgvector/pgvector:pg17`), `llm-proxy` (`maximhq/bifrost`), `openviking` (`ghcr.io/volcengine/openviking:latest`), `control-plane` (Go/Huma v2), and `agent-host` (Linux dev container with `pi-go`, `codex`, `agy`, `hc`, `harnessd`, and `harness-hook`).

#### Scenario: Stack boots cleanly with passing health checks
- **GIVEN** a valid `.env` configured from `deploy/docker/.env.example`
- **WHEN** an operator runs `docker compose up -d`
- **THEN** `postgres`, `llm-proxy`, `openviking`, and `control-plane` reach healthy status in dependency order and `agent-host` connects `harnessd` to `control-plane` SSE without manual intervention

### Requirement: Unified LLM Proxy Virtual Keys and Budgets
`llm-proxy` (`maximhq/bifrost`, backed by its own database inside `postgres`) SHALL terminate OpenAI-compatible traffic from `pi-go`, `codex`, and `openviking` (`embedding` and `vlm` endpoints) using virtual keys with configurable spend and rate limits, keeping upstream provider API keys out of `agent-host`.

#### Scenario: Agent container holds only virtual proxy key
- **GIVEN** `agent-host` is started by Docker Compose
- **WHEN** inspecting environment variables and config files inside `agent-host`
- **THEN** no upstream OpenAI, Anthropic, or Gemini master API keys are present; `pi-go` and `codex` use `http://llm-proxy:4000/v1` with a scoped virtual key

#### Scenario: OpenViking indexing routes through llm-proxy
- **GIVEN** `openviking` is configured via `openviking.conf.template`
- **WHEN** `control-plane` pushes a new document to `viking://resources/`
- **THEN** OpenViking's `embedding` and `vlm` calls route through `http://llm-proxy:4000/v1` and are accounted under the OpenViking virtual key budget

### Requirement: Pre-Wired System-Level Hooks and MCP Configs in Agent Container
`Dockerfile.agent-host` SHALL pre-install `harness-hook`, `harnessd`, `ctx`, `pi-go`, and `herdr-core` (`hc`), and pre-wire system/global hook and Streamable HTTP MCP configurations for `pi-go`, `codex` (`/etc/codex/hooks.json` and `config.toml`), and `agy` (`~/.gemini/config/hooks.json` and `mcp_config.json`).

#### Scenario: New worktree inherits SDD hooks automatically
- **GIVEN** an operator creates a new `git worktree` inside `agent-host` using `ctx worktree prepare`
- **WHEN** launching `pi-go`, `codex`, or `agy` inside that worktree
- **THEN** all lifecycle hooks route through `harness-hook` -> `/run/harness/harnessd.sock` and both MCP endpoints (`openviking:1933/mcp` and `control-plane:8080/mcp`) are immediately discoverable without per-repo manual hook trust setup

### Requirement: Consistent Persistence and Restore Verification
All stateful volumes (`postgres_data`, `openviking_data`, `worktrees_data`) MUST be explicitly mounted as named Docker volumes, and `control-plane` MUST be able to rebuild OpenViking `viking://resources/` projections from PostgreSQL `blobs` + `materials` after volume loss.

#### Scenario: OpenViking projection rebuilds from authoritative Postgres state
- **GIVEN** synced Git, Confluence, and approved team decisions stored in PostgreSQL 17
- **WHEN** `openviking_data` is wiped and `ctx sync --republish-openviking` is executed
- **THEN** all active `confirmed` and `team` materials are republished to their canonical `viking://resources/` URIs with matching SHA-256 checksums
