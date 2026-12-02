# Technical Design: v1 Team Context Hub and Remote SDD Harness

## 1. System Topology

All five services run in a single `docker-compose.yml` stack on an internal bridge network (`sdd-net`), portable without code changes to a remote Linux VM:

```text
                       [ Developer Laptop ]
                      SSH / hc / ctx CLI / HTTPS
                                |
+-------------------------------v----------------------------------+
|                        Docker Network (sdd-net)                  |
|                                                                  |
|  +-----------------------+     +------------------------------+  |
|  | postgres (PG 17)      |<----| control-plane (Go, Huma v2)  |  |
|  | pgvector + pg_trgm    |     | :8080 REST OpenAPI 3.1       |  |
|  | Russian FTS + River   |     | :8080 /api/events (SSE)      |  |
|  | LISTEN/NOTIFY         |     | :8080 /mcp (Streamable HTTP) |  |
|  | DBs: context_hub,     |     | River: Git & Confluence sync |  |
|  |      bifrost          |     +--------------+---------------+  |
|  +-----------^-----------+                    | HTTP (Go SDK)    |
|              |                                v                  |
|  +-----------+-----------+     +------------------------------+  |
|  | llm-proxy (Bifrost)   |<----| openviking (:1933)           |  |
|  | :4000 Go LLM gateway  |     | viking:// virtual FS         |  |
|  | virtual keys & caps   |     | L0/L1/L2 + :1933/mcp         |  |
|  +-----------^-----------+     +--------------^---------------+  |
|              |                                |                  |
|              | OPENAI/ANTHROPIC/GEMINI_BASE_URL + MCP            |
|  +-----------+--------------------------------+---------------+  |
|  | agent-host (Linux container)                               |  |
|  |  - git worktrees: /workspace/worktrees/<session-id>        |  |
|  |  - herdr-core (hc) for persistent terminal sessions        |  |
|  |  - harnessd (Go) listening on /run/harness/harnessd.sock   |  |
|  |  - harness-hook (stdlib Go, <3 ms)                         |  |
|  |  - agents: pi-go (primary), codex, agy                     |  |
|  +------------------------------------------------------------+  |
+------------------------------------------------------------------+
```

### Proxy Routing Boundaries

- `pi-go`: routes all providers (`OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL`, `GEMINI_BASE_URL`) through `http://llm-proxy:4000/v1` using virtual keys.
- `codex`: routes through `http://llm-proxy:4000/v1` via `OPENAI_BASE_URL` (fallback to LiteLLM image if `/v1/responses` requires it).
- `openviking`: configures `embedding.dense.api_base` and `vlm.api_base` in `ov.conf` to `http://llm-proxy:4000/v1`, placing indexing token spend under the same proxy budget.
- `agy`: authenticates to Google's native backend (not OpenAI-compatible); governed via container egress proxy (`HTTPS_PROXY` allowlist when enabled) plus `harnessd` invocation/turn/time circuit breakers and audit hooks.

## 2. Data Model and Authority Boundaries

### Single-Writer Ownership

| Domain Entity | Authoritative Owner | Projection / Mirror |
| :--- | :--- | :--- |
| Source specs & code docs in Git | Git repository (`repo + path + commit_sha`) | Postgres `materials` + `specs` -> OpenViking `viking://resources/git/...` and `viking://resources/specs/...` |
| Confluence Data Center pages | Confluence DC (`page_id + version`) | Postgres `materials` -> OpenViking `viking://resources/confluence/<space>/...` |
| Team decisions, approved notes, spec approvals | Postgres (`control-plane`) | OpenViking `viking://resources/team/...` (written ONLY by `control-plane` after SHA-256 approval) |
| Agent personal session memories | OpenViking `viking://user/<actor>/memories/...` | Never promoted to `viking://resources/` automatically |
| Active worktree `.context/` files | `harnessd` (derived from `control-plane` + OpenViking) | Hidden via `.git/info/exclude`; disposable and rebuildable |
| Code admission and verification proofs | Postgres `admissions` + worktree `.context/admission.json` | Bound to immutable `(spec_id, spec_sha256, commit_sha)` |

### PostgreSQL 17 Schema (`internal/store/migrations/`)

