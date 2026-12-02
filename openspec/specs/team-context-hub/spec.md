# Capability: team-context-hub

## Requirements

### Requirement: Git Repository Sync and Spec Discovery
The `control-plane` SHALL synchronize registered Git repositories using the native `git` CLI and River periodic unique jobs, recording exact `repo`, `branch`, `path`, and `commit_sha` provenance for every allowlisted file and discovering OpenSpec bundles under `openspec/`.

#### Scenario: New Git commit updates spec and emits drift event
- **GIVEN** a registered Git source containing `openspec/specs/auth/spec.md` with an approved `spec_sha256`
- **WHEN** a new commit modifies `openspec/specs/auth/spec.md` and the River Git sync job runs
- **THEN** `control-plane` stores the new blob and `material_version` with the exact `commit_sha`, publishes the updated Markdown to `viking://resources/specs/auth/`, updates the spec revision, and appends a `spec.updated` event to PostgreSQL `events` triggering `pg_notify`

#### Scenario: Concurrent sync requests are deduplicated
- **GIVEN** a Git sync job is already queued or running for repository `service-a`
- **WHEN** another sync is requested via `POST /api/v1/sources/sync` or the periodic schedule
- **THEN** River uniqueness constraints prevent duplicate concurrent execution for `service-a`

### Requirement: Confluence Data Center Synchronization
The `control-plane` SHALL synchronize configured Confluence Data Center spaces or root pages using internal HTTPS URLs, PAT or Basic authentication, optional custom CA certificates, and `body.view` conversion to GitHub Flavored Markdown via `html-to-markdown/v2`.

#### Scenario: Confluence DC page update is synced with version provenance
- **GIVEN** a Confluence Data Center source configured with PAT authentication and a custom CA bundle
- **WHEN** page `12345` advances from version `4` to version `5`
- **THEN** `control-plane` fetches `body.view`, converts it to Markdown preserving tables and code blocks, records `page_id=12345` and `version=5` in `material_versions`, and updates `viking://resources/confluence/<space>/12345.md`

#### Scenario: Confluence DC outage preserves last verified snapshot
- **GIVEN** page `12345` was previously synchronized
- **WHEN** Confluence Data Center returns `503` or times out during periodic sync
- **THEN** `control-plane` records `last_error` on the source without deleting or corrupting existing `material_versions` or OpenViking resources, and River retries with backoff

### Requirement: Fail-Closed Secret Scanning and PII Redaction
Before persisting or publishing any synced document or proposal into `viking://resources/`, `control-plane` MUST scan the content with `gitleaks/v8/detect` and redact configured PII patterns (Russian INN, OGRN, SNILS, passport, 20-digit account, payment card, email, phone).

#### Scenario: Secret detected blocks OpenViking ingestion
- **GIVEN** a synced file or agent proposal containing a private key or bearer API token
- **WHEN** `control-plane` validates the payload prior to ingestion
- **THEN** ingestion fails closed, the raw content is NOT written to OpenViking or `blobs`, and a redacted audit event records the rule ID and source path without the secret value

#### Scenario: PII is masked before publication
- **GIVEN** a Confluence page containing a 12-digit INN and an email address
- **WHEN** `control-plane` ingests the page
- **THEN** both values are replaced with deterministic redaction placeholders in the stored Markdown and OpenViking resource

### Requirement: Proposal Governance and Explicit SHA-256 Approval
Agents MUST NOT write directly to shared `viking://resources/` paths. Agent-authored findings, decisions, or spec-delta notes MUST enter as `pending` proposals and move into `viking://resources/team/` only after an `admin` approves the exact `sha256`.

#### Scenario: Agent proposes a team decision via MCP and admin approves exact hash
- **GIVEN** an authenticated agent calls MCP tool `sdd_propose_note`
- **WHEN** the proposal is created with `blob_sha256 = H1`
- **THEN** it is NOT visible in `viking://resources/team/` until an `admin` calls `POST /api/v1/proposals/{id}/approve` with `expected_sha256 = H1`, which publishes it to `viking://resources/team/decisions/` and emits a `context.updated` SSE event

#### Scenario: Stale hash or revision approval is rejected
- **GIVEN** a spec or proposal whose current revision or `sha256` differs from the caller's request
- **WHEN** `POST /api/v1/specs/{slug}/approve` or `POST /api/v1/proposals/{id}/approve` is called with stale values
- **THEN** `control-plane` returns HTTP `409 Conflict` with the current revision and makes no state change

