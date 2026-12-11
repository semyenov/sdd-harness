# Design: SDD-101 Unified CTX Hub URLs -- Wave 1

## 1. Architectural Context and C3 Component Placement

### Verification Against `openspec/architecture.yaml`

Before introducing a unified URL builder, we evaluated three candidate package locations against the C3 boundaries declared in `openspec/architecture.yaml`:

| Candidate | `openspec/architecture.yaml` Status | Importers Allowed Today | Requires Editing `architecture.yaml`? | Decision |
|-----------|-------------------------------------|-------------------------|---------------------------------------|----------|
| New `internal/weburl` | Uncovered (`uncovered_package` violation) | None | Yes (new component + `allowed_imports` in 12+ components) | Rejected |
| `internal/ctxpaths` | Leaf (`stdlib_only: true`) | Only `sources`, `harness`, `ctxclient`, `tui`, `cmd-ctx` (NOT `store`, `service`, `api`, `mcp`, `notify`, `jobs`, `cmd-ctx-serve`) | Yes (7+ server components) | Rejected |
| **`internal/contracts`** | **Leaf (`packages: [internal/contracts]`, imports only Go stdlib)** | **All target consumers: `store`, `service`, `api` (incl. `internal/api/views/...`), `mcp`, `notify`, `jobs`, `sources`, `harness`, `ctxclient`, `tui`, `cmd-ctx`, `cmd-ctx-serve`, `contextpack`, `security`, `adrparser`** | **No (zero edits)** | **Selected** |

**Placement rules for `internal/contracts`:**
- `openspec/architecture.yaml` maps component `contracts` to `packages: [internal/contracts]` (non-recursive, without `/...`). Therefore new files MUST live directly in package `contracts` (`internal/contracts/weburl.go`, `internal/contracts/url_audit.go`, and corresponding `*_test.go` files) rather than a subpackage.
- All new files in `internal/contracts` MUST remain strictly stdlib-only (`errors`, `fmt`, `net/url`, `regexp`, `sort`, `strconv`, `strings`) so zero transitive dependencies are introduced across the 15+ importing components.

## 2. Zero-Collision Model and Reserved Segment Registries

### 2.1 Level-1 Reserved Segments (Projects -- 33 entries)

A `project_id` (and `tasks.project_key` when used as a URL project segment) MUST NOT match any of the following 33 top-level reserved routes (exact lowercase match):

```text
api, mcp, assets, inbox, tasks, specs, adrs, architecture, proposals, pages,
reviews, review, agents, leases, handoffs, events, timeline, team, ui, docs,
schemas, downloads, health, projects, login, logout, static, search, settings,
install.sh, install.ps1, openapi.json, openapi.yaml
```

### 2.2 Level-2 Reserved Segments (Repositories Within a Project -- 16 entries)

A `repo_slug` inside `/<project>/<repo>` MUST NOT match any of the following 16 project-scoped sub-routes (exact lowercase match):

```text
tasks, specs, adrs, architecture, proposals, pages, reviews, review, agents,
leases, handoffs, events, timeline, search, settings, overview
```

Note: `api` is reserved at Level 1 (cannot be a project name `/api`), but is intentionally NOT reserved at Level 2 (a repository may legitimately have `repo_slug = "api"` under `/<project>/api` unless another repository in the same project already owns `"api"`).

### 2.3 Segment Validation Grammar

Both `project_id` and `repo_slug` MUST satisfy all of the following rules:

