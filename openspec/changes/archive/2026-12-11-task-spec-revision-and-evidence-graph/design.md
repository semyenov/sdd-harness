# Design: Task-Spec Revision Links and Evidence Graph (`a96229cf` / `SDD-99`)

## Architecture

This change introduces first-class task-to-specification revision links, task-linked admissions, revision-scoped scenario verification evidence, and bidirectional traceability projections inside the existing C3 components (`contracts`, `store`, `service`, `api`) of `openspec/architecture.yaml`.

### C3 Boundary & Stack Compliance

- **`contracts` (`internal/contracts/contracts.go`):** Leaf package. Adds optional `TaskID string` (`json:"task_id,omitempty"`) to `contracts.Admission`. No new dependencies.
- **`store` (`internal/store/`):** Allowed imports: `contracts` (+ stdlib / pgx / uuid). Owns PostgreSQL 17 migration, `schema.sql` catalog, `TaskSpecLinkStore` interface (composed into `Repository` in `internal/store/interface.go`), `PGStore` SQL implementation, and `MemoryStore` parity inside existing `internal/store/memory.go` (respecting `maxMemoryStoreProdFiles = 12` in `memory_store_guard_test.go`).
- **`service` (`internal/service/task_traceability_service.go`):** Allowed imports: `contracts`, `security`, `store` (+ stdlib). MUST NOT import `internal/openspec` (preserves C3 fitness rule in `openspec/architecture.yaml`). Consumes the same machine-readable scenario evidence fields (`scenario_id`, `evidence_hash`, `spec_sha256`) used by `tasks.json` via plain domain DTOs.
- **`api` (`internal/api/routes_task_traceability.go`, `tasks.go`, `decision_actions.go`):** Allowed imports include `contracts`, `security`, `service`, `store`. Registers all new Huma v2 OpenAPI 3.1 endpoints inside `registerTaskRoutes` (`internal/api/tasks.go`) so `internal/api/server.go` remains untouched.
- **OpenViking AGPL-3.0 boundary:** Unchanged. Draft specifications and traceability data are persisted in PostgreSQL 17; no agent writes directly to `viking://resources/`, and OpenViking continues to be accessed only over HTTP/MCP through the `control-plane` governance layer.

### 1. Data Model & PostgreSQL 17 Migration

#### Migration `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql`

```sql
-- +goose Up
CREATE TABLE IF NOT EXISTS task_spec_links (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id          UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    spec_id          TEXT        NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    spec_revision    INT         NOT NULL DEFAULT 0,
    spec_sha256      TEXT        NOT NULL DEFAULT '',
    requirement_refs JSONB       NOT NULL DEFAULT '[]'::jsonb,
    scenario_ids     JSONB       NOT NULL DEFAULT '[]'::jsonb,
    link_role        TEXT        NOT NULL DEFAULT 'implements'
                     CHECK (link_role IN ('implements', 'verifies', 'documents', 'refines')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (task_id, spec_id)
);

CREATE INDEX IF NOT EXISTS idx_task_spec_links_task_id
    ON task_spec_links (task_id);

CREATE INDEX IF NOT EXISTS idx_task_spec_links_spec_id
    ON task_spec_links (spec_id);

ALTER TABLE admissions
    ADD COLUMN IF NOT EXISTS task_id UUID REFERENCES tasks(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_admissions_task_id
    ON admissions (task_id)
    WHERE task_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_admissions_task_id;
ALTER TABLE admissions DROP COLUMN IF EXISTS task_id;
DROP INDEX IF EXISTS idx_task_spec_links_spec_id;
DROP INDEX IF EXISTS idx_task_spec_links_task_id;
DROP TABLE IF EXISTS task_spec_links;
```

**Schema type note:** In `00001_initial.sql`, `specs.id` is `TEXT PRIMARY KEY` (consistent with `tasks.spec_id TEXT REFERENCES specs(id)`, `proposals.spec_id TEXT REFERENCES specs(id)`, and `admissions.spec_id TEXT REFERENCES specs(id)`). Therefore `task_spec_links.spec_id` MUST be `TEXT` so PostgreSQL 17 enforces the foreign key without a type mismatch error.

#### Synchronization of `internal/store/schema/schema.sql`

