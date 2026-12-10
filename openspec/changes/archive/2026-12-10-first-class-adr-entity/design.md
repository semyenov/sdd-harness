# Design: first-class-adr-entity

## 1. Data Model (PostgreSQL 17 + sqlc)

### 1.1 `repositories` project scoping
Add `project_id TEXT NOT NULL DEFAULT 'default' CHECK (project_id <> '')` (or backfill existing rows before enforcing `NOT NULL CHECK (project_id <> '')`) to `repositories` so every synced repository belongs to an explicit, configurable project namespace (e.g., `project-a` vs `project-b`). No project names, repository names, or `repo_role` values are hardcoded.

### 1.2 `adrs` table
```sql
CREATE TABLE adrs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         TEXT NOT NULL CHECK (project_id <> ''),
    scope              TEXT NOT NULL CHECK (scope IN ('service', 'platform')),
    repo_name          TEXT NOT NULL DEFAULT '',
    source_path        TEXT NOT NULL DEFAULT '',
    adr_number         INTEGER,
    ticket_key         TEXT,
    title              TEXT NOT NULL CHECK (title <> ''),
    status             TEXT NOT NULL CHECK (status IN (
                           'draft', 'proposed', 'accepted', 'amended',
                           'superseded', 'deprecated', 'rejected'
                       )),
    body_md            TEXT NOT NULL DEFAULT '',
    affects_c4         JSONB NOT NULL DEFAULT '[]'::jsonb,
    evidence_refs      JSONB NOT NULL DEFAULT '[]'::jsonb,
    diagram_refs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    parse_warnings     JSONB NOT NULL DEFAULT '[]'::jsonb,
    source_material_id UUID REFERENCES source_materials(id) ON DELETE SET NULL,
    current_sha256     TEXT NOT NULL DEFAULT '',
    approved_sha256    TEXT NOT NULL DEFAULT '',
    revision           INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT adrs_project_repo_source_unique UNIQUE (project_id, repo_name, source_path)
);
```
Notes:
- `project_id` is mandatory and non-empty. Queries for `scope = 'platform'` MUST filter by `project_id = $1` so platform ADRs never leak across projects.
- `ticket_key` is optional (`NULL` when not task-local) and populated for task-local ADRs such as `<TICKET-KEY>/ADR/*.md`.
- `affects_c4` stores JSON array of C4 element identifiers/refs affected by the ADR.
- `evidence_refs` stores JSON array of typed references (`chat`, `email`, `jira`, `confluence`, `url`) with metadata.
- `diagram_refs` stores JSON array of relative paths to `.puml` or `.mmd` files referenced by or located alongside the ADR.
- `parse_warnings` stores JSON array of structured parser warnings (e.g., filename vs H1 number drift, unknown status fallback, malformed frontmatter).
- `UNIQUE (project_id, repo_name, source_path)` provides the idempotent upsert key for `repo_sync`.
- Indexes: `(project_id, status)`, `(project_id, scope)`, `(project_id, repo_name)`, `(project_id, ticket_key)` where `ticket_key IS NOT NULL`, and GIN index on `affects_c4`.

### 1.3 `adr_links` table
```sql
CREATE TABLE adr_links (
    from_adr_id UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    to_adr_id   UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('supersedes', 'parent', 'relates_to')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (from_adr_id, to_adr_id, kind),
    CHECK (from_adr_id <> to_adr_id)
);
```

## 2. Universal Brownfield Parser (`internal/adrparser`)

The parser is pure Go with zero hardcoded project names, repository names, `repo_role` bindings, or company-specific templates. All discovery paths, glob patterns, `project_id`, `repo_role`, and status aliases are configurable (for example, via `openspec/config.yaml`).

### 2.1 File Discovery
- Accepts configurable glob patterns; default patterns are `**/adr/**/*.md` and `**/ADR/**/*.md`.
- Walks the repository tree recursively (respecting `.ctxignore` / standard ignored dirs like `.git`, `node_modules`, `.worktrees`).
- Extracts optional `ticket_key` when path matches `<TICKET-KEY>/ADR/*.md` (case-insensitive `adr` segment preceded by a ticket-like segment `[A-Z][A-Z0-9]+-[0-9]+`).

### 2.2 Three-Tier Parsing Cascade
1. **Tier 1: MADR YAML frontmatter** (`--- ... ---` at top of file):
   - Extracts `title`, `status`, `scope`, `ticket_key`, `affects_c4`, `evidence_refs`, `supersedes`/`links`, etc.
