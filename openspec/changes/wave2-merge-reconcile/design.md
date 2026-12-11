# Design: Wave 2 Merge Reconcile

## Architecture

This change performs a pure merge reconciliation between Wave 2 (`task-spec-revision-and-evidence-graph`) and `main` (which now includes `sdd-101-unified-urls-wave1`, Wave 1, and Wave 3), maintaining all C3 boundaries in `openspec/architecture.yaml` and the OpenViking AGPL-3.0 boundary without altering any domain semantics.

### 1. Migration Timestamp Disambiguation
- Rename `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql` to `internal/store/migrations/20261211130000_task_spec_links_and_admission_task_id.sql` so Goose applies `20261211120000_sdd_101_unified_urls_wave1.sql` first and `20261211130000_task_spec_links_and_admission_task_id.sql` immediately after with zero duplicate version errors.

### 2. Conflict Resolution Plan
- **`internal/store/interface.go`:** Compose both `TaskSpecLinkStore` and `URLAuditStore` into `Repository`, and include compile-time assertions for both on `*PGStore` and `*MemoryStore`.
- **`internal/api/tasks.go`:** Preserve `ID: taskID` (Wave 2 idempotent task creation) alongside `ProjectKey` and `PrimaryRepoID` (`sdd-101-unified-urls-wave1`) in `store.CreateTaskInput`, and keep both `contracts.ErrInvalidURLSegment` (`422`) and `registerTaskTraceabilityRoutes(api, deps)`.
- **`internal/store/schema/schema.sql`:** Keep single `project_id`/`repo_id`/`repo_name`/`trust_level` columns on `specs`, retain `spec_revisions` and `uq_tasks_project_ticket_key` on `(LOWER(project_key), LOWER(ticket_key))` from `main`, and retain `task_spec_links`, `admissions.task_id`, `fk_admissions_task`, `idx_admissions_task_id`, and `uq_tasks_source_proposal_id` from Wave 2.
- **`api/openapi.json` & `internal/hubclient/client_gen.go`:** Regenerate deterministically with `make gen-hubclient` after resolving code conflicts so `TestExportOpenAPI30` passes with the union of `main` and Wave 2 routes.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/store/migrations/20261211130000_task_spec_links_and_admission_task_id.sql` | Renamed Wave 2 migration avoiding `20261211120000` Goose collision with `sdd_101_unified_urls_wave1` |
| `internal/store/schema/schema.sql` | Reconciled schema catalog matching all applied Goose migrations from `main` + Wave 2 |
| `internal/store/interface.go` | `Repository` embedding both `TaskSpecLinkStore` and `URLAuditStore` |
| `internal/api/tasks.go` | `CreateTaskInput` combining `ID`, `ProjectKey`, and `PrimaryRepoID`, plus Wave 2 traceability routes |
| `api/openapi.json`, `internal/hubclient/client_gen.go` | Regenerated OpenAPI 3.0.3 spec and typed Go client for combined `main` + Wave 2 routes |

## Verification Strategy

1. `go vet ./internal/store/... ./internal/service/... ./internal/api/... ./internal/contracts/... ./internal/hubclient/...`
2. `go test -race ./internal/contracts/... ./internal/service/... ./internal/store/... ./internal/api/... ./internal/hubclient/...`
3. Disposable PostgreSQL 17 (`postgres:17`, removed after run): `TestTaskSpecLinksAndAdmissionsPostgres|TestSchemaSQLMatchesMigrationsCatalog|TestSDD101` in `./internal/store`.
4. `ctx agent spec validate --dir .` and `ctx agent arch check --dir .`.

## Spec Change Log

## Review Triage Log