1. **Format:** strictly lowercase ASCII slug matching `^[a-z0-9][a-z0-9._-]{0,63}$` (1 to 64 characters; must start with `[a-z0-9]`).
2. **Forbidden substrings and characters:** MUST NOT contain `/`, `..`, `%`, whitespace (` `, `\t`, `\r`, `\n`), `\`, or uppercase ASCII characters.
   - Because `.` is permitted in the character class `[a-z0-9._-]`, validation MUST explicitly check `!strings.Contains(seg, "..")` in addition to the regular expression so strings such as `a..b` are rejected.
3. **Reserved check:**
   - `ValidateProjectSegment(seg string) error` checks grammar + Level-1 registry.
   - `ValidateRepoSlug(seg string) error` checks grammar + Level-2 registry.
4. **Typed sentinel errors in `internal/contracts`:**
   - `ErrInvalidURLSegment` -- empty, exceeds 64 chars, uppercase, contains forbidden characters (`/`, `..`, `%`, whitespace), or violates regex.
   - `ErrReservedProjectSegment` -- matches Level-1 registry (wraps `ErrInvalidURLSegment`).
   - `ErrReservedRepoSegment` -- matches Level-2 registry (wraps `ErrInvalidURLSegment`).
   - `ErrInvalidURLIdentifier` -- invalid leaf identifier (`id`, `slug`, `ticket_key_or_uuid`, or `revision <= 0`).

### 2.4 Repository Slug Derivation and Collision Matrix

`DeriveRepoSlug(repoID string) string`:
- Trims whitespace and trailing `/`, converts to lowercase.
- Extracts the final segment after the last `/` (or the full value if no `/` is present).
- Does NOT silently mutate or append suffixes when the derived slug is reserved or already occupied.

| Case | Example Input | Outcome | Error / Status |
|------|---------------|---------|----------------|
| Valid derived slug, unoccupied | `project_id="payments"`, `repo_id="acme/ledger"`, `repo_slug=""` | Persisted with `repo_slug="ledger"` | Success |
| Valid explicit slug override | `project_id="payments"`, `repo_id="org-b/api"`, `repo_slug="partner-api"` | Persisted with `repo_slug="partner-api"` | Success |
| Idempotent update of same `repo_id` | Re-upsert `repo_id="org-a/api"` with `project_id="payments"`, `repo_slug="api"` | Updated in place | Success |
| Derived slug collides with L2 reserved word | `project_id="payments"`, `repo_id="acme/tasks"`, `repo_slug=""` | Rejected; caller must supply explicit non-reserved `repo_slug` | `ErrReservedRepoSegment` (HTTP `422`) |
| Explicit slug collides with L2 reserved word | `project_id="payments"`, `repo_id="acme/svc"`, `repo_slug="specs"` | Rejected | `ErrReservedRepoSegment` (HTTP `422`) |
| Duplicate `(project_id, repo_slug)` across distinct repos | `org-a/api` exists in `payments` with `repo_slug="api"`; register `org-b/api` in `payments` without distinct `repo_slug` | Rejected; no silent overwrite or auto-suffix | `store.ErrConflict` (HTTP `409`) |
| Same `repo_slug` in DIFFERENT projects | `org-a/api` in `proj-a` and `org-b/api` in `proj-b` | Both allowed (`UNIQUE (project_id, repo_slug)`) | Success |
| Reserved `project_id` | `project_id="inbox"` or `project_id="api"` | Rejected | `ErrReservedProjectSegment` (HTTP `422`) |
| Traversal or encoded segment | `project_id="foo..bar"` or `repo_slug="a%2fb"` | Rejected | `ErrInvalidURLSegment` (HTTP `422`) |

## 3. Canonical URL Builder Contract (`internal/contracts/weburl.go`)

Every URL builder function is pure, deterministic, and fail-closed: it returns `(string, error)` (except zero-argument global routes which return `string`). Builders validate every segment before formatting, never emit double slashes, never accept host/scheme prefixes, and guarantee a leading `/`.

### 3.1 Canonical Resource Ownership Matrix

| Scope | Resource | Canonical Path | Builder Signature |
|-------|----------|----------------|-------------------|
| Global | Inbox | `/inbox` | `URLInbox() string` |
| Global | Team | `/team` | `URLTeam() string` |
| Global | Projects directory | `/projects` | `URLProjects() string` |
| Project | Project home | `/<project>` | `URLProject(project string) (string, error)` |
| Project | Tasks list | `/<project>/tasks` | `URLProjectTasks(project string) (string, error)` |
| Project | Task detail | `/<project>/tasks/<ticket_key_or_uuid>` | `URLProjectTask(project, taskKeyOrID string) (string, error)` |
| Project | Proposal detail | `/<project>/proposals/<id>` | `URLProjectProposal(project, id string) (string, error)` |
| Project | Action page detail | `/<project>/pages/<id>` | `URLProjectPage(project, id string) (string, error)` |
| Project | Review detail | `/<project>/reviews/<task_key_or_id>` | `URLProjectReview(project, taskKeyOrID string) (string, error)` |
| Project | Platform ADR detail | `/<project>/adrs/<id>` | `URLProjectADR(project, id string) (string, error)` |
| Project | Project architecture | `/<project>/architecture` | `URLProjectArchitecture(project string) (string, error)` |
| Project | Project specs list | `/<project>/specs` | `URLProjectSpecs(project string) (string, error)` |
| Project | Project agents | `/<project>/agents` | `URLProjectAgents(project string) (string, error)` |
| Project | Project events | `/<project>/events` | `URLProjectEvents(project string) (string, error)` |
| Project | Project timeline | `/<project>/timeline` | `URLProjectTimeline(project string) (string, error)` |
| Repository | Repository home | `/<project>/<repo>` | `URLRepo(project, repo string) (string, error)` |
| Repository | Repo architecture | `/<project>/<repo>/architecture` | `URLRepoArchitecture(project, repo string) (string, error)` |
| Repository | Repo specs list | `/<project>/<repo>/specs` | `URLRepoSpecs(project, repo string) (string, error)` |
| Repository | Repo spec detail | `/<project>/<repo>/specs/<slug>` | `URLRepoSpec(project, repo, slug string) (string, error)` |
| Repository | Repo spec revision | `/<project>/<repo>/specs/<slug>/revisions/<n>` | `URLRepoSpecRevision(project, repo, slug string, revision int64) (string, error)` |
| Repository | Service ADR detail | `/<project>/<repo>/adrs/<id>` | `URLRepoADR(project, repo, id string) (string, error)` |
| Repository | Repo tasks | `/<project>/<repo>/tasks` | `URLRepoTasks(project, repo string) (string, error)` |
| Repository | Repo proposals | `/<project>/<repo>/proposals` | `URLRepoProposals(project, repo string) (string, error)` |
| Repository | Repo agents | `/<project>/<repo>/agents` | `URLRepoAgents(project, repo string) (string, error)` |
| Repository | Repo events | `/<project>/<repo>/events` | `URLRepoEvents(project, repo string) (string, error)` |
| Global Spec | Spec without `repo_name` | `/specs/<slug>` | `URLGlobalSpec(slug string) (string, error)` |
| Global Spec | Spec revision without `repo_name` | `/specs/<slug>/revisions/<n>` | `URLGlobalSpecRevision(slug string, revision int64) (string, error)` |

### 3.2 Dispatch Helpers and Leaf Validation

- `URLSpec(project, repo, slug string) (string, error)`:
  - When `repo == ""` (global specification without `repo_name`): delegates to `URLGlobalSpec(slug)`.
  - When `repo != ""`: delegates to `URLRepoSpec(project, repo, slug)` (both `project` and `repo` MUST pass validation).
- `URLSpecRevision(project, repo, slug string, revision int64) (string, error)`:
  - Same dispatch for revision routes (`revision >= 1`).
- `URLADR(project, repo string, scope ADRScope, id string) (string, error)`:
  - `ADRScopePlatform` -> `URLProjectADR(project, id)`.
  - `ADRScopeService` -> `URLRepoADR(project, repo, id)` (fails if `repo` is empty or invalid).
  - Unknown scope -> `ErrInvalidURLIdentifier`.
- **Leaf identifier validation (`validateLeafSegment`):**
  - Rejects empty strings, whitespace, control chars, `/`, `\`, `..`, `%`, `?`, `#`, and lengths `> 128`.
  - Applies `url.PathEscape` defensively after allowlist validation.
  - Revision numbers MUST satisfy `revision >= 1`.

