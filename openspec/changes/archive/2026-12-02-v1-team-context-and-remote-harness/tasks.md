# Tasks: v1 Team Context Hub and Remote SDD Harness

## Phase 0: Contract Verification Spikes

- [x] **0.1 Verify `dimetron/pi-go` hook contract**
  - Verified directly from `dimetron/pi-go/internal/extension/hooks.go`: tool hooks use `{"tool","data"}` (`before_tool`/`after_tool`), lifecycle hooks use `{"event","data"}` (`turn_complete`/`user_input_required`), and upstream currently treats non-zero exits as non-fatal (`log and continue`). Recorded exact payloads and MIT enforcement patch requirement in `design.md`.
- [x] **0.2 Verify `maximhq/bifrost` routing with `codex` and OpenViking**
  - Verified Bifrost exposes `/v1/responses` and `/openai/v1/responses` with known edge cases on Codex `configuration_update` / subagent metadata (`#8616`, `#4608`). Recorded Bifrost as default Go proxy with LiteLLM fallback profile in `design.md`.

## Phase 1: Go Module, Storage, and Core Harness Primitives

- [x] **1.1 Initialize Go module and architecture guard tests**
  - Created `go.mod` (`go 1.26`), `sqlc.yaml`, and `cmd/harness-hook/stdlib_guard_test.go` asserting stdlib-only imports in `cmd/harness-hook`.
- [x] **1.2 PostgreSQL 17 schema, migrations, and `pgx/v5` repository**
  - Wrote `goose/v3` SQL migrations (`00001_initial.sql`) with Russian `tsvector`, `pg_trgm`, `pgvector`, `LISTEN/NOTIFY` trigger, River migrations (`rivermigrate`), `PGStore`, and `MemoryStore`.
- [x] **1.3 Secret scanner, PII redactor, and `cel-go` SDD policy engine**
  - Implemented `internal/harness/redact.go` (`gitleaks/v8/detect` + Russian PII) and `internal/harness/policy.go` (`cel.dev/cel-go` + `filepath.EvalSymlinks` + `spec`/`implement`/`review` rules).
- [x] **1.4 Worktree `.context/` materializer, file-write SHA-256, and `Stop` gate**
  - Implemented `.context/{brief.md,spec.md,materials/}` with `goldmark` `## ` sharding and `.git/info/exclude`, `O_NOFOLLOW` SHA-256 capture, and `.harness/checks.json` Stop gate with circuit breaker and `admission.json`.
- [x] **1.5 Hook protocol adapters (`pigo`, `codex`, `agy`) and `cmd/harness-hook`**
  - Implemented stdlib-only adapters (`internal/adapters/{pigo,codex,agy}`) and `cmd/harness-hook` (3.8 MB static stdlib binary).

## Phase 2: Control Plane, Sources, OpenViking, and MCP

- [x] **2.1 Confluence Data Center and Git source connectors**
  - Implemented `internal/sources/git` and `internal/sources/confluence` (PAT/Basic, custom CA bundle, `body.view` -> Markdown via `html-to-markdown/v2`, outage snapshot preservation).
- [x] **2.2 OpenViking Go client and River sync workers**
  - Implemented `internal/openviking` publisher and `internal/jobs/sync_worker.go` (`riverqueue/river` unique periodic jobs).
- [x] **2.3 Huma v2 REST API, RBAC, persistent SSE, and Streamable HTTP MCP**
  - Implemented `cmd/control-plane`, `internal/api/server.go` (Huma v2 OpenAPI 3.1 + RBAC + `huma/v2/sse` `Last-Event-ID` replay + `LISTEN/NOTIFY`), and `internal/mcp/server.go` (`/mcp`).

## Phase 3: Remote Daemon, CLI, and Docker Compose Stack

- [x] **3.1 `cmd/harnessd` daemon and `cmd/ctx` CLI**
  - Implemented `cmd/harnessd`, `internal/harness/daemon.go`, `cmd/ctx` (`kong`), and 2-developer live SSE drift propagation test.
- [x] **3.2 Five-service Docker Compose stack and `pi-go` patch**
  - Authored `deploy/docker/docker-compose.yml`, `Dockerfile.control-plane`, `Dockerfile.agent-host`, `patches/pigo-enforcing-hooks.patch` (verified `git apply --check`), `bifrost.json`, `openviking.conf.template`, and pre-wired hook/MCP configs.
- [ ] **3.3 Live Docker stack smoke test (`docker compose up -d` + real Postgres 17 migration & OpenViking smoke)**
  - Run against live Docker daemon with `.env` keys when ready to validate container boot end-to-end.
