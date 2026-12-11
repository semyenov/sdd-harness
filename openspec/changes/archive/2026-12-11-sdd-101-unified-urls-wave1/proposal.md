# Proposal: SDD-101 Unified CTX Hub URLs -- Wave 1 (Data Foundation, Zero-Collision Registry, and URL Builder)

## Why

CTX Hub currently exposes flat global browser routes (`/tasks/{id}`, `/specs/{slug}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`) and relies on cookies (`ctx_repo`) or query parameters (`?repo=`) to convey project and repository scope. This causes three structural problems:

1. **Links are not self-contained or shareable across projects and repositories.** Two repositories or projects cannot be unambiguously addressed by human-readable URLs without relying on implicit cookie state.
2. **Schema and query gaps block hierarchical addressing and immutable spec history.**
   - `repositories` lacks a unique per-project `repo_slug` column, and `internal/store/queries/multirepo.sql` ignores `project_id` on reads and writes despite column creation in migration `20261210070000`.
   - `specs` has `project_id` and `repo_id` in PostgreSQL (`20261210070000`), but `internal/store/schema/schema.sql`, `internal/store/queries/specs.sql`, and `store.SpecRecord` do not read or write them, and there is no `spec_revisions` snapshot table to render historical revisions (`/<project>/<repo>/specs/<slug>/revisions/<n>`).
   - `tasks` has `project_key`, but `CreateTask` leaves it empty instead of inheriting it from explicit input or the primary repository's `project_id`, and `uq_tasks_project_ticket_key` enforces case-sensitive rather than case-insensitive uniqueness on `ticket_key`.
3. **Hierarchical top-level paths (`/<project>` and `/<project>/<repo>`) introduce namespace collision risks.** Without an enforced reserved-segment registry, a project named `api` or `inbox` or a repository named `tasks` or `specs` would shadow platform routes.

This change implements **Wave 1 of 3** for `SDD-101` (approved proposal `d09807e9-eead-4f21-804e-867b839cbf7e`, extending `SDD-97` `2fa3768c`): establishing the data foundation, zero-collision invariants, pre-migration collision audit, and canonical pure-Go URL builder before switching HTTP routing or UI/CLI/MCP link generation.

## Three-Wave Delivery Map

| Wave | Change Slug | Scope | Dependencies |
|------|-------------|-------|--------------|
| **Wave 1 (this change)** | `sdd-101-unified-urls-wave1` | Reserved segment registries (L1/L2), slug validation, `internal/contracts` canonical URL builder, pre-migration collision audit, PG 17 migration + `sqlc` + `MemoryStore` parity for `repositories.repo_slug`/`project_id`, `spec_revisions`, `specs.project_id`/`repo_id`, and `tasks.project_key` + case-insensitive `ticket_key` uniqueness. | None |
| **Wave 2 (planned)** | `sdd-101-unified-urls-wave2` | Chi/SSR route registration for `/<project>/...` and `/<project>/<repo>/...`, `/projects` directory page, immutable spec revision viewer (`.../revisions/<n>`), case-insensitive ticket lookup in task routes, and compatibility redirects from legacy flat routes. | Wave 1 |
| **Wave 3 (planned)** | `sdd-101-unified-urls-wave3` | Full switchover of Web UI templates (`templ`), HTMX links, Cmd+K search, API response path fields, CLI/TUI output, MCP tool responses, and outbound notifications to the unified URL builder; deprecation/removal of legacy cookie-dependent routing paths. | Wave 2 |

## What Changes (Wave 1)

1. **Zero-Collision Segment Registries and Validators (`internal/contracts`):**
   - Add immutable Level-1 (project, 33 entries) and Level-2 (repository inside project, 16 entries) reserved segment registries.
   - Add strict lowercase ASCII slug validation (`^[a-z0-9][a-z0-9._-]{0,63}$`, explicitly rejecting `/`, `..`, `%`, whitespace, and reserved names) plus deterministic `DeriveRepoSlug(repoID)`.