Update `schema.sql` so it reflects all applied migrations and satisfies `TestSchemaSQLMatchesMigrationsCatalog`:
- `tasks`: add `source_proposal_id TEXT REFERENCES proposals(id) ON DELETE SET NULL` and `CREATE UNIQUE INDEX uq_tasks_source_proposal_id ON tasks (source_proposal_id) WHERE source_proposal_id IS NOT NULL;` (from `20261210010000`).
- `sources`, `materials`, `specs`: add `project_id TEXT NOT NULL DEFAULT 'default'`, `repo_id TEXT NOT NULL DEFAULT ''`, `trust_level TEXT NOT NULL DEFAULT ... CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))`, plus their composite indexes (`idx_sources_project_repo`, `idx_materials_project_repo`, `idx_materials_project_trust`, `idx_specs_project_repo`, `idx_specs_project_trust`) (from `20261210070000`).
- `adrs`: add `valid_from TIMESTAMPTZ`, `valid_until TIMESTAMPTZ`, `superseded_by UUID REFERENCES adrs(id) ON DELETE SET NULL`, plus `idx_adrs_valid_window` and `idx_adrs_superseded_by` (from `20261210090000`).
- `admissions`: add `task_id UUID REFERENCES tasks(id) ON DELETE SET NULL` and `idx_admissions_task_id`.
- `task_spec_links`: add full `CREATE TABLE` definition and indexes `idx_task_spec_links_task_id`, `idx_task_spec_links_spec_id`.

### 2. Store Contracts & Scenario Evidence Storage (`internal/store/`)

Define `TaskSpecLinkStore` in `internal/store/task_spec_links.go` and embed it into `Repository` in `internal/store/interface.go` (with compile-time checks for `*PGStore` and `*MemoryStore`):

- `TaskSpecLink`:
  - `ID string` (`json:"id"`)
  - `TaskID string` (`json:"task_id"`)
  - `SpecID string` (`json:"spec_id"`)
  - `SpecRevision int` (`json:"spec_revision"`)
  - `SpecSHA256 string` (`json:"spec_sha256"`)
  - `RequirementRefs []string` (`json:"requirement_refs"`)
  - `ScenarioIDs []string` (`json:"scenario_ids"`)
  - `LinkRole string` (`json:"link_role"`) -- normalized to one of `implements` (default), `verifies`, `documents`, `refines`
  - `CreatedAt`, `UpdatedAt time.Time`
- `ScenarioEvidenceEntry`:
  - `SpecID string` (`json:"spec_id"`)
  - `SpecRevision int` (`json:"spec_revision"`)
  - `SpecSHA256 string` (`json:"spec_sha256"`)
  - `ScenarioID string` (`json:"scenario_id"`)
  - `RequirementRef string` (`json:"requirement_ref,omitempty"`)
  - `Status string` (`json:"status"`) -- `passing` | `failing` | `pending`
  - `EvidenceHash string` (`json:"evidence_hash"`)
  - `CommitSHA string` (`json:"commit_sha,omitempty"`)
  - `AdmissionID string` (`json:"admission_id,omitempty"`)
  - `ActorID string` (`json:"actor_id,omitempty"`)
  - `VerifiedAt time.Time` (`json:"verified_at"`)
- `ScenarioEvidenceRecord`:
  - `TaskID string`, `SpecID string`, `ScenarioID string`, `RequirementRef string`
  - `History []ScenarioEvidenceEntry` (append-only / revision-keyed history persisted in `task_assignments.coverage_json`)
