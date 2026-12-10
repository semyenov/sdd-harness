# Proposal: first-class-adr-entity

## Summary

Promote Architecture Decision Records (ADRs) to a first-class entity in CTX Hub (`adrs` and `adr_links` tables in PostgreSQL 17), backed by a universal brownfield Markdown parser (`internal/adrparser`), Huma v2 REST API (`/api/v1/adrs`), SSR Web UI (`/adrs`, `/adrs/{id}`, and `/architecture` integration), and MCP read tools (`sdd_list_adrs`, `sdd_get_adr`).

## Motivation

Previously, architectural decisions were only represented as ad-hoc notes or legacy `sdd_list_decisions` entries without structured lifecycle states, project isolation, repository provenance, C4 element linkage, or brownfield ADR file parsing. Teams working across multiple projects (such as `project-a` and `project-b`) and brownfield repositories with mixed ADR conventions (MADR YAML frontmatter, Markdown key-value tables with Russian/English statuses and HTML tags, or H1-only docs, plus task-local ADRs under `<TICKET-KEY>/ADR/*.md`) need:

- Strict multi-project isolation (`project_id TEXT NOT NULL CHECK (project_id <> '')`) so `scope=platform` ADRs only apply within their own project.
- Full universality and configurability (e.g., via `openspec/config.yaml`) for ADR glob patterns, `project_id`, `repo_role`, and status normalization mappings with zero hardcoded project or repository names.
- Idempotent ingestion during `repo_sync` keyed by `(project_id, repo_name, source_path)`.
- Structured metadata for C4 architecture impact (`affects_c4`), external evidence (`evidence_refs`), adjacent diagrams (`diagram_refs`), parser diagnostics (`parse_warnings`), and governance hashes (`current_sha256`, `approved_sha256`, `revision`).
- Explicit directed relationships between ADRs (`supersedes`, `parent`, `relates_to`).
- First-class API, Web UI, and MCP access for both humans and coding agents while preserving `sdd_list_decisions` as a legacy read tool.

## Scope

- Database schema and `sqlc` queries:
  - Add `project_id` to `repositories` (with backfill/constraint) and create `adrs` and `adr_links` tables in PostgreSQL 17 via goose migrations.
- Universal brownfield parser (`internal/adrparser`):
  - Configurable glob discovery (`**/adr/**/*.md`, `**/ADR/**/*.md`), 3-tier parsing cascade (MADR YAML frontmatter -> Markdown key-value with HTML stripping and RU/EN status normalization -> H1-only fallback), filename vs H1 number drift detection into `parse_warnings`, and relative diagram/evidence extraction.
- Repository sync integration:
  - Upsert parsed ADRs idempotently on `(project_id, repo_name, source_path)` with `source_material_id` and SHA-256 tracking.
- HTTP REST API (`internal/api`):
  - Huma v2 endpoints under `/api/v1/adrs` for listing, retrieving, creating/updating, linking, and approving ADRs.
- SSR Web UI (`internal/web`):
  - `/adrs` list view, `/adrs/{id}` detail view, keyboard shortcut `g d`, and active ADR badges on `/architecture`.
- MCP & Harness Policy (`internal/mcp`, `internal/harness/policy.go`):
  - Add `sdd_list_adrs` and `sdd_get_adr` MCP tools and register them in the read-only tool whitelist in `internal/harness/policy.go`; keep `sdd_list_decisions` intact as legacy.

## Non-Goals

- Removing or breaking the legacy `sdd_list_decisions` MCP tool.
- Direct agent writes to `viking://resources/` (all OpenViking publication remains governed by `control-plane`).
- Hardcoding repository names, project names, or company-specific ADR templates in `internal/adrparser`.