## 4. Pre-Migration Collision Audit (`internal/contracts/url_audit.go` + `internal/store`)

Before switching routes in Wave 2 (and before applying strict uniqueness in production environments with pre-existing data), operators and CI run a read-only collision audit.

### 4.1 Pure Audit API (`internal/contracts`)

```go
type URLAuditInput struct {
    Repositories []URLAuditRepository
    Tasks        []URLAuditTask
    Specs        []URLAuditSpec
    ADRs         []URLAuditADR
}

type URLCollisionFinding struct {
    EntityKind      string `json:"entity_kind"`      // repository | task | spec | adr
    EntityID        string `json:"entity_id"`        // repo_id / task UUID / spec id / adr id
    Field           string `json:"field"`            // project_id | repo_slug | project_key | ticket_key | slug | repo_name
    Value           string `json:"value"`            // offending identifier (no PII)
    Code            string `json:"code"`             // reserved_project_segment | invalid_project_segment | reserved_repo_slug | invalid_repo_slug | duplicate_project_repo_slug | duplicate_project_ticket_key_ci | invalid_spec_slug | orphan_repo_reference | missing_task_project_key
    Message         string `json:"message"`
    SuggestedAction string `json:"suggested_action"`
}

type URLAuditReport struct {
    HasBlocking bool                  `json:"has_blocking"`
    Counts      map[string]int        `json:"counts"`
    Findings    []URLCollisionFinding `json:"findings"`
}

func AuditURLCollisions(in URLAuditInput) URLAuditReport
```