2. **Single Canonical Pure-Go URL Builder (`internal/contracts`):**
   - Implement fail-closed URL builders covering the full canonical ownership matrix (global, project-scoped, repository-scoped, and global repo-less specs/revisions) directly inside leaf component `internal/contracts`, requiring zero edits to `openspec/architecture.yaml`.
3. **Pre-Migration Collision Audit (`internal/contracts` + `internal/store`):**
   - Implement pure audit logic and a store-backed `AuditURLCollisions` check scanning `repositories`, `tasks`, `specs`, and `adrs` for reserved segment collisions, invalid slugs, duplicate `(project_id, repo_slug)`, and case-insensitive duplicate `(project_key, ticket_key)` with a deterministic, PII-free structured report.
4. **PostgreSQL 17 Schema, Goose Migration, `sqlc`, and `MemoryStore` Parity (`internal/store`):**
   - Add `repositories.repo_slug TEXT NOT NULL CHECK (repo_slug <> '')` with `UNIQUE (project_id, repo_slug)`.
   - Fix `queries/multirepo.sql` and `multirepo_postgres.go` (100% `dbgen`) to persist and return `project_id` and `repo_slug`; add `GetRepositoryByProjectSlug` and `ListRepositoriesByProject`.
   - Add `spec_revisions` table with backfill for existing `specs`, immutable revision recording on `InsertSpec`/`UpdateSpec`/`ApproveSpec`, and read methods `GetSpecRevision`/`ListSpecRevisions`.
   - Synchronize `schema.sql`, `queries/specs.sql`, and `SpecRecord` with `project_id` and `repo_id` from migration `20261210070000`.
   - Populate `tasks.project_key` in `CreateTask` (explicit or inherited from primary `repo_id -> repositories.project_id`) and `SetTaskRepositories`, convert `uq_tasks_project_ticket_key` to case-insensitive `(LOWER(project_key), LOWER(ticket_key))`, and add `GetTaskByProjectTicket`.

## Boundaries & Constraints

- **Pure Go 1.26+ single `go.mod`:** No Node.js, Bun, TypeScript, or Python runtimes.
- **Two binaries preserved:** `cmd/ctx` and `cmd/ctx-serve` architecture remains unchanged.
- **C3 architectural boundaries (`openspec/architecture.yaml`):** Placing URL validation, URL building, and pure collision auditing inside existing leaf package `internal/contracts` keeps all 15+ importing components compliant with `ctx agent arch check` without modifying `openspec/architecture.yaml`.
- **SQLC fitness invariant:** `internal/store/multirepo_postgres.go` MUST remain 100% `dbgen`-backed (enforced by `TestSQLCAdoptionRemainingTablesFitness`).
- **PostgreSQL 17 & `MemoryStore` parity:** Every new or updated persistence invariant MUST behave identically in `PGStore` (verified against ephemeral PostgreSQL 17 via `make test-postgres`) and `MemoryStore`.
- **OpenViking AGPL-3.0 boundary:** Unchanged; agents never write directly to `viking://resources/`, and all shared context publication continues through `control-plane` governance.
- **Security & privacy:** No raw PII, credentials, or model prompts in logs, audit events, or collision audit reports.

## Non-Goals (Deferred to Waves 2 and 3)

- Registering `/<project>/...` or `/<project>/<repo>/...` HTTP routes in `cmd/ctx-serve` / `internal/api` (Wave 2).
- Adding SSR `templ` pages for `/projects` or `/<project>/<repo>/specs/<slug>/revisions/<n>` (Wave 2).
- Replacing existing URL links in Web UI views, API responses, CLI/TUI output, MCP tools, or notification templates (Wave 3).
- Automatic silent suffixing or renaming of colliding `repo_slug` values during registration or migration (collisions MUST fail explicitly and deterministically).
