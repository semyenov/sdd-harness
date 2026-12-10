# Capability: adr-management

## Purpose

Provide first-class Architecture Decision Record (ADR) storage, project-scoped governance, universal brownfield Markdown parsing, REST API, SSR Web UI, and MCP read tools.

## ADDED Requirements

### Requirement: Project-Scoped ADR Data Model and Idempotent Sync Key

The system SHALL store ADRs in a dedicated `adrs` table and their directed relationships in an `adr_links` table in PostgreSQL 17, with mandatory non-empty `project_id` on both `repositories` and `adrs`.

- `adrs` SHALL include: `project_id TEXT NOT NULL CHECK (project_id <> '')`, `scope` (`service` or `platform`), `repo_name`, `source_path`, optional `ticket_key`, `title`, `status` (`draft`, `proposed`, `accepted`, `amended`, `superseded`, `deprecated`, `rejected`), `body_md`, `affects_c4` (JSONB), `evidence_refs` (JSONB), `diagram_refs` (JSONB), `parse_warnings` (JSONB), `source_material_id`, `current_sha256`, `approved_sha256`, and `revision`.
- `adrs` SHALL enforce `UNIQUE (project_id, repo_name, source_path)` as the idempotent upsert key for `repo_sync`.
- `adr_links` SHALL store `(from_adr_id, to_adr_id, kind)` where `kind IN ('supersedes', 'parent', 'relates_to')` and `from_adr_id <> to_adr_id`.

#### Scenario: Platform-scoped ADRs are isolated by project_id
- **GIVEN** a `scope=platform` ADR exists in `project-a` and another `scope=platform` ADR exists in `project-b`
- **WHEN** a client queries ADRs for `project_id=project-a`
- **THEN** only the `project-a` platform ADR is returned and the `project-b` platform ADR is excluded

#### Scenario: Empty project_id is rejected
- **GIVEN** an attempt to insert an ADR or repository with an empty `project_id`
- **WHEN** the database insert is executed
- **THEN** the database rejects the write with a check constraint violation

#### Scenario: Repo sync upserts idempotently on project_id, repo_name, and source_path
- **GIVEN** an ADR synced from `(project_id='project-a', repo_name='service-one', source_path='docs/adr/0001-pg17.md')` with `revision=1` and `approved_sha256='abc'`
- **WHEN** `repo_sync` runs again with identical content
- **THEN** no duplicate row is created and `revision` remains `1`
- **WHEN** `repo_sync` runs again with modified content (`current_sha256='def'`)
- **THEN** the existing row is updated, `revision` increments to `2`, and `approved_sha256` remains `'abc'`

#### Scenario: ADR links enforce allowed kinds and prevent self-links
- **GIVEN** two ADRs `A` and `B` in the same project
- **WHEN** a link `(A, B, 'supersedes')` is created
- **THEN** the link is persisted and returned with `A` and `B`
- **WHEN** a self-link `(A, A, 'relates_to')` or unknown kind is attempted
- **THEN** the database rejects the write

### Requirement: Universal Brownfield ADR Parser

The system SHALL provide a pure-Go `internal/adrparser` package without hardcoded repository names, project names, or `repo_role` assumptions that discovers and parses brownfield ADR Markdown files using universal, configurable rules (for example, via `openspec/config.yaml`).

- Discovery SHALL recursively match configurable glob patterns defaulting to `**/adr/**/*.md` and `**/ADR/**/*.md`, and SHALL extract optional `ticket_key` for task-local paths such as `<TICKET-KEY>/ADR/*.md`.
- Parsing SHALL execute a 3-tier cascade: MADR YAML frontmatter -> Markdown key-value metadata (stripping inline HTML and normalizing Russian and English status names to canonical statuses) -> H1-only fallback.
- When both filename and H1 heading contain an ADR number and they differ, the parser SHALL record a number drift warning in `parse_warnings`.
- The parser SHALL extract relative `.puml` and `.mmd` references into `diagram_refs` and external references (chat, email, Jira, Confluence) into `evidence_refs`.

