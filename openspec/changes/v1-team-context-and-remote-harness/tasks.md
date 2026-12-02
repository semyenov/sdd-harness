# Tasks: v1 Team Context Hub and Remote SDD Harness

## Phase 0: Contract Verification Spikes

- [ ] **0.1 Verify `dimetron/pi-go` hook contract**
  - Inspect `dimetron/pi-go` release/source for exact hook config paths, event names (`pre_tool`/`post_tool`/`stop`), stdin JSON fields, and exit-2 deny / stop-continue behavior.
  - Record findings in `design.md` (update adapter matrix if needed).
  - Verify: documented sample payloads for `pi-go` committed as test fixtures under `internal/adapters/pigo/testdata/`.
- [ ] **0.2 Verify `maximhq/bifrost` routing with `codex` and OpenViking**
  - Run a minimal Docker check of `maximhq/bifrost` against OpenAI-compatible chat/embeddings and `/v1/responses` (or confirm LiteLLM fallback config).
  - Verify: documented proxy config in `deploy/docker/bifrost.json` (or fallback note).

## Phase 1: Go Module, Storage, and Core Harness Primitives

- [ ] **1.1 Initialize Go module and architecture guard tests**
  - Create `go.mod` (`go 1.26`), `sqlc.yaml`, and a package-dependency test asserting `cmd/harness-hook` imports only Go stdlib packages.
  - Verify: `go test ./...` passes.
- [ ] **1.2 PostgreSQL 17 schema, migrations, and `sqlc` queries**
  - Write `goose/v3` SQL migrations for `actors`, `sources`, `blobs`, `materials`, `material_versions` (with Russian `tsvector` + `pg_trgm`), `specs`, `proposals`, `admissions`, `events` (+ `LISTEN/NOTIFY` trigger), and `audit_events`.
  - Generate `sqlc` code against `pgx/v5`.
  - Verify: migration + query integration test against PostgreSQL 17 container passes.
- [ ] **1.3 Secret scanner, PII redactor, and `cel-go` SDD policy engine**
  - Implement `internal/harness/redact.go` (`gitleaks/v8/detect` fail-closed + Russian PII patterns) and `internal/harness/policy.go` (`cel-go` + `filepath.EvalSymlinks` worktree guard + `spec`/`implement`/`review` phase enforcement).
  - Verify: unit tests cover every SDD phase, symlink escape, destructive command, and secret leak scenario.
- [ ] **1.4 Worktree `.context/` materializer, file-write SHA-256, and `Stop` gate**
  - Implement `.context/{brief.md,spec.md,materials/}` with `goldmark` `## ` sharding and `.git/info/exclude`, `O_NOFOLLOW` bounded SHA-256 capture, and `.harness/checks.json` runner with circuit breaker and `admission.json`.
  - Verify: unit tests with disposable Git repositories verify worktree isolation, red-check loop rejection, circuit breaker termination, and SHA-bound `admission.json`.
- [ ] **1.5 Hook protocol adapters (`pigo`, `codex`, `agy`) and `cmd/harness-hook`**
  - Implement canonical request/response codecs for `pi-go`, `codex`, and `agy` plus stdlib-only `cmd/harness-hook` Unix-socket client.
  - Verify: golden JSON fixture tests for all 3 agents + benchmark confirming `harness-hook` overhead <5 ms.

## Phase 2: Control Plane, Sources, OpenViking, and MCP

- [ ] **2.1 Confluence Data Center and Git source connectors**
  - Implement `internal/sources/git` (native `git` CLI mirror/fetch + allowlist + `openspec/` discovery + `commit_sha` provenance) and `internal/sources/confluence` (Data Center REST `/rest/api/content`, PAT/Basic, custom CA bundle, `body.view` via `html-to-markdown/v2`, incremental `lastModified` sync).
  - Verify: tests against disposable Git repos and local mock Confluence DC HTTP server (including TLS/custom CA and error handling).
- [ ] **2.2 OpenViking Go client and River sync workers**
  - Integrate OpenViking HTTP/Go client publishing redacted Markdown to `viking://resources/{git,confluence,specs,team}/` and wire `riverqueue/river` periodic unique jobs on Postgres 17.
  - Verify: integration test with mock OpenViking server confirms secret-blocked docs never reach OpenViking and approved proposals publish to `viking://resources/team/`.
- [ ] **2.3 Huma v2 REST API, RBAC, persistent SSE, and Streamable HTTP MCP**
  - Implement `cmd/control-plane` mounting Huma v2 OpenAPI 3.1 endpoints, `huma/v2/sse` with `LISTEN/NOTIFY` + `Last-Event-ID` replay, and `modelcontextprotocol/go-sdk` at `/mcp`.
  - Verify: `humatest` contract tests (RBAC 401/403, optimistic locking 409, OpenAPI 3.1 generation), SSE reconnect replay test, and MCP tool invocation tests.

## Phase 3: Remote Daemon, CLI, and Docker Compose Stack

- [ ] **3.1 `cmd/harnessd` daemon and `cmd/ctx` CLI**
  - Wire `harnessd` Unix-socket server, `tmaxmax/go-sse` client (`MaxEventSize >= 1 MiB`), live `.context/` sync on `spec.updated`/`context.updated`, and batched audit upload.
  - Wire `ctx` (`alecthomas/kong`) commands: `ctx sync`, `ctx search`, `ctx spec list|approve`, `ctx proposal list|approve`, `ctx worktree prepare`, `ctx status`.
  - Verify: end-to-end Go test simulating two developers (Dev A coding in `implement` phase, Dev B updating spec -> Dev A receives live `spec.updated` drift notice in `.context/` and on `before_turn`).
- [ ] **3.2 Five-service Docker Compose stack and live smoke test**
  - Author `deploy/docker/docker-compose.yml`, `Dockerfile.control-plane`, `Dockerfile.agent-host` (pre-wiring `pi-go`, `/etc/codex/hooks.json`, `~/.gemini/config/hooks.json`, and MCP configs), `bifrost.json`, `openviking.conf.template`, and `.env.example`.
  - Verify: `docker compose config` validates cleanly; `docker compose up -d` passes healthchecks; end-to-end smoke scenario runs inside `agent-host` with synthetic repo and mock Confluence DC.