- Methods on `TaskSpecLinkStore`:
  - `UpsertTaskSpecLink(ctx, link TaskSpecLink) (*TaskSpecLink, error)` -- `INSERT ... ON CONFLICT (task_id, spec_id) DO UPDATE`, returns `ErrNotFound` on FK `23503` (missing task or spec).
  - `DeleteTaskSpecLink(ctx, taskID, specID string) (bool, error)`
  - `ListTaskSpecLinks(ctx, taskID string) ([]TaskSpecLink, error)` -- deterministic order (`created_at ASC, spec_id ASC`).
  - `ListSpecTaskLinks(ctx, specID string) ([]TaskSpecLink, error)` -- deterministic order (`created_at ASC, task_id ASC`).
  - `ListTaskAdmissions(ctx, taskID string, limit int) ([]contracts.Admission, error)` -- queries `admissions WHERE task_id = $1 ORDER BY created_at DESC LIMIT $2` (clamping limit to `1..200`, default `50`).
  - `RecordTaskScenarioEvidence(ctx, taskID string, entry ScenarioEvidenceEntry) (*ScenarioEvidenceRecord, error)` -- reuses `task_assignments(task_id, requirement_ref, coverage_json)` with key `scenario_evidence:<spec_id>:<scenario_id>` so it never collides with workflow requirement keys; reads existing `coverage_json`, appends/updates the revision-scoped entry for `(spec_revision, spec_sha256)` while retaining all prior revisions in `history`, and upserts `task_assignments` atomically in a transaction (`SELECT ... FOR UPDATE` on `tasks`).
  - `ListTaskScenarioEvidence(ctx, taskID string) ([]ScenarioEvidenceRecord, error)` -- reads `task_assignments` rows with `requirement_ref LIKE 'scenario_evidence:%'` for `task_id`.
  - `ListSpecScenarioEvidence(ctx, specID string) ([]ScenarioEvidenceRecord, error)` -- reads `task_assignments` rows with `requirement_ref LIKE 'scenario_evidence:' || $1 || ':%'` across all tasks linked to `specID`.
- Update `PGStore.RecordAdmission` and `PGStore.ListAdmissions` (`internal/store/postgres.go`) and `MemoryStore` (`internal/store/memory.go`) to persist and scan nullable `admissions.task_id` (`*uuid.UUID` in PG, `string` in Go `contracts.Admission.TaskID`). If `adm.TaskID` is non-empty and not a valid UUID or references a missing task, return `ErrNotFound` / validation error fail-closed.

### 3. Domain Service (`internal/service/task_traceability_service.go`)

`TaskTraceabilityService` depends on a narrow `TaskTraceabilityStore` interface (subset of `store.Repository`) plus `*security.Scanner` and optional `AuditEventWriter`.

#### A. Mandatory Spec Link & Idempotent Draft Spec on Task Creation

1. **Explicit `spec_id` or `(repo_name, spec_slug)` provided:**
   - Look up the specification (by ID across `ListAllSpecs`, or by `GetSpecByRepoSlug(repoName, specSlug)`). If not found, fail closed with `store.ErrNotFound` (`404`).
   - Bind `task_id` to `spec.ID` via `UpsertTaskSpecLink` capturing `spec_revision = int(spec.Revision)`, `spec_sha256 = spec.CurrentSHA256`, normalized `requirement_refs`, `scenario_ids`, and `link_role` (default `"implements"`).
2. **No `spec_id` provided (new capability / ad-hoc task / proposal without spec):**
   - Require `scanner != nil` (fail closed with `ErrScannerUnavailable`).
   - Run `scanner.SanitizeForIngestion` on title, goal, and expected outcome; if any secret finding is present, fail closed with `ErrSecretDetected` (`422`) and write a redacted `decision="deny"` audit event.
   - Build a meaningful draft Markdown document with deterministic sections:
     - `# Draft Specification: <sanitized title>`
     - `## Goal` (from explicit `goal` or task title/description)
     - `## Expected Outcome` (from explicit `expected_outcome`, task description, or structured summary)
   - Derive a deterministic `slug` scoped to `repo_name`:
     - When created from an approved proposal (`source_proposal_id != ""`): `draft-proposal-<short_proposal_id>` so repeated approval of the same proposal ALWAYS maps to the exact same draft spec (`UpsertSpecForRepo`) and the exact same task (`source_proposal_id` uniqueness) without creating duplicates.
     - When created with an explicit `idempotency_key`: `draft-task-<sha256_prefix(repo_name + ":" + idempotency_key)>`.
     - Otherwise: `draft-<slugified_title>-<short_digest>` (bounded to safe ASCII kebab-case `<= 96` chars).
   - Persist the draft Markdown as a `ZoneTeam` material (`ExternalKey: "draft:spec:" + repoName + ":" + slug`, `VikingURI: "viking://resources/team/draft-specs/..."`) and upsert `SpecRecord` (`status = draft`) via `UpsertSpecForRepo`, returning the `SpecRecord` BEFORE `CreateTask` runs so `tasks.spec_id` is populated on insert with `revision = 1`, followed immediately by `UpsertTaskSpecLink`.