### 4.2 Audit Rules

1. **`repositories`:**
   - Validate normalized `project_id` with `ValidateProjectSegment` -> `reserved_project_segment` or `invalid_project_segment`.
   - Resolve effective `repo_slug` (explicit `repo_slug` if non-empty, else `DeriveRepoSlug(repo_id)`) and validate with `ValidateRepoSlug` -> `reserved_repo_slug` or `invalid_repo_slug`.
   - Group by `(project_id, effective_repo_slug)`: if > 1 distinct `repo_id` maps to the same pair, emit `duplicate_project_repo_slug` for every colliding `repo_id` (sorted deterministically by `repo_id`).
2. **`tasks`:**
   - If `project_key != ""`, validate `strings.ToLower(project_key)` with `ValidateProjectSegment` -> `reserved_project_segment` or `invalid_project_segment`.
   - If `project_key == ""` and `primary_repo_id != ""`, emit `missing_task_project_key` (action: backfill from `repositories.project_id`).
   - Group non-empty `ticket_key` by `(strings.ToLower(project_key), strings.ToLower(ticket_key))`: if > 1 distinct task ID maps to the same pair, emit `duplicate_project_ticket_key_ci` for every colliding task.
3. **`specs`:**
   - Validate `slug` as a safe URL leaf segment -> `invalid_spec_slug`.
   - If `repo_id != ""` (or `repo_name != ""`): validate `project_id` against Level-1 rules, and check that the referenced repo exists in `repositories` (`orphan_repo_reference` if missing).
4. **`adrs`:**
   - Validate `project_id` with `ValidateProjectSegment` -> `reserved_project_segment` or `invalid_project_segment`.
   - If `scope == "service"`: verify `repo_name != ""` and references a registered repository (`orphan_repo_reference` if missing) whose effective `repo_slug` is valid.
5. **Determinism & Privacy:**
   - Findings are sorted by `(EntityKind, Code, EntityID, Field)`.
   - `AuditURLCollisions` inspects only structural identifiers (`id`, `project_id`, `repo_id`, `repo_slug`, `project_key`, `ticket_key`, `slug`, `scope`) and NEVER reads or emits task descriptions, Markdown bodies, actor emails, or credentials.
6. **Store Integration:**
   - `Repository` (or a dedicated `URLAuditStore` embedded in `Repository`) exposes `AuditURLCollisions(ctx context.Context) (contracts.URLAuditReport, error)` on both `PGStore` and `MemoryStore`.

## 5. Database Schema, PG 17 Migration, `sqlc`, and `MemoryStore` Parity

### 5.1 Goose Migration (`internal/store/migrations/20261211120000_sdd_101_unified_urls_wave1.sql`)