#### Scenario: Parse MADR YAML frontmatter ADR
- **GIVEN** a Markdown file with valid MADR YAML frontmatter specifying `status: accepted`, `affects_c4`, and relative `.mmd` diagram links
- **WHEN** `internal/adrparser` parses the file
- **THEN** it extracts canonical `status=accepted`, `affects_c4`, and `diagram_refs` with no fallback warnings

#### Scenario: Parse Markdown key-value ADR with HTML tags and Russian status
- **GIVEN** a Markdown file without YAML frontmatter containing `| Статус | <span class="badge">Принято</span> |` and a Jira link
- **WHEN** `internal/adrparser` parses the file
- **THEN** it strips HTML tags, normalizes `Принято` to `accepted`, and records the Jira link in `evidence_refs`

#### Scenario: Parse H1-only ADR with filename vs H1 number drift
- **GIVEN** a file named `PROJ-123/ADR/0005-cache.md` containing only `# ADR-0007: Redis Cache` and no metadata block
- **WHEN** `internal/adrparser` parses the file
- **THEN** it extracts `ticket_key='PROJ-123'`, `title='ADR-0007: Redis Cache'`, defaults `status='draft'`, and records a number drift warning (`5` vs `7`) in `parse_warnings`

### Requirement: Huma v2 REST API for ADRs

The system SHALL expose Huma v2 REST endpoints under `/api/v1/adrs` with OpenAPI 3.1 schema validation and strict `project_id` scoping.

#### Scenario: List and filter ADRs via REST API
- **GIVEN** ADRs exist across multiple projects, scopes, and statuses
- **WHEN** a client sends `GET /api/v1/adrs?project_id=project-a&status=accepted`
- **THEN** the API returns HTTP 200 with only `accepted` ADRs belonging to `project-a`

#### Scenario: Retrieve ADR details with links and approve current SHA-256
- **GIVEN** an ADR with outgoing `supersedes` link and unapproved `current_sha256`
- **WHEN** a client sends `GET /api/v1/adrs/{id}`
- **THEN** the response includes the ADR metadata, `parse_warnings`, `diagram_refs`, `evidence_refs`, and linked ADRs
- **WHEN** a client sends `POST /api/v1/adrs/{id}/approve`
- **THEN** `approved_sha256` is set to `current_sha256`

### Requirement: SSR Web UI for ADRs and Architecture Integration

The system SHALL render pure-Go SSR pages at `/adrs` and `/adrs/{id}`, provide the `g d` keyboard shortcut, and display active ADR badges on `/architecture`.

#### Scenario: Browse ADRs and open detail view
- **GIVEN** ADRs exist in the database
- **WHEN** a user requests `GET /adrs`
- **THEN** the server returns HTTP 200 with a filterable ADR list and registers the `g d` navigation shortcut
- **WHEN** a user requests `GET /adrs/{id}`
- **THEN** the server returns HTTP 200 displaying the ADR body, status, links, `diagram_refs`, `evidence_refs`, and `parse_warnings`

#### Scenario: Active ADR badges appear on /architecture
- **GIVEN** an `accepted` ADR whose `affects_c4` references C4 container `billing-api`
- **WHEN** a user views `/architecture`
- **THEN** the `billing-api` element displays an active ADR badge linking to `/adrs/{id}`

### Requirement: MCP Read Tools and Harness Policy Whitelist

The system SHALL expose `sdd_list_adrs` and `sdd_get_adr` MCP tools, whitelist both as read-only tools in `internal/harness/policy.go`, and retain `sdd_list_decisions` as a legacy tool.

#### Scenario: Agent queries ADRs via MCP read-only tools
- **GIVEN** an agent running under harness policy calls `sdd_list_adrs` or `sdd_get_adr`
- **WHEN** `internal/harness/policy.go` evaluates the tool call
- **THEN** both tools are permitted as read-only operations and return project-scoped ADR data
- **AND** `sdd_list_decisions` remains registered and callable for backward compatibility
