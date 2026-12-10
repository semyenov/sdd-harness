# Tasks: first-class-adr-entity

## 1. Database Schema and Store (`internal/store`)
- [ ] Add goose migration adding `project_id TEXT NOT NULL CHECK (project_id <> '')` to `repositories` (with safe backfill for existing rows) and creating `adrs` and `adr_links` tables with `UNIQUE (project_id, repo_name, source_path)` and all required constraints/indexes.
- [ ] Add `sqlc` queries for `adrs` (upsert by `(project_id, repo_name, source_path)`, get by ID, list with project/scope/repo/status/ticket/c4 filters, approve, update) and `adr_links` (create, delete, list outgoing/incoming).
- [ ] Regenerate `sqlc` code and add PostgreSQL 17 integration tests (`make test-postgres`) covering `project_id` isolation, `UNIQUE (project_id, repo_name, source_path)` idempotency, and `adr_links` constraints.

## 2. Universal Brownfield Parser (`internal/adrparser`)
- [ ] Implement configurable glob discovery (`**/adr/**/*.md`, `**/ADR/**/*.md`, overridable via `openspec/config.yaml`) and `<TICKET-KEY>/ADR/*.md` ticket extraction, with zero hardcoded project/repo names or `repo_role` assumptions.
- [ ] Implement 3-tier parsing cascade: MADR YAML frontmatter -> Markdown key-value (with HTML stripping and RU/EN status normalization) -> H1-only fallback.
- [ ] Implement filename vs H1 ADR number drift detection into `parse_warnings`, plus extraction of `diagram_refs` (`.puml`/`.mmd`) and `evidence_refs` (chat/email/Jira/Confluence).
- [ ] Add unit tests covering all three tiers, Russian and English status normalization, HTML stripping, number drift warnings, diagram/evidence extraction, and custom globs.

## 3. Repository Sync Integration
- [ ] Wire `internal/adrparser` into `repo_sync` to upsert discovered ADRs idempotently on `(project_id, repo_name, source_path)` with `source_material_id`, `current_sha256`, and `revision` tracking.
- [ ] Add tests verifying idempotent re-sync, revision increment on content change, and preservation of `approved_sha256`.

## 4. Huma v2 REST API (`internal/api`)
- [ ] Implement `/api/v1/adrs` endpoints (`GET`, `POST`, `GET /{id}`, `PATCH /{id}`, `POST /{id}/approve`, `POST /{id}/links`, `DELETE /{id}/links`) with strict `project_id` scoping.
- [ ] Add API tests verifying OpenAPI contract, project isolation for `scope=platform` ADRs, link management, and approval workflow.

## 5. SSR Web UI (`internal/web`)
- [ ] Implement `/adrs` list page and `/adrs/{id}` detail page in pure Go SSR.
- [ ] Register keyboard shortcut `g d` to navigate to `/adrs`.
- [ ] Add active ADR badges on `/architecture` for C4 elements referenced in `affects_c4`.
- [ ] Add Web UI handler tests for `/adrs`, `/adrs/{id}`, `g d` shortcut presence, and `/architecture` ADR badges.

## 6. MCP Tools and Harness Policy (`internal/mcp`, `internal/harness`)
- [ ] Implement `sdd_list_adrs` and `sdd_get_adr` MCP tools while keeping `sdd_list_decisions` intact as legacy.
- [ ] Add `sdd_list_adrs` and `sdd_get_adr` to the read-only tool whitelist in `internal/harness/policy.go`.
- [ ] Add MCP and harness policy unit tests.

## 7. Verification
- [ ] Run `make check`, `ctx agent arch check --dir .`, and `SDD_TEST_POSTGRES_DSN=... make test-postgres`.