#### B. Revision-Pinned Scenario Evidence & Non-Transferability

- `RecordScenarioEvidence(ctx, actor, in)`:
  - Enforces RBAC (`viewer` -> `ErrForbidden`), requires `scanner != nil`, scans `note` and `requirement_ref` fail-closed.
  - Validates `scenario_id != ""`, `evidence_hash != ""` (lowercase hex or structured digest), `status` in `{"passing", "failing", "pending"}`, and verifies the task exists.
  - Resolves target `spec_id` (from request or primary `task_spec_link` / `task.SpecID`). If `spec_revision` or `spec_sha256` are omitted, defaults from the linked spec's pinned values (or current spec values); if provided, stores the exact supplied `(spec_revision, spec_sha256)`.
  - Persists via `RecordTaskScenarioEvidence` into `task_assignments.coverage_json`, keeping all prior `(spec_revision, spec_sha256)` entries intact in `history`.
  - Records a redacted audit event (`hook_event="scenario_evidence.recorded"`, no raw PII/secrets).
- **Status evaluation rule for any scenario against current spec `(curRev, curSHA)`:**
  - Filter `history` for entries matching the current spec revision:
    - Match condition: when `curSHA != ""`, entry matches current revision if and only if `entry.SpecSHA256 == curSHA && (entry.SpecRevision == 0 || curRev == 0 || entry.SpecRevision == curRev)`. When `curSHA == ""`, match on `entry.SpecRevision == curRev`.
  - If at least one matching entry exists: `current_status` is the latest matching entry's `status` (`passing` | `failing` | `pending`), and `current_evidence` points to that entry.
  - Else if `len(history) > 0` (evidence exists only for older revisions / different `spec_sha256`): `current_status = "stale"`, `current_evidence = nil`, and all previous entries remain visible in `historical_evidence`.
  - Else (`len(history) == 0`): `current_status = "unverified"`, `current_evidence = nil`.

#### C. Legacy Tasks Without Verified Links

- When `ListTaskSpecLinks(taskID)` is empty:
  - If legacy `task.SpecID != ""` resolves to an existing `SpecRecord`, synthesize a non-persisted view or treat as linked only when verified; wait -- per `a96229cf`, if a legacy task has NO `task_spec_links` and empty/broken `task.SpecID`, set `missing_spec_link: true`. (If legacy `task.SpecID != ""` points to a real spec created before this migration, expose that link with `legacy_spec_id: true` and `missing_spec_link: false` so already-linked tasks are not falsely flagged, while tasks with empty/missing `spec_id` report `missing_spec_link: true`.)
  - When `missing_spec_link == true`, scan `ListAllSpecs` and rank up to 5 title/slug token-overlap candidates (`score > 0`) as `suggestions: []SpecLinkSuggestion` (`spec_id`, `repo_name`, `slug`, `title`, `match_reason: "title_suggestion"`).
  - **Strict invariant:** `GetTaskSpecLinks` and `GetTaskTraceability` are strictly read-only and NEVER write `task_spec_links` or mutate `tasks.spec_id` from suggestions.

#### D. Bidirectional Traceability Projections

1. **`GetTaskTraceability(ctx, taskID)`:**
   - Returns:
     - `task`: summary (`id`, `ticket_key`, `title`, `status`, `phase`, `spec_id`, `source_proposal_id`)
     - `missing_spec_link`: `bool`
     - `suggestions`: `[]SpecLinkSuggestion` (non-empty only when `missing_spec_link == true`)
     - `spec_links`: `[]TaskSpecLinkProjection` -- each containing `link` (`TaskSpecLink`), `spec` (`id`, `repo_name`, `slug`, `title`, `status`, `current_revision`, `current_sha256`), `revision_drifted: bool` (`link.SpecSHA256 != spec.CurrentSHA256 || int64(link.SpecRevision) != spec.Revision`), and `scenarios: []ScenarioTraceStatus` (union of `link.ScenarioIDs` and recorded evidence scenarios, each with `current_status`, `current_evidence`, and `historical_evidence`).
     - `admissions`: merged deduplicated list of `ListTaskAdmissions(taskID)` plus spec-level admissions matching linked specs when no direct `task_id` admission exists (marked with `direct_task_link: bool`), exposing `commit_sha`, `branch_name`, `repo_name`, `checks_passed`, `spec_sha256`.