Managed by `pressly/goose/v3` and queried via `sqlc` + `jackc/pgx/v5`:

- `actors (id, name, role CHECK (role IN ('admin','member','viewer')), token_hash, active, created_at)`
- `sources (id, kind CHECK (kind IN ('git','confluence_dc')), name, config_json JSONB, last_synced_at, last_error, enabled)`
- `blobs (sha256 TEXT PRIMARY KEY, content_type, byte_size, body_text, created_at)`
- `materials (id, source_id, external_key, zone CHECK (zone IN ('confirmed','team','private')), exposure CHECK (exposure IN ('active','revoked')), viking_uri, current_version_id, revision BIGINT NOT NULL DEFAULT 1, updated_at)`
- `material_versions (id, material_id, blob_sha256 REFERENCES blobs, title, provenance_json JSONB, source_version, toc_json JSONB, search_vec TSVECTOR GENERATED ALWAYS AS (... 'russian' ...) STORED, created_at)` + GIN index on `search_vec` + `pg_trgm` GIN index on `title` and `external_key`
- `specs (id, slug UNIQUE, title, source_material_id REFERENCES materials, status CHECK (status IN ('draft','approved','superseded')), approved_sha256, approved_by REFERENCES actors, approved_at, revision BIGINT NOT NULL DEFAULT 1, updated_at)`
- `proposals (id, spec_id REFERENCES specs, author_actor_id REFERENCES actors, kind CHECK (kind IN ('decision','note','spec_delta')), title, blob_sha256 REFERENCES blobs, status CHECK (status IN ('pending','approved','rejected')), reviewed_by REFERENCES actors, reviewed_at, created_at)`
- `admissions (id, session_id, actor_id, repo_name, branch_name, commit_sha, spec_id, spec_sha256, checks_passed BOOLEAN, checks_summary_json JSONB, created_at)`
- `events (seq BIGSERIAL PRIMARY KEY, kind, entity_id, spec_id, revision, summary, payload_json JSONB, created_at)` + trigger `pg_notify('sdd_events', seq::text)`
- `audit_events (id BIGSERIAL PRIMARY KEY, occurred_at, actor_id, agent_kind, session_id, phase, hook_event, tool_name, decision, reason, file_path, file_sha256, command_sha256, duration_ms)`
- River tables migrated via `rivermigrate` inside the same `context_hub` database.

### OpenViking Namespace Contract

```text
viking://resources/
├── specs/<slug>/              # Approved & active OpenSpec bundles (synced by control-plane)
├── git/<repo>/<path>          # Allowlisted Git docs, ADRs, AGENTS.md (synced by control-plane)
├── confluence/<space>/<id>    # Converted Confluence DC Markdown pages (synced by control-plane)
└── team/decisions/<id>.md     # Human-approved team decisions/notes (published on ctx approve)

viking://agent/skills/         # Shared SDD & engineering skills
viking://user/<actor>/         # Personal agent memories & session logs (isolated per actor)
```

`control-plane` is the sole writer to `viking://resources/`. Before any write to OpenViking, `control-plane` runs:
1. Secret scanning via `gitleaks/v8/detect` (fail-closed: a detected secret rejects ingestion and logs a redacted alert without storing the secret).
2. Deterministic PII redaction (Russian INN, OGRN, SNILS, passport numbers, 20-digit bank accounts, payment cards, emails, phone numbers).

## 3. Control Plane API, SSE, and MCP (`cmd/control-plane`)

Mounted on a single `chi.Router`:

- **Huma v2 REST API (OpenAPI 3.1 at `/openapi.json`, interactive docs at `/docs`):**
  - `GET /health` (liveness + readiness for Postgres and OpenViking)
  - `GET /api/v1/me` (authenticated actor + role)
  - `GET /api/v1/specs`, `GET /api/v1/specs/{slug}`, `POST /api/v1/specs/{slug}/approve` (requires `expected_revision` and `sha256`, returns `409` on conflict)
  - `GET /api/v1/search?q=...&zone=...&source=...` (combines Postgres Russian FTS + `pg_trgm` exact ID matching; optional OpenViking L0/L1 lookup)
  - `POST /api/v1/proposals`, `GET /api/v1/proposals`, `POST /api/v1/proposals/{id}/approve` (validates `expected_sha256`, promotes to `viking://resources/team/`, emits `context.updated`)
  - `POST /api/v1/sources/sync` (enqueues unique River sync job for Git or Confluence DC)
  - `POST /api/v1/admissions` (records verified `(spec_id, spec_sha256, commit_sha)` from `harnessd`)
  - `POST /api/v1/audit/batch` (ingests redacted hook telemetry from `harnessd`)