2. **Tier 2: Markdown key-value metadata** (e.g. `**Status:** Accepted`, `- Статус: Принято`, table rows `| Статус | <span>Принято</span> |`):
   - Strips inline HTML tags before value extraction.
   - Normalizes Russian and English status strings into canonical values:
     - `draft`: `draft`, `черновик`, `в работе`, `wip`
     - `proposed`: `proposed`, `предложено`, `на согласовании`, `review`, `rfc`
     - `accepted`: `accepted`, `принято`, `утверждено`, `approved`, `active`, `действует`
     - `amended`: `amended`, `изменено`, `обновлено`, `дополнено`
     - `superseded`: `superseded`, `заменено`, `устарело (заменено)`
     - `deprecated`: `deprecated`, `устарело`, `выведено из эксплуатации`
     - `rejected`: `rejected`, `отклонено`
   - Unrecognized statuses fall back to `draft` and append a warning to `parse_warnings`.
3. **Tier 3: H1-only fallback**:
   - Uses the first `# ...` heading as `title` (or filename stem if no H1 exists), defaults `status` to `draft`, and records a warning if metadata was absent.

### 2.3 Number Drift & Reference Extraction
- Parses optional ADR number from both filename (e.g., `0012-use-pg17.md` -> `12`) and H1 heading (e.g., `# ADR-0014: Use PG17` -> `14`).
- If both are present and differ, records a `number_drift` warning in `parse_warnings` with both values.
- Extracts `diagram_refs`: relative Markdown links/references to `.puml` and `.mmd` files alongside the ADR (and sibling `.puml`/`.mmd` files in the same directory when referenced).
- Extracts `evidence_refs`: links to Jira, Confluence, chat, or email threads found in metadata or standard References/Evidence sections.

## 3. Repository Sync Integration

During `repo_sync`, discovered ADR files are hashed (`current_sha256`) and upserted into `adrs` via `ON CONFLICT (project_id, repo_name, source_path) DO UPDATE`:
- Updates `title`, `status`, `body_md`, `affects_c4`, `evidence_refs`, `diagram_refs`, `parse_warnings`, `ticket_key`, `source_material_id`, `current_sha256`, and increments `revision` when `current_sha256` changes.
- Preserves `approved_sha256` so governance UI can detect unapproved drift (`current_sha256 <> approved_sha256`).
- Resolves explicit links into `adr_links` within the same `project_id`.

## 4. Huma v2 REST API (`/api/v1/adrs`)

Registered in `internal/api` using `github.com/danielgtaylor/huma/v2`:
- `GET /api/v1/adrs`: list ADRs filtered by `project_id`, `scope`, `repo_name`, `status`, `ticket_key`, `c4_ref`, `q` (search). Enforces `project_id` scoping so `scope=platform` ADRs are only returned for the requested project.
- `GET /api/v1/adrs/{id}`: get single ADR with resolved `links` (`outgoing` and `incoming` from `adr_links`).
- `POST /api/v1/adrs`: create an ADR (validates `project_id`, `scope`, `status`, `title`).
- `PATCH /api/v1/adrs/{id}`: update ADR fields and increment `revision` when content changes.
- `POST /api/v1/adrs/{id}/approve`: set `approved_sha256 = current_sha256` and record audit event.
- `POST /api/v1/adrs/{id}/links` and `DELETE /api/v1/adrs/{id}/links`: manage `adr_links` (`supersedes`, `parent`, `relates_to`) within the same `project_id`.

## 5. SSR Web UI (`internal/web`)

Pure Go SSR (templ/html):
- `/adrs`: filterable ADR registry (by project, scope, repo, status, ticket_key), showing status badges, scope, repo/path, parse warning count, and approval drift indicator.
- `/adrs/{id}`: detail page rendering Markdown body, metadata, `affects_c4` links, `evidence_refs`, `diagram_refs`, `parse_warnings`, `adr_links` graph/list, and approval status.
- Global keyboard navigation shortcut `g d` navigates to `/adrs`.
- `/architecture`: displays active ADR badges (`accepted`/`amended`) on C4 nodes/elements matched via `affects_c4`, linking directly to `/adrs/{id}`.

## 6. MCP & Harness Policy (`internal/mcp`, `internal/harness/policy.go`)

- Add MCP tool `sdd_list_adrs`: accepts `project_id`, optional `scope`, `repo_name`, `status`, `ticket_key`, `c4_ref`, `limit`; returns matching ADRs (always scoped to `project_id`).
- Add MCP tool `sdd_get_adr`: accepts `id` (or `project_id` + `repo_name` + `source_path`); returns full ADR with `adr_links` and `parse_warnings`.
- Add `sdd_list_adrs` and `sdd_get_adr` to the read-only tool whitelist in `internal/harness/policy.go`.
- Keep `sdd_list_decisions` unchanged as a legacy read tool for backward compatibility.