```sql
-- +goose Up

-- 1. Repositories: add repo_slug, backfill from last segment of repo_id, enforce NOT NULL + non-empty + UNIQUE (project_id, repo_slug).
ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS repo_slug TEXT NOT NULL DEFAULT '';

UPDATE repositories
SET project_id = CASE
    WHEN COALESCE(NULLIF(TRIM(project_id), ''), '') <> '' THEN LOWER(TRIM(project_id))
    WHEN COALESCE(NULLIF(TRIM(architecture_json->>'project_id'), ''), '') <> '' THEN LOWER(TRIM(architecture_json->>'project_id'))
    WHEN POSITION('/' IN repo_id) > 1 THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END;

UPDATE repositories
SET repo_slug = LOWER(
    CASE
        WHEN POSITION('/' IN TRIM(BOTH '/' FROM repo_id)) > 0
            THEN REGEXP_REPLACE(TRIM(BOTH '/' FROM repo_id), '^.*/', '')
        ELSE TRIM(BOTH '/' FROM repo_id)
    END
)
WHERE repo_slug = '';

ALTER TABLE repositories
    DROP CONSTRAINT IF EXISTS repositories_repo_slug_nonempty;
ALTER TABLE repositories
    ADD CONSTRAINT repositories_repo_slug_nonempty CHECK (repo_slug <> '');

CREATE UNIQUE INDEX IF NOT EXISTS uq_repositories_project_slug
    ON repositories (project_id, repo_slug);

-- 2. Immutable spec_revisions history table + backfill for existing specs.
CREATE TABLE IF NOT EXISTS spec_revisions (
    id                  TEXT PRIMARY KEY,
    spec_id             TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    revision            BIGINT NOT NULL CHECK (revision >= 1),
    status              TEXT NOT NULL CHECK (status IN ('draft', 'approved', 'superseded')),
    content_sha256      TEXT NOT NULL DEFAULT '',
    material_version_id TEXT NULL REFERENCES material_versions(id) ON DELETE SET NULL,
    body_markdown       TEXT NOT NULL DEFAULT '',
    approved_at         TIMESTAMPTZ NULL,
    approved_by         TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_spec_revisions_spec_revision UNIQUE (spec_id, revision)
);

CREATE INDEX IF NOT EXISTS idx_spec_revisions_spec_rev
    ON spec_revisions (spec_id, revision DESC);

INSERT INTO spec_revisions (
    id, spec_id, revision, status, content_sha256,
    material_version_id, body_markdown, approved_at, approved_by, created_at
)
SELECT
    gen_random_uuid()::text,
    sp.id,
    sp.revision,
    sp.status,
    sp.current_sha256,
    m.current_version_id,
    COALESCE(b.body_text, ''),
    sp.approved_at,
    sp.approved_by,
    sp.updated_at
FROM specs sp
LEFT JOIN materials m ON m.id = sp.source_material_id
LEFT JOIN material_versions mv ON mv.id = m.current_version_id
LEFT JOIN blobs b ON b.sha256 = mv.blob_sha256
ON CONFLICT (spec_id, revision) DO NOTHING;

-- 3. Tasks: backfill missing project_key from primary task_repositories -> repositories.project_id,
--    normalize project_key to lowercase, and switch uq_tasks_project_ticket_key to case-insensitive uniqueness.
UPDATE tasks
SET project_key = LOWER(TRIM(project_key))
WHERE project_key <> LOWER(TRIM(project_key));

UPDATE tasks t
SET project_key = r.project_id
FROM task_repositories tr
JOIN repositories r ON r.repo_id = tr.repo_id
WHERE tr.task_id = t.id
  AND tr.role = 'primary'
  AND t.project_key = ''
  AND r.project_id <> ''
  AND NOT EXISTS (
      SELECT 1
      FROM tasks conflict_t
      WHERE conflict_t.id <> t.id
        AND conflict_t.ticket_key <> ''
        AND LOWER(conflict_t.project_key) = LOWER(r.project_id)
        AND LOWER(conflict_t.ticket_key) = LOWER(t.ticket_key)
  );

DROP INDEX IF EXISTS uq_tasks_project_ticket_key;
CREATE UNIQUE INDEX uq_tasks_project_ticket_key
    ON tasks (LOWER(project_key), LOWER(ticket_key))
    WHERE ticket_key <> '';

-- +goose Down
DROP INDEX IF EXISTS uq_tasks_project_ticket_key;
CREATE UNIQUE INDEX uq_tasks_project_ticket_key
    ON tasks (project_key, ticket_key)
    WHERE ticket_key <> '';

DROP INDEX IF EXISTS idx_spec_revisions_spec_rev;
DROP TABLE IF EXISTS spec_revisions;

DROP INDEX IF EXISTS uq_repositories_project_slug;
ALTER TABLE repositories
    DROP CONSTRAINT IF EXISTS repositories_repo_slug_nonempty;
ALTER TABLE repositories
    DROP COLUMN IF EXISTS repo_slug;
```