2. **`GetSpecTraceability(ctx, repoName, slug)`:**
   - Resolves the exact spec for `(repoName, slug)`:
     - When `repoName != ""`: calls `GetSpecByRepoSlug(repoName, slug)`.
     - When `repoName == ""`: calls `GetSpecBySlug(slug)`; if not found and exactly one repo-scoped spec has that `slug`, resolves it; if multiple repos share that `slug`, returns `409 Conflict` / `ErrAmbiguousSpec` instructing caller to pass `?repo=<repo_name>` (preventing cross-repo misrouting).
   - Loads `ListSpecTaskLinks(spec.ID)`, hydrates each task via `GetTask`, loads `ListSpecScenarioEvidence(spec.ID)` and `ListAdmissionsBySpec(spec.ID, 100)`.
   - Returns:
     - `spec`: current metadata (`id`, `repo_name`, `slug`, `title`, `status`, `revision`, `current_sha256`, `approved_sha256`)
     - `tasks`: all linked tasks with their pinned `(spec_revision, spec_sha256)`, `revision_drifted`, `requirement_refs`, `scenario_ids`, `link_role`, and task-linked commits/admissions
     - `requirements`: reverse mapping `requirement_ref -> linked task IDs & scenario statuses`
     - `scenarios`: reverse mapping per `scenario_id` with `current_status` (`passing` | `failing` | `stale` | `unverified`), `verified_on_current_revision: bool`, `linked_task_ids`, `current_evidence`, `historical_evidence` (from older revisions), and `commits`
     - `unverified_scenarios`: list of scenario IDs whose `current_status` is `unverified` or `stale`
     - `admissions`: spec admissions with `task_id` and `commit_sha`

### 4. Wire / HTTP API Contracts (`internal/api/routes_task_traceability.go`)

All routes are registered from `registerTaskRoutes` (`internal/api/tasks.go`) under existing auth middleware:

| Method & Path | Role | Request / Query | Response / Errors |
| --- | --- | --- | --- |
| `GET /api/v1/tasks/{id}/spec-links` | `viewer`, `member`, `admin` | path `id` (UUID) | `200`: `{task_id, missing_spec_link, links, suggestions}`; `404` task not found |
| `POST /api/v1/tasks/{id}/spec-links` | `member`, `admin` | path `id` (UUID); JSON `{spec_id?, spec_slug?, repo_name?, spec_revision?, spec_sha256?, requirement_refs?, scenario_ids?, link_role?}` | `200`: `TaskSpecLink`; `403` viewer; `404` task/spec missing; `422` invalid/secret input; `503` scanner unavailable |
| `DELETE /api/v1/tasks/{id}/spec-links/{spec_id}` | `member`, `admin` | path `id` (UUID), `spec_id` | `200`: `{deleted: bool}`; `403` viewer; `404` link/task not found |
| `POST /api/v1/tasks/{id}/scenario-evidence` | `member`, `admin` | path `id` (UUID); JSON `{spec_id?, scenario_id, requirement_ref?, status, evidence_hash, spec_revision?, spec_sha256?, commit_sha?, admission_id?, note?}` | `200`: `ScenarioEvidenceRecord`; `403` viewer; `404` task/spec missing; `422` invalid/secret input; `503` scanner unavailable |
| `GET /api/v1/tasks/{id}/traceability` | `viewer`, `member`, `admin` | path `id` (UUID) | `200`: `TaskTraceabilityResponse`; `404` task not found |
| `GET /api/v1/specs/{slug}/traceability` | `viewer`, `member`, `admin` | path `slug`, query `repo?` | `200`: `SpecTraceabilityResponse`; `404` spec not found; `409` ambiguous slug across repos when `repo` omitted |

### 5. Error & Failure Semantics