- **Persistent SSE (`huma/v2/sse` at `GET /api/v1/events`):**
  - Reads `Last-Event-ID` (or `?since=<seq>`), replays missed rows from `events` table, then subscribes to Postgres `LISTEN sdd_events` with 25-second heartbeats.
  - Emits `spec.updated`, `context.updated`, `proposal.created`, `admission.recorded`.
- **Streamable HTTP MCP (`github.com/modelcontextprotocol/go-sdk` mounted at `/mcp`):**
  - Tools exposed to `pi-go`, `codex`, and `agy`: `sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_propose_note`.
  - Agents also connect directly to OpenViking's native `/mcp` (`:1933/mcp`) for hierarchical `viking://` L0/L1/L2 navigation.
- **Auth & RBAC:** Bearer token (`Authorization: Bearer <token>` or `X-Workspace-Token`) verified with `crypto/subtle.ConstantTimeCompare` against salted SHA-256 hashes in `actors`. `viewer` is GET-only (`403` on mutations); `member` can propose, emit audit/admissions, and read; `admin` can approve specs/proposals and trigger/configure sources.

## 4. Remote SDD Harness (`cmd/harnessd` and `cmd/harness-hook`)

### Fast IPC Split

- `cmd/harness-hook`: **Go stdlib only** (`encoding/json`, `net`, `os`, `io`, `time`). Reads stdin JSON, wraps it with `--agent=pigo|codex|agy` and `--event=...`, sends a single length-delimited or NDJSON request to `/run/harness/harnessd.sock` (Unix domain socket), receives the normalized verdict, and translates it into the exact native JSON stdout and exit code expected by the calling agent. Cold start + IPC target: **<5 ms**.
- `cmd/harnessd`: Long-lived daemon inside `agent-host`. Owns:
  1. SSE subscription (`tmaxmax/go-sse`, `MaxEventSize >= 1 MiB`) to `control-plane` `/api/v1/events`, persisting `last_seq` locally so restarts resume without missing events.
  2. Active session registry mapping `worktree_path -> {session_id, phase, spec_id, spec_sha256, last_seen_seq, stop_retries}`.
  3. `.context/` materializer: writes `.context/brief.md`, `.context/spec.md`, `.context/materials/` (auto-sharding Markdown >12 KiB by `## ` headings via `yuin/goldmark`), and ensures `.context/` is listed in the worktree's `.git/info/exclude`.
  4. Policy evaluator (`google/cel-go`): evaluates deterministic phase rules + path bounds (`filepath.EvalSymlinks` inside worktree root) + destructive command denylist (`rm -rf`, `git push --force`, `DROP TABLE`, reading `.env`/private keys).
  5. Secret scanner (`gitleaks/v8/detect`) + PII redactor on prompts and tool audit metadata.
  6. File-write SHA-256 capture (`O_NOFOLLOW`, bounded to 32 MiB) on `PostToolUse`.
  7. Deterministic `Stop` verifier: runs native `git status --porcelain` and `git rev-parse HEAD`, executes repo `.harness/checks.json` commands with timeouts, enforces circuit breaker (default max 3 consecutive stop denials per turn), writes `.context/admission.json`, and posts `POST /api/v1/admissions`.

### Native Hook Adapter Matrix (Verified in Phase 0 Spike)

