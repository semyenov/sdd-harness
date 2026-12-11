# Tasks: task-spec-revision-and-evidence-graph

## Slice 1: PostgreSQL 17 Schema Migration, `schema.sql` Sync, and Store Layer

- [x] Create Goose migration `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql` defining `task_spec_links` (`id UUID PK`, `task_id UUID REFERENCES tasks(id) ON DELETE CASCADE`, `spec_id TEXT REFERENCES specs(id) ON DELETE CASCADE`, `spec_revision`, `spec_sha256`, `requirement_refs`, `scenario_ids`, `link_role`, `created_at`, `updated_at`, `UNIQUE (task_id, spec_id)`, indexes on `task_id` and `spec_id`) and nullable `admissions.task_id UUID REFERENCES tasks(id) ON DELETE SET NULL` with `idx_admissions_task_id`.
- [x] Synchronize `internal/store/schema/schema.sql` with applied migrations (`tasks.source_proposal_id`, `sources`/`materials`/`specs.(project_id, repo_id, trust_level)`, `adrs.(valid_from, valid_until, superseded_by)`) plus the new `task_spec_links` table and `admissions.task_id`.
- [x] Add `TaskID` (`json:"task_id,omitempty"`) to `contracts.Admission` in `internal/contracts/contracts.go`.
- [x] Add `TaskSpecLink`, `ScenarioEvidenceEntry`, `ScenarioEvidenceRecord`, and `TaskSpecLinkStore` in `internal/store/task_spec_links.go`, embed `TaskSpecLinkStore` in `Repository` (`internal/store/interface.go`), implement PostgreSQL methods in `internal/store/task_spec_links_postgres.go` and `internal/store/postgres.go`, and implement `MemoryStore` parity in `internal/store/memory.go` (without adding any new `*_memory.go` file).
- [x] Add isolated PostgreSQL 17 integration tests in `internal/store/task_spec_links_pg_test.go` using `openIsolatedPostgresStore(t)` covering `task_spec_links` upsert/delete/listing/FK cascade, `admissions.task_id` + `ListTaskAdmissions`, `task_assignments` multi-revision scenario evidence persistence, and `schema.sql` sync (`go test -race ./internal/store -run 'TestTaskSpecLinks|TestSchemaSQLMatchesMigrationsCatalog|TestMemoryStoreGuardrail'`).

## Slice 2: Domain Traceability Service (`internal/service/task_traceability_service.go`)

- [x] Implement `TaskTraceabilityService` in `internal/service/task_traceability_service.go` strictly respecting C3 imports (`contracts`, `security`, `store` only -- no `internal/openspec`), covering:
  - Creation invariant: bind existing spec or atomically and idempotently create a meaningful `draft` spec with goal and expected outcome (including deterministic proposal draft slug so repeated proposal approval returns the exact same `(task, draft spec)` pair without duplicates).
  - Scenario evidence sync: record `(scenario_id, evidence_hash, spec_revision, spec_sha256, status, commit_sha?, admission_id?)` in `task_assignments.coverage_json` with fail-closed secret scanning and PII redaction.
  - Non-transferability across spec revisions: preserve older checks in history while reporting `stale` / `unverified` for the current revision when `spec_sha256` or `spec_revision` changes.
  - Legacy task handling: return `missing_spec_link: true` and read-only title-matched `suggestions` without ever auto-binding.
  - Forward (`GetTaskTraceability`) and reverse (`GetSpecTraceability` with `(repo_name, slug)` disambiguation) projections.
- [x] Add hermetic unit tests in `internal/service/task_traceability_service_test.go` covering every invariant, multirepo slug isolation, revision staleness, idempotent draft creation, legacy suggestions, and fail-closed secret rejection (`go test -race ./internal/service/...`).

## Slice 3: Huma v2 REST API & Creation Flow Wiring (`internal/api/`)

- [x] Implement Huma v2 routes in `internal/api/routes_task_traceability.go` (`GET/POST /api/v1/tasks/{id}/spec-links`, `DELETE /api/v1/tasks/{id}/spec-links/{spec_id}`, `POST /api/v1/tasks/{id}/scenario-evidence`, `GET /api/v1/tasks/{id}/traceability`, `GET /api/v1/specs/{slug}/traceability?repo=...`) with RBAC, fail-closed secret scanning, and redacted audit events.
- [x] Wire `registerTaskTraceabilityRoutes` inside `registerTaskRoutes` in `internal/api/tasks.go` (do NOT modify `internal/api/server.go`), connect mandatory spec link / atomic draft spec creation to `POST /api/v1/tasks`, and include `ListTaskAdmissions` in `GET /api/v1/tasks/{id}`.
- [x] Wire idempotent `(task, draft spec, task_spec_link)` creation into `approveProposalCore` in `internal/api/decision_actions.go`.
- [x] Add hermetic API tests in `internal/api/routes_task_traceability_test.go` covering all new endpoints, RBAC, the full `a96229cf` two-repository identical-slug acceptance walkthrough, non-transferability on new spec revision, idempotent proposal re-approval, and legacy manual linking (`go test -race ./internal/api -run 'TestTaskTraceability|TestTasksAPI|TestDecision'`).

## Verification

- [x] Verify PostgreSQL 17 integration on a disposable container (`SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres`) and remove the temporary container.
- [x] Run full repository checks: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`, ensuring all tests are hermetic and zero files outside `owned_paths` were modified.