- **Fail-closed secret scanning:** Any secret detected in draft spec goal/outcome, `requirement_refs`, `scenario_ids`, or evidence `note` aborts the operation with `422 Unprocessable Entity` and logs only redacted audit metadata (`RuleID`, `actor_id`, `task_id` -- never raw text).
- **Idempotency on retry:**
  - `approveProposalCore`: if the proposal is already `approved` with matching `expected_sha256` (or `source_proposal_id` already has a task), returns the existing task and existing draft spec link without creating a second task or spec.
  - `POST /api/v1/tasks` with `idempotency_key` (or repeated `POST /api/v1/tasks/{id}/spec-links` for the same `(task_id, spec_id)`): upserts idempotently without duplicate rows.
- **Ambiguous multirepo slug:** `GET /api/v1/specs/{slug}/traceability` without `?repo=` when multiple repositories define the same `slug` returns `409 Conflict` instead of silently picking an arbitrary repository.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql` | Goose Up/Down migration for `task_spec_links` table, indexes, and nullable `admissions.task_id` + partial index |
| `internal/store/schema/schema.sql` | Sync catalog with applied migrations (`tasks.source_proposal_id`, `sources`/`materials`/`specs` scoping, `adrs` bitemporal) plus `task_spec_links` and `admissions.task_id` |
| `internal/contracts/contracts.go` | Add optional `TaskID` (`json:"task_id,omitempty"`) to `contracts.Admission` |
| `internal/store/interface.go` | Embed `TaskSpecLinkStore` in `Repository` with compile-time checks for `*PGStore` and `*MemoryStore` |
| `internal/store/task_spec_links.go` | Domain types (`TaskSpecLink`, `ScenarioEvidenceEntry`, `ScenarioEvidenceRecord`), `TaskSpecLinkStore` interface, validation/normalization helpers |
| `internal/store/task_spec_links_postgres.go` | PostgreSQL 17 implementation of `UpsertTaskSpecLink`, `DeleteTaskSpecLink`, `ListTaskSpecLinks`, `ListSpecTaskLinks`, `ListTaskAdmissions`, `RecordTaskScenarioEvidence`, `ListTaskScenarioEvidence`, `ListSpecScenarioEvidence` |
| `internal/store/postgres.go` | Persist and read nullable `admissions.task_id` in `RecordAdmission` and `ListAdmissions` |
| `internal/store/memory.go` | `MemoryStore` parity for `TaskSpecLinkStore` and `Admission.TaskID` (no new `*_memory.go` file, satisfying `TestMemoryStoreGuardrail`) |
| `internal/store/task_spec_links_pg_test.go` | Isolated PG17 integration tests via `openIsolatedPostgresStore(t)` covering `task_spec_links` CRUD/UNIQUE/FK cascade, `admissions.task_id`, `task_assignments` evidence history, and `schema.sql` catalog sync |
| `internal/service/task_traceability_service.go` | Core domain logic: creation invariant (bind existing or atomic idempotent draft spec), scenario evidence recording & revision non-transferability, legacy gap + title suggestions, forward & reverse traceability projections |
| `internal/service/task_traceability_service_test.go` | Hermetic unit tests covering all service invariants, revision drift/staleness, idempotent proposal/task draft creation, multirepo slug disambiguation, legacy suggestions, and fail-closed secret scanning |
| `internal/api/routes_task_traceability.go` | Huma v2 route registration and handlers for `/api/v1/tasks/{id}/spec-links`, `/api/v1/tasks/{id}/scenario-evidence`, `/api/v1/tasks/{id}/traceability`, `/api/v1/specs/{slug}/traceability` |
| `internal/api/tasks.go` | Call `registerTaskTraceabilityRoutes` from `registerTaskRoutes`, enforce spec binding / draft spec on `POST /api/v1/tasks`, include `ListTaskAdmissions` in `GET /api/v1/tasks/{id}` |
| `internal/api/decision_actions.go` | Wire idempotent `(task, draft spec, task_spec_link)` creation into `approveProposalCore` |
| `internal/api/routes_task_traceability_test.go` | End-to-end HTTP API tests covering RBAC, full `a96229cf` two-repo slug acceptance walkthrough, revision non-transferability, legacy manual linking, and idempotent proposal approval |

## Verification Strategy

1. **PostgreSQL 17 Store Integration (`internal/store/task_spec_links_pg_test.go`):**
   - Uses `openIsolatedPostgresStore(t)` (zero `NewMemoryStore()` calls in `internal/store/*_test.go`, keeping `TestMemoryStoreGuardrail` green).
   - Verifies:
     - Goose migration applies cleanly and `TestSchemaSQLMatchesMigrationsCatalog` / `TestPGStoreWave1SchemaIntegrity` pass with `task_spec_links` and synced columns.
     - `UpsertTaskSpecLink` creates and updates `(task_id, spec_id)` idempotently (`UNIQUE (task_id, spec_id)`), rejects missing `task_id` or `spec_id` with `ErrNotFound` (`23503`), and cascades on task/spec deletion.
     - `ListTaskSpecLinks` and `ListSpecTaskLinks` return deterministic multi-spec / multi-task projections.
     - `RecordAdmission` with `TaskID` persists `admissions.task_id`, `ListTaskAdmissions` returns only matching task admissions, and deleting the task sets `admissions.task_id` to `NULL` (`ON DELETE SET NULL`).
     - `RecordTaskScenarioEvidence`, `ListTaskScenarioEvidence`, and `ListSpecScenarioEvidence` store multiple revisions in `task_assignments.coverage_json` without overwriting prior `(spec_revision, spec_sha256)` history.
2. **Service Unit Tests (`internal/service/task_traceability_service_test.go`):**
   - Hermetic (`t.TempDir()` / in-memory fake or narrow stub, zero host `~/.ctx` access).
   - Covers every scenario: bind existing spec, atomic idempotent draft spec creation, repeated proposal approval without duplicates, scenario verification passing on current revision, revision bump turning old passing check into `stale` while preserving history, legacy task `missing_spec_link: true` + non-binding `suggestions`, multirepo same-slug disambiguation, and fail-closed secret blocking.
3. **REST API Integration Tests (`internal/api/routes_task_traceability_test.go`):**
   - Covers all 6 new Huma v2 endpoints, OpenAPI schema registration, RBAC (`viewer` 403 on writes, 200 on reads), `POST /api/v1/tasks` creation invariant, `POST /api/v1/proposals/{id}/approve` idempotent `(task, draft spec)` pair, and the complete end-to-end acceptance scenario from `a96229cf` (two repos with identical slug -> link task to scenario -> record evidence & admission -> navigate forward from task and backward from spec -> publish new spec revision -> verify old check stays in history and current revision is `stale`).
4. **Full Repository Gate Commands:**
   - Disposable PostgreSQL 17 container (`docker run --rm -d ... postgres:17`):
     `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (remove container after verification).
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
   - `ctx agent arch check --dir .` (verifies `internal/service` does not violate C3 `allowed_imports`).

## Spec Change Log

## Review Triage Log

- 2026-12-11. Self-review (Blind Hunter & Edge Case Hunter audit of full diff). `intent_gap=0`, `bad_spec=0`, `patch=3` (1 medium: added fail-closed secret scanning for `requirement_refs`/`scenario_ids` in `TaskTraceabilityService.BindTaskToSpecInternal`; 1 medium: reused proposal `PublishedMaterialID` as `SourceMaterialID` in `approveProposalCore` so draft spec creation never duplicates active `ZoneTeam` materials; 1 low: renamed `service.TaskSummary`/`SpecSummary` to `TraceabilityTaskSummary`/`TraceabilitySpecSummary` to avoid Huma v2 OpenAPI schema name collision with `openviking.TaskSummary` and regenerated `api/openapi.json` + `internal/hubclient/client_gen.go`), `defer=0`, `reject=0`. Verified `golangci-lint run --new-from-rev=HEAD` reports `0 issues` (including `modernize`, `nilerr`, `perfsprint`, `gosec`), `ctx agent arch check --dir .` reports `violations=0`, `go test -race` passes across `contracts`/`store`/`service`/`api`, and disposable PostgreSQL 17 integration tests (`TestTaskSpecLinksAndAdmissionsPostgres`, `TestPGStoreWave1SchemaIntegrity`, `TestSchemaSQLMatchesMigrationsCatalog`, `TestMemoryStoreGuardrail`) pass cleanly.
