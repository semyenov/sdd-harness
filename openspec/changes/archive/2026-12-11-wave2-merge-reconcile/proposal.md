---
owned_paths:
  - internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql
  - internal/store/migrations/20261211130000_task_spec_links_and_admission_task_id.sql
  - internal/store/schema/schema.sql
  - internal/store/interface.go
  - internal/api/tasks.go
  - api/openapi.json
  - internal/hubclient/client_gen.go
---
# Proposal: Wave 2 Merge Reconcile with `sdd-101-unified-urls-wave1` and Waves 1/3

## Why

After `task-spec-revision-and-evidence-graph` (Wave 2) was implemented and archived on branch `subagent-Wave-2-Task-Spec-Evidence-Engineer-self-674eea45`, `main` advanced with `sdd-101-unified-urls-wave1` and Waves 1/3 (`c1-c4-code-trace-and-edge-provenance`, `canonical-urls-and-c2-c3-spec-links`). Merging `main` into Wave 2 requires reconciling:

1. **Goose migration version collision (`20261211120000`):** `main` added `internal/store/migrations/20261211120000_sdd_101_unified_urls_wave1.sql`, which shares the exact numeric prefix `20261211120000` with Wave 2's `20261211120000_task_spec_links_and_admission_task_id.sql`. Goose rejects duplicate migration version prefixes.
2. **Mechanical merge conflicts in shared contracts and schema catalog:**
   - `internal/store/interface.go` (combining `TaskSpecLinkStore` from Wave 2 with `URLAuditStore` from `sdd-101-unified-urls-wave1` in `Repository` and compile-time checks).
   - `internal/api/tasks.go` (combining `ID: taskID` from Wave 2 with `ProjectKey` and `PrimaryRepoID` from `sdd-101-unified-urls-wave1` in `store.CreateTaskInput`).
   - `internal/store/schema/schema.sql` (combining `spec_revisions` and `LOWER(project_key), LOWER(ticket_key)` index from `main` with `task_spec_links`, `admissions.task_id`, and `uq_tasks_source_proposal_id` from Wave 2 without duplicate columns).
   - `api/openapi.json` and `internal/hubclient/client_gen.go` (regenerated cleanly via `make gen-hubclient` to include all routes from `main` + Wave 1 + Wave 2 + Wave 3).

## What Changes

1. Rename `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql` to `internal/store/migrations/20261211130000_task_spec_links_and_admission_task_id.sql` so Goose applies both `sdd-101-unified-urls-wave1` (`20261211120000`) and Wave 2 (`20261211130000`) sequentially without version collision.
2. Merge `main` into the Wave 2 branch via `ctx agent merge-sync`, preserving every feature of `sdd-101-unified-urls-wave1`, Wave 1, Wave 3, and Wave 2 across `internal/store/interface.go`, `internal/api/tasks.go`, and `internal/store/schema/schema.sql`.
3. Regenerate `api/openapi.json` and `internal/hubclient/client_gen.go` via `make gen-hubclient`.

## Boundaries & Constraints

- **Always:** Pure Go 1.26+, single `go.mod`, PostgreSQL 17 with Goose migrations (`openIsolatedPostgresStore`), C3 import boundaries (`ctx agent arch check`), and hermetic tests.
- **Ask First:** Any functional behavior changes beyond merge reconciliation and migration timestamp bump.
- **Never:** Drop or weaken any `sdd-101-unified-urls-wave1`, Wave 1, Wave 2, or Wave 3 functionality, or bypass SDD hooks.

## Non-Goals

- Adding new endpoints, domain features, or UI templates.
- Modifying Wave 1 or Wave 3 implementation files outside the merge conflict set.