| Canonical Event | `pi-go` (`internal/extension/hooks.go`) | `codex` (`/etc/codex/hooks.json`) | `agy` (`~/.gemini/config/hooks.json`) | Deny / Continue Wire Signal |
| :--- | :--- | :--- | :--- | :--- |
| `session_start` | Wrapper / startup script (`ctx worktree prepare`) | `SessionStart` (`snake_case`) | `SessionStart` (`camelCase`) | Inject `.context/brief.md` pointer (`injectSteps` for `agy`, stdout context for `codex`) |
| `before_turn` | `user_input_required` (`{"event":"...","data":{...}}`) | `UserPromptSubmit` | `PreInvocation` | `agy`: `terminationBehavior: "terminate"` + `errorMessage`; `codex`: exit `2` + stderr reason |
| `pre_tool` | `before_tool` (`{"tool":"...","data":{...}}`) | `PreToolUse` | `PreToolUse` | `agy`: `{"decision":"deny","reason":"..."}`; `codex` & patched `pi-go`: exit `2` + stderr reason |
| `post_tool` | `after_tool` (`{"tool":"...","data":{...}}`) | `PostToolUse` | `PostToolUse` | Record SHA-256 + redacted audit; return `{}` |
| `stop` | `turn_complete` (`{"event":"turn_complete","data":{...}}`) | `Stop` | `Stop` (checks `continuationActive`) | `agy`: `{"decision":"continue","reason":"..."}`; `codex` & patched `pi-go`: exit `2` + failing check summary |

### Phase 0 Spike Findings (Recorded Constraints)

1. **`dimetron/pi-go` upstream hook non-fatality:** Verified in `internal/extension/hooks.go` (`BuildBeforeToolCallbacks`, lines 152-156, and `RunLifecycleHook`, line 470): upstream `pi-go` currently logs non-zero hook exits and continues without blocking the tool call, and uses `{"tool","data"}` / `{"event","data"}` stdin payloads. Therefore:
   - `internal/adapters/pigo` MUST parse exact `{"tool","data"}` and `{"event","data"}` payloads AND emit exit code `2` + stderr reason on deny/continue.
   - `Dockerfile.agent-host` applies a small MIT patch (`deploy/docker/patches/pigo-enforcing-hooks.patch`) when building `pi-go` so exit code `2` from `before_tool` returns a tool error to the ADK loop and hard-blocks execution.
   - `codex` (0.172.0, `hooks: stable true`) and `agy` (1.5.22) enforce hard blocking natively without patches.
2. **`maximhq/bifrost` `/v1/responses` caveats:** Bifrost exposes `/v1/responses` and `/openai/v1/responses`, but upstream issues (`#8616`, `#4608`) report occasional field stripping on Codex `configuration_update` reasoning items and multi-agent metadata. `docker-compose.yml` uses `maximhq/bifrost` as the default Go proxy (ideal for `pi-go` and OpenViking `embedding`/`vlm`), with an optional Compose profile `litellm` documented as a drop-in fallback if Codex triggers `/v1/responses` schema incompatibilities.

### SDD Phase Policy Matrix

- `spec`: write/edit allowed ONLY under `openspec/`, `specs/`, `docs/`; writes to code paths (`cmd/`, `internal/`, `pkg/`, `src/`) return `deny`.
- `implement`: requires `spec_id` with `status == 'approved'` and matching `spec_sha256`; writes allowed inside worktree code/test paths; writes to approved spec files under `openspec/specs/` or the pinned spec file return `deny` (forces explicit spec change proposal rather than silent spec mutation).
- `review`: all write/edit tools and mutating shell commands return `deny`; `Stop` records review receipt bound to `(spec_sha256, commit_sha)`.

## 5. Planned Go Repository Layout

```text
sdd-harness/
├── go.mod
├── sqlc.yaml
├── openspec/
├── cmd/
│   ├── control-plane/
│   ├── harnessd/
│   ├── harness-hook/         # stdlib-only imports enforced by test
│   └── ctx/
├── internal/
│   ├── contracts/
│   ├── store/
│   │   ├── migrations/
│   │   └── queries/
│   ├── sources/
│   │   ├── git/
│   │   └── confluence/
│   ├── openviking/
│   ├── mcp/
│   ├── api/
│   ├── harness/
│   └── adapters/
│       ├── pigo/
│       ├── codex/
│       └── agy/
└── deploy/
    └── docker/
        ├── docker-compose.yml
        ├── Dockerfile.control-plane
        ├── Dockerfile.agent-host
        ├── bifrost.json
        ├── openviking.conf.template
        └── .env.example
```