**Design note on index naming:** Keeping the index name `uq_tasks_project_ticket_key` (now on `(LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`) preserves compatibility with `TestPGStoreDataModelWave2ProjectKeyAndAssignments` in `internal/store/data_model_wave2_pg_test.go`, which verifies `uq_tasks_project_ticket_key` exists in `pg_indexes`.

### 5.2 Synchronization of `internal/store/schema/schema.sql`

Update `internal/store/schema/schema.sql` so `sqlc generate` matches PostgreSQL 17:
- `repositories`: add `repo_slug TEXT NOT NULL CHECK (repo_slug <> '')` and `CREATE UNIQUE INDEX uq_repositories_project_slug ON repositories (project_id, repo_slug);`.
- `specs`: add `project_id TEXT NOT NULL DEFAULT 'default'`, `repo_id TEXT NOT NULL DEFAULT ''`, `trust_level TEXT NOT NULL DEFAULT 'canonical' CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))`, `idx_specs_project_repo`, `idx_specs_project_trust` (missing from `schema.sql` after migration `20261210070000`).
- `spec_revisions`: add full table definition and `idx_spec_revisions_spec_rev`.
- `tasks`: update `uq_tasks_project_ticket_key` to `ON tasks (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`.

### 5.3 `sqlc` Queries and `RepositoryRegistryStore` / `SpecProposalStore` / `TaskMailStore` Changes

#### A. `internal/store/queries/multirepo.sql` and `multirepo_postgres.go` (100% `dbgen`)
- `RepositoryRecord` gains `RepoSlug string` (`json:"repo_slug,omitempty"`).
- `UpsertRepository`: read/write `project_id` and `repo_slug` (explicitly included in `INSERT`, `ON CONFLICT (repo_id) DO UPDATE`, and `RETURNING`).
- `GetRepository`, `ResolveRepositoryByRemote`, `ListRepositories`: include `project_id`, `repo_slug`.
- New queries:
  - `GetRepositoryByProjectSlug` (`WHERE project_id = $1 AND repo_slug = $2`).
  - `ListRepositoriesByProject` (`WHERE project_id = $1 ORDER BY repo_slug ASC, repo_id ASC`).
- `PGStore.UpsertRepository` and `MemoryStore.UpsertRepository`:
  1. Normalize `repo_id` (lowercase, trim).
  2. Resolve `project_id`: explicit `rec.ProjectID` -> `architecture_json.project_id` -> leading segment of `repo_id` before `/` -> `"default"`; normalize lowercase and validate with `contracts.ValidateProjectSegment`.
  3. Resolve `repo_slug`: explicit `rec.RepoSlug` (lowercase, trim) if non-empty, else `contracts.DeriveRepoSlug(rec.RepoID)`; validate with `contracts.ValidateRepoSlug`.
  4. Map PostgreSQL unique violation (`23505`) on `uq_repositories_project_slug` to `ErrConflict` (and enforce the same `(project_id, repo_slug)` uniqueness check for distinct `repo_id` in `MemoryStore`).
- `internal/api/repos_api.go`: accept optional `project_id` and `repo_slug` in `RegisterRepoInput`, map `contracts.ErrInvalidURLSegment` (incl. reserved segment errors) to HTTP `422 Unprocessable Entity` and `store.ErrConflict` to HTTP `409 Conflict`.

