---
owned_paths:
  - internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql
  - internal/store/schema/schema.sql
  - internal/store/interface.go
  - internal/store/postgres.go
  - internal/store/memory.go
  - internal/store/task_spec_links.go
  - internal/store/task_spec_links_postgres.go
  - internal/store/task_spec_links_pg_test.go
  - internal/contracts/contracts.go
  - internal/service/task_traceability_service.go
  - internal/service/task_traceability_service_test.go
  - internal/api/routes_task_traceability.go
  - internal/api/routes_task_traceability_test.go
  - internal/api/tasks.go
  - internal/api/decision_actions.go
  - api/openapi.json
  - internal/hubclient/client_gen.go
---
# Proposal: Task-Spec Revision Links and Evidence Graph (`a96229cf` / `SDD-99`)

## Why

Approved team decision `a96229cf` («Каждая задача связана с версией спецификации, требованиями и подтверждением результата», tracked as `SDD-99`) establishes an end-to-end traceability invariant between tasks, specification revisions, requirements, verification scenarios, and resulting commits/admissions.

Today, the control-plane has structural gaps that prevent enforcing or querying this graph:

1. **Single optional `tasks.spec_id` without revision pinning:** A task can only reference at most one `spec_id` without recording `spec_revision`, `spec_sha256`, `requirement_refs`, `scenario_ids`, or `link_role`. Tasks can be created via API, CLI, or proposal approval with an empty `spec_id` and no draft specification.
2. **No direct link from `admissions` to `tasks`:** `admissions` only references `spec_id`, so commits and deterministic check runs cannot be reliably projected back onto the specific task that produced them when multiple tasks touch the same specification.
3. **Drift between `internal/store/schema/schema.sql` and applied migrations:** Several columns and indexes added by recent Goose migrations (`tasks.source_proposal_id`, `sources`/`materials`/`specs` scoping columns `(project_id, repo_id, trust_level)`, and `adrs.(valid_from, valid_until, superseded_by)`) are not yet reflected in `schema.sql`.
4. **No revision-scoped scenario verification history or reverse projection:** Scenario checks from `tasks.json` (`scenario_id`, `evidence_hash`, `spec_sha256`) are not persisted per `(task_id, spec_id, spec_revision, spec_sha256)` in `control-plane`, making it impossible to prove that a passing check applies to the current revision rather than an outdated one, or to view all linked tasks and verification gaps starting from a specification (`GET /api/v1/specs/{slug}/traceability`).
5. **No explicit gap surfacing for legacy tasks:** Existing tasks without verified spec links silently show an empty `spec_id` instead of explicitly reporting `missing_spec_link: true` with non-binding title-based `suggestions` for manual linking.

## What Changes

1. **PostgreSQL 17 Schema Migration & Catalog Sync (`internal/store/`):**
   - Add migration `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql`:
     - Create `task_spec_links` (`id UUID PK`, `task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE`, `spec_id TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE`, `spec_revision INT NOT NULL DEFAULT 0`, `spec_sha256 TEXT NOT NULL DEFAULT ''`, `requirement_refs JSONB NOT NULL DEFAULT '[]'::jsonb`, `scenario_ids JSONB NOT NULL DEFAULT '[]'::jsonb`, `link_role TEXT NOT NULL DEFAULT 'implements'`, `created_at`, `updated_at`, `UNIQUE (task_id, spec_id)`) with indexes on `task_id` and `spec_id`. (Note: `specs(id)` is `TEXT PRIMARY KEY` in `00001_initial.sql`, matching `tasks.spec_id`.)
     - Add nullable `task_id UUID REFERENCES tasks(id) ON DELETE SET NULL` and partial index `idx_admissions_task_id` to `admissions`.
   - Sync `internal/store/schema/schema.sql` with already-applied migrations (`tasks.source_proposal_id`, `sources`/`materials`/`specs.(project_id, repo_id, trust_level)`, `adrs.(valid_from, valid_until, superseded_by)`) plus the new `task_spec_links` table and `admissions.task_id`.
   - Add `TaskID` to `contracts.Admission` (`internal/contracts/contracts.go`) and add `TaskSpecLink` and revision-scoped scenario evidence persistence methods (`UpsertTaskSpecLink`, `DeleteTaskSpecLink`, `ListTaskSpecLinks`, `ListSpecTaskLinks`, `ListTaskAdmissions`, plus `task_assignments` evidence helpers) to `Repository` (`internal/store/interface.go`), `PGStore` (`internal/store/postgres.go`, `internal/store/task_spec_links_postgres.go`), and `MemoryStore` (`internal/store/memory.go`).