### Requirement: Persistent SSE Replay and Multi-Role RBAC
The `control-plane` SHALL expose an OpenAPI 3.1 API (Huma v2), a persistent SSE stream (`huma/v2/sse` at `/api/v1/events`), and Streamable HTTP MCP (`/mcp`), enforcing token authentication and `admin`/`member`/`viewer` RBAC.

#### Scenario: Reconnecting client replays missed events after hub restart
- **GIVEN** `control-plane` emitted events `seq 1..10`, restarted, and emitted `seq 11..12`
- **WHEN** `harnessd` reconnects to `GET /api/v1/events` with `Last-Event-ID: 10`
- **THEN** `control-plane` replays events `11` and `12` in order from PostgreSQL `events` before streaming live `LISTEN/NOTIFY` updates

#### Scenario: Viewer token is blocked from mutating endpoints
- **GIVEN** an actor with role `viewer`
- **WHEN** the actor calls any `POST`, `PUT`, `PATCH`, or `DELETE` endpoint under `/api/v1/`
- **THEN** `control-plane` returns HTTP `403 Forbidden`

### Requirement: Search Combining Exact IDs and Russian FTS
The `control-plane` SHALL provide search across active `confirmed` and `team` materials combining PostgreSQL Russian `tsvector` ranking and `pg_trgm` matching for exact identifiers (such as `RISKINT-168` or spec slugs), excluding `revoked` or `private` materials.

#### Scenario: Exact ticket identifier ranks first alongside Russian query
- **GIVEN** active materials mentioning `RISKINT-168` and Russian domain terms, plus a `revoked` material containing `RISKINT-168`
- **WHEN** a `member` queries `GET /api/v1/search?q=RISKINT-168` or MCP `sdd_search_context`
- **THEN** only active authorized materials are returned with exact identifier matches ranked first, and the `revoked` material is omitted

# Capability: team-context-hub

## ADDED Requirements

### Requirement: Proposal Rejection with Exact SHA-256 Concurrency Guard
The `control-plane` SHALL expose `POST /api/v1/proposals/{id}/reject` allowing an authenticated `admin` to reject a `pending` proposal only when `expected_sha256` matches the proposal's current `blob_sha256`, without publishing the proposal to `materials` or OpenViking `viking://resources/team/`.

#### Scenario: Admin rejects a pending proposal at exact SHA-256
- **GIVEN** a `pending` proposal exists with `id = P1` and `blob_sha256 = H1`
- **WHEN** an `admin` calls `POST /api/v1/proposals/P1/reject` with `expected_sha256 = H1` and an optional `reason`
- **THEN** `control-plane` transitions the proposal status to `rejected`, records `reviewed_by` and `reviewed_at`, publishes nothing to OpenViking or `materials`, and appends a `proposal.rejected` event to `events`

#### Scenario: Stale SHA-256 or non-admin proposal rejection is blocked
- **GIVEN** a `pending` proposal exists with `id = P1` and `blob_sha256 = H1`
- **WHEN** a `member` or `viewer` calls `POST /api/v1/proposals/P1/reject`, OR an `admin` supplies `expected_sha256 = H2`
- **THEN** `control-plane` returns HTTP `403 Forbidden` for non-admin callers or HTTP `409 Conflict` for a mismatched hash and leaves the proposal `pending`

### Requirement: Read Endpoints for Admissions and Redacted Hook Audit Telemetry
The `control-plane` SHALL expose `GET /api/v1/admissions` (filterable by `spec_id` and `limit`) and `GET /api/v1/audit` (filterable by `session_id`, `decision`, and `limit`) to authenticated actors (`admin`, `member`, `viewer`), returning deterministic verification records and redacted hook audit events ordered newest-first.

#### Scenario: Authenticated actor queries recent Stop-gate admissions
- **GIVEN** admissions have been recorded via `POST /api/v1/admissions` for specifications `spec-a` and `spec-b`
- **WHEN** an authenticated actor calls `GET /api/v1/admissions?spec_id=spec-a&limit=10`
- **THEN** `control-plane` returns HTTP `200 OK` with admissions for `spec-a` ordered by `created_at` descending including per-step check summaries

#### Scenario: Authenticated actor queries redacted hook audit telemetry
- **GIVEN** `harnessd` has uploaded redacted hook audit events via `POST /api/v1/audit/batch`
- **WHEN** an authenticated actor calls `GET /api/v1/audit?decision=deny&limit=50`
- **THEN** `control-plane` returns HTTP `200 OK` with matching redacted `AuditEvent` records (hashes, identifiers, paths, decisions, and reasons only) ordered by `occurred_at` descending