#### B. `internal/store/queries/specs.sql`, `SpecRecord`, and `spec_revisions`
- `SpecRecord` gains `ProjectID string` (`json:"project_id,omitempty"`) and `RepoID string` (`json:"repo_id,omitempty"`).
- New domain struct `SpecRevisionRecord`:
  ```go
  type SpecRevisionRecord struct {
      ID                string               `json:"id"`
      SpecID            string               `json:"spec_id"`
      Revision          int64                `json:"revision"`
      Status            contracts.SpecStatus `json:"status"`
      ContentSHA256     string               `json:"content_sha256"`
      MaterialVersionID string               `json:"material_version_id,omitempty"`
      BodyMarkdown      string               `json:"body_markdown"`
      ApprovedAt        *time.Time           `json:"approved_at,omitempty"`
      ApprovedBy        string               `json:"approved_by,omitempty"`
      CreatedAt         time.Time            `json:"created_at"`
  }
  ```
- `queries/specs.sql`:
  - `InsertSpec` writes `project_id`, `repo_id`, `repo_name`, `spec_kind`, `slug`, `title`, `source_material_id`, `current_sha256`.
  - `UpdateSpec` updates `project_id`, `repo_id`, `title`, `source_material_id`, `current_sha256`, `spec_kind`, `status`, `revision = revision + 1`.
  - `GetSpecBySlug`, `ListSpecs`, `ListSpecsByRepo` select `project_id`, `repo_id` alongside existing columns.
  - Add `InsertSpecRevision`, `GetSpecRevision`, `ListSpecRevisions`, and `GetMaterialCurrentSnapshot` (or join `materials`/`material_versions`/`blobs` by `source_material_id`) in `queries/specs.sql`.
- **Atomic revision recording (transaction in `PGStore`, mutex in `MemoryStore`):**
  - `UpsertSpecForRepo`:
    - Resolves `repo_id = strings.TrimSpace(repoName)` and `project_id`: if `repo_id != ""` and exists in `repositories`, use `repositories.project_id`; else if `repo_id` contains `/`, use `strings.ToLower(beforeSlash)`; else `"default"`.
    - Inside a transaction (`s.pool.Begin(ctx)` + `s.q.WithTx(tx)`):
      - On new spec (`revision = 1`): inserts into `specs` AND inserts immutable snapshot into `spec_revisions` (`revision = 1`, `status = 'draft'`, `content_sha256`, `material_version_id`, `body_markdown`).
      - On changed spec (`current_sha256`, `title`, or `spec_kind` changed): updates `specs` (`revision = revision + 1`) AND inserts immutable snapshot into `spec_revisions` for the new `revision`.
      - On unchanged spec: no update and no duplicate `spec_revisions` row.
  - `ApproveSpecForRepo`:
    - Inside a transaction (`s.pool.Begin(ctx)` + `s.q.WithTx(tx)`):
      - Executes `ApproveSpec` (optimistic lock on `current_sha256` and `revision`, incrementing `revision` to `expectedRevision + 1` and setting `status = 'approved'`, `approved_at`, `approved_by`).
      - Inserts immutable snapshot into `spec_revisions` for the newly incremented `revision` with `status = 'approved'`, `content_sha256 = approved_sha256`, `material_version_id`, `body_markdown`, `approved_at`, `approved_by`.
- New `SpecProposalStore` methods:
  - `GetSpecRevision(ctx context.Context, specID string, revision int64) (*SpecRevisionRecord, error)`
  - `ListSpecRevisions(ctx context.Context, specID string) ([]SpecRevisionRecord, error)`