2. **Domain Traceability Service (`internal/service/task_traceability_service.go`):**
   - **Creation invariant:** When creating a task (API/CLI/subtask/approved proposal), either bind it to an existing specification in `task_spec_links` with its pinned `(spec_revision, spec_sha256)` or atomically and idempotently create a meaningful `draft` specification containing the goal and expected outcome and bind it. Repeated approval of the same proposal returns the exact same `(task, draft spec)` pair without duplicates.
   - **Scenario evidence sync:** Reuse `task_assignments(task_id, requirement_ref, coverage_json)` with the `tasks.json` contract (`scenario_id`, `evidence_hash`, `spec_sha256`, `spec_revision`, optional `commit_sha`/`admission_id`) to store verification results per `(spec_revision, spec_sha256)`.
   - **Non-transferability across spec revisions:** When `spec_sha256` changes or a new `spec_revision` is published, prior verification records stay preserved in history for their original revision, while the scenario reports `stale` (or `unverified` if never verified) for the current revision.
   - **Legacy task handling:** For existing tasks with no verified spec link, return `missing_spec_link: true` and read-only title-matched `suggestions` without ever auto-binding them.
   - **Bidirectional projections:** Compute task-centric traceability (`GetTaskTraceability`) and spec-centric reverse traceability (`GetSpecTraceability`, scoped by `(repo_name, slug)` so identical slugs across different repositories never collide).

3. **Huma v2 REST API (`internal/api/routes_task_traceability.go`, `internal/api/tasks.go`, `internal/api/decision_actions.go`):**
   - Register new Huma v2 routes inside `registerTaskRoutes` (`internal/api/tasks.go`) without editing `internal/api/server.go`:
     - `GET /api/v1/tasks/{id}/spec-links`
     - `POST /api/v1/tasks/{id}/spec-links`
     - `DELETE /api/v1/tasks/{id}/spec-links/{spec_id}`
     - `POST /api/v1/tasks/{id}/scenario-evidence`
     - `GET /api/v1/tasks/{id}/traceability`
     - `GET /api/v1/specs/{slug}/traceability` (with optional `?repo=<repo_name>`)
   - Wire atomic spec binding / draft spec creation into `POST /api/v1/tasks` (`internal/api/tasks.go`) and `approveProposalCore` (`internal/api/decision_actions.go`), and include task-scoped admissions (`ListTaskAdmissions`) in `GET /api/v1/tasks/{id}`.

## Boundaries & Constraints

- **Always:** Keep pure Go 1.26+, single `go.mod`, two binaries (`cmd/ctx`, `cmd/ctx-serve`), PostgreSQL 17 (`pgx/v5`, `goose/v3`), Huma v2 OpenAPI 3.1, and strict C3 import boundaries (`openspec/architecture.yaml`: `internal/service` imports only `contracts`, `security`, `store`, and stdlib -- never `internal/openspec`). Keep `TestMemoryStoreGuardrail` green (implement `MemoryStore` methods in existing `internal/store/memory.go`, no new `*_memory.go` file, and use `openIsolatedPostgresStore(t)` in `internal/store/task_spec_links_pg_test.go`). Keep all tests hermetic (`t.TempDir()`, no host `~/.ctx` or `.worktrees/`). Enforce fail-closed secret scanning and PII redaction; never log raw PII, credentials, or secrets. Preserve the OpenViking AGPL-3.0 HTTP/MCP boundary.
- **Ask First:** Note two path clarifications relative to the initial brief before Stage 2 implementation: (1) `Repository` is defined in `internal/store/interface.go` (no `internal/store/repository.go` exists in this repo); (2) adding `TaskID` to `contracts.Admission` requires a 1-field edit in `internal/contracts/contracts.go`.
- **Never:** Modify `internal/api/server.go`, `internal/api/specs_page.go`, `internal/api/architecture_*.go`, `internal/api/repos_api.go`, `internal/openspec/*`, or `internal/contextpack/*`. Never auto-link legacy tasks based on title similarity. Never transfer passing scenario verifications to a newer `spec_revision` or changed `spec_sha256`.

## Non-Goals

- Modifying SSR Web UI pages (`/specs`, `/tasks`, `/architecture`, `/adrs`) or adding new `templ` templates (handled by separate UI waves).
- Modifying `internal/openspec/*` parser/validator or `tasks.json` file generation on disk.
- Modifying `internal/contextpack/*` context assembly or `internal/api/server.go` router wiring.
- Regenerating `internal/store/dbgen/*` via `sqlc` (new store queries live cleanly in `internal/store/task_spec_links_postgres.go` and `internal/store/postgres.go`).
- Backfilling or auto-linking existing legacy tasks in SQL migrations.