#### C. `tasks` (`contracts.Task`, `CreateTaskInput`, `TaskFilter`, `tasks_sessions_postgres.go`, `tasks_sessions_memory.go`, `project_task.go`)
- Add `ProjectKey string` (`json:"project_key,omitempty"`) to `contracts.Task`, `store.CreateTaskInput`, and `store.TaskFilter`, plus `PrimaryRepoID string` to `store.CreateTaskInput`.
- In `CreateTask` (`PGStore` and `MemoryStore`):
  1. Determine `project_key`:
     - If `in.ProjectKey != ""` -> `strings.ToLower(strings.TrimSpace(in.ProjectKey))`.
     - Else if `in.PrimaryRepoID != ""` -> look up `repositories.project_id` for `strings.ToLower(strings.TrimSpace(in.PrimaryRepoID))` (return `ErrNotFound` if repo does not exist).
  2. If `project_key != ""`, validate with `contracts.ValidateProjectSegment(project_key)` (fail closed on reserved or malformed project segment).
  3. Persist `project_key` in `INSERT INTO tasks (..., project_key, ...)`.
  4. Enforce case-insensitive uniqueness of `(LOWER(project_key), LOWER(ticket_key))` when `ticket_key != ""`:
     - `PGStore`: enforced by `uq_tasks_project_ticket_key` unique index, mapped to `ErrConflict`.
     - `MemoryStore`: explicit scan under lock checking `strings.EqualFold(existing.ProjectKey, projectKey) && strings.EqualFold(existing.TicketKey, ticketKey)` when `ticketKey != ""` -> returns `ErrConflict`.
  5. `nextAutoTicketKey` checks uniqueness per `(LOWER(project_key), LOWER(ticket_key))` (or globally when `project_key == ""`) so auto-generated keys never collide.
- In `SetTaskRepositories`:
  - When a link with `role == "primary"` is saved and the task currently has `project_key == ""`, update `tasks.project_key` from the primary repository's `project_id` (inside the same transaction / lock; returning `ErrConflict` if that would violate `(LOWER(project_key), LOWER(ticket_key))`).
- In `POST /api/v1/tasks` (`internal/api/tasks.go`):
  - Pass resolved primary `repo_id` (from `repoLinks` where `role == "primary"`) into `CreateTaskInput.PrimaryRepoID` so `tasks.project_key` is populated atomically on task creation.
- In `LookupProjectTask` and `ResolveProjectTask` (`project_task.go`):
  - Match using `LOWER(project_key) = LOWER($1) AND LOWER(ticket_key) = LOWER($2)` (and case-insensitive matching in `MemoryStore`).
- Add `GetTaskByProjectTicket(ctx context.Context, projectKey, ticketKey string) (*contracts.Task, error)` to `TaskMailStore`, `PGStore`, and `MemoryStore`.

## 6. Failure Modes, Migration Safety, and Rollback Plan

1. **Pre-existing duplicate `(project_id, repo_slug)` or case-insensitive duplicate `(project_key, ticket_key)` during migration:**
   - PostgreSQL executes the Goose migration inside a transaction. If `CREATE UNIQUE INDEX uq_repositories_project_slug` or `CREATE UNIQUE INDEX uq_tasks_project_ticket_key` encounters pre-existing duplicates, the migration rolls back cleanly with zero partial schema changes.
   - **Pre-migration runbook:** Run `AuditURLCollisions` before deployment; resolve any `duplicate_project_repo_slug`, `reserved_repo_slug`, `reserved_project_segment`, or `duplicate_project_ticket_key_ci` findings explicitly; re-run audit until `HasBlocking == false`; then apply migration.
2. **Rollback (`+goose Down`):**
   - Drops `uq_tasks_project_ticket_key` and restores the previous case-sensitive index.
   - Drops `spec_revisions`.
   - Drops `uq_repositories_project_slug`, `repositories_repo_slug_nonempty`, and `repositories.repo_slug`.
   - Because Wave 1 does not switch any browser URLs or remove any legacy endpoints, rolling back the binary and migration leaves all existing Web UI, API, CLI, and MCP paths intact.
3. **Unknown or conflicted write outcomes:**
   - All `UpsertSpecForRepo` and `ApproveSpecForRepo` revision writes happen inside the same database transaction as the `specs` row mutation. A failure inserting into `spec_revisions` rolls back the `specs` mutation so `specs.revision` and `spec_revisions` never diverge.

## 7. Security and Governance Boundaries

- **Fail-closed segment validation:** Path traversal (`..`, `/`, `\`), double-encoding (`%2f`), open-redirect vectors (`//host`), and reserved route shadowing are rejected before persistence or URL formatting.
- **Zero PII/secrets in audit reports and logs:** Collision audit findings contain only entity IDs, structural slugs, error codes, and remediation hints.
- **OpenViking AGPL-3.0 boundary:** Unchanged; `spec_revisions` stores snapshots in PostgreSQL 17 within `control-plane`, and agents never write to `viking://resources/`.
