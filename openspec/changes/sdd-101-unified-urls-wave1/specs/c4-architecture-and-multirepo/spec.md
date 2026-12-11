# Delta Specification: c4-architecture-and-multirepo

## ADDED Requirements

### Requirement: Zero-Collision Reserved Segment Registries and Slug Validation
The leaf package `internal/contracts` MUST define immutable reserved segment registries and strict validators for hierarchical project and repository URL segments so project and repository names can never shadow platform routes:
- **Level-1 reserved project segments (33 exact lowercase names):** `api`, `mcp`, `assets`, `inbox`, `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `team`, `ui`, `docs`, `schemas`, `downloads`, `health`, `projects`, `login`, `logout`, `static`, `search`, `settings`, `install.sh`, `install.ps1`, `openapi.json`, `openapi.yaml`.
- **Level-2 reserved repository segments (16 exact lowercase names):** `tasks`, `specs`, `adrs`, `architecture`, `proposals`, `pages`, `reviews`, `review`, `agents`, `leases`, `handoffs`, `events`, `timeline`, `search`, `settings`, `overview`.
- `ValidateProjectSegment` and `ValidateRepoSlug` MUST require lowercase ASCII slugs matching `^[a-z0-9][a-z0-9._-]{0,63}$`, MUST reject empty strings, uppercase characters, `/`, `\`, `..`, `%`, and whitespace, and MUST reject membership in the corresponding reserved segment registry with typed errors (`ErrReservedProjectSegment`, `ErrReservedRepoSegment`, wrapping `ErrInvalidURLSegment`).
- `DeriveRepoSlug` SHALL derive the default repository slug as the lowercased last path segment of `repo_id` after `/` without silently rewriting collisions.

#### Scenario: Valid project_id and repo_slug pass validation and derive default slug
- **GIVEN** a project identifier `payments-core` and a repository identifier `Acme/Billing.API`
- **WHEN** the system executes `ValidateProjectSegment("payments-core")`, `DeriveRepoSlug("Acme/Billing.API")`, and `ValidateRepoSlug` on the derived value
- **THEN** `ValidateProjectSegment` succeeds, `DeriveRepoSlug` returns `"billing.api"`, and `ValidateRepoSlug("billing.api")` succeeds.

#### Scenario: Reserved Level-1 project segment and Level-2 repo segment are rejected
- **GIVEN** candidate project segments `api`, `inbox`, `install.sh`, `openapi.json` and candidate repository slugs `tasks`, `specs`, `architecture`, `overview`
- **WHEN** the system executes `ValidateProjectSegment` on each candidate project segment and `ValidateRepoSlug` on each candidate repository slug
- **THEN** every Level-1 candidate fails with `ErrReservedProjectSegment` (matching `ErrInvalidURLSegment`), every Level-2 candidate fails with `ErrReservedRepoSegment` (matching `ErrInvalidURLSegment`), while `ValidateRepoSlug("api")` succeeds because `api` is reserved only at Level 1.

#### Scenario: Malformed segments with traversal, slashes, encoding, whitespace, or uppercase are rejected
- **GIVEN** candidate segments `foo..bar`, `org/repo`, `bad%2fname`, `has space`, `UpperCase`, `.leading-dot`, and a 65-character string
- **WHEN** the system executes `ValidateProjectSegment` and `ValidateRepoSlug` on each candidate
- **THEN** every candidate is rejected with `ErrInvalidURLSegment`.

### Requirement: Repository project_id and repo_slug Persistence, Uniqueness, and Lookup Queries
The PostgreSQL 17 schema (`repositories`), `sqlc` queries (`internal/store/queries/multirepo.sql`), `PGStore`, and `MemoryStore` MUST persist and return both `project_id` and `repo_slug` on `RepositoryRecord`:
- The `repositories` table MUST include `repo_slug TEXT NOT NULL CHECK (repo_slug <> '')` and enforce `UNIQUE (project_id, repo_slug)` via index `uq_repositories_project_slug`.
- `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote`, and `ListRepositories` MUST read and write both `project_id` and `repo_slug` using `sqlc`-generated `dbgen` queries in `multirepo_postgres.go`.
- `RepositoryRegistryStore` MUST expose `GetRepositoryByProjectSlug(ctx, projectID, repoSlug)` and `ListRepositoriesByProject(ctx, projectID)` with identical behavior in `PGStore` and `MemoryStore`.
- When `repo_slug` is omitted on `UpsertRepository`, the store MUST derive it via `DeriveRepoSlug(repo_id)` and validate both `project_id` and `repo_slug`.
- If a derived or explicit `repo_slug` collides with a Level-2 reserved segment or is already occupied by a different `repo_id` in the same `project_id`, `UpsertRepository` MUST NOT create a silent collision or auto-suffix; it MUST reject the write deterministically (`ErrReservedRepoSegment` / `ErrInvalidURLSegment` or `ErrConflict`).

#### Scenario: UpsertRepository persists project_id and derived repo_slug and supports project lookups
- **GIVEN** an empty repository registry in `PGStore` and `MemoryStore`
- **WHEN** the caller executes `UpsertRepository` with `repo_id = "org-a/ledger"`, `project_id = "payments"`, and empty `repo_slug`
- **THEN** the stored record returns `project_id == "payments"` and `repo_slug == "ledger"` across `UpsertRepository`, `GetRepository`, `ResolveRepositoryByRemote`, `ListRepositories`, `GetRepositoryByProjectSlug("payments", "ledger")`, and `ListRepositoriesByProject("payments")`.

#### Scenario: Duplicate repo_slug within same project fails deterministically while explicit override succeeds
- **GIVEN** repository `org-a/api` is already registered in `project_id = "payments"` with `repo_slug = "api"`
- **WHEN** the caller attempts to register `org-b/api` in `project_id = "payments"` without an explicit `repo_slug` (or with `repo_slug = "api"`)
- **THEN** `UpsertRepository` rejects the write with `ErrConflict` and leaves `org-a/api` unchanged
- **WHEN** the caller registers `org-b/api` in `project_id = "payments"` with explicit `repo_slug = "partner-api"`
- **THEN** registration succeeds and `GetRepositoryByProjectSlug("payments", "partner-api")` returns `org-b/api`.

#### Scenario: Derived repo_slug matching Level-2 reserved segment is rejected unless explicit slug is supplied
- **GIVEN** a repository with `repo_id = "org-a/tasks"` and `project_id = "payments"`
- **WHEN** the caller invokes `UpsertRepository` with empty `repo_slug`
- **THEN** `UpsertRepository` rejects the write with `ErrReservedRepoSegment`
- **WHEN** the caller retries with explicit `repo_slug = "tasks-svc"`
- **THEN** registration succeeds with `repo_slug == "tasks-svc"`.

#### Scenario: Same repo_slug is permitted across distinct projects
- **GIVEN** `org-a/api` is registered in `project_id = "proj-a"` with `repo_slug = "api"`
- **WHEN** `org-b/api` is registered in `project_id = "proj-b"` with `repo_slug = "api"`
- **THEN** both repositories are stored without conflict and `GetRepositoryByProjectSlug` resolves each within its own project.

### Requirement: Immutable spec_revisions Snapshots and specs Project/Repository Scoping
The PostgreSQL 17 schema, `sqlc` queries (`internal/store/queries/specs.sql`), `PGStore`, and `MemoryStore` MUST maintain immutable historical snapshots in `spec_revisions` and persist `project_id` and `repo_id` on `specs`:
- Table `spec_revisions` MUST store `(id, spec_id REFERENCES specs(id) ON DELETE CASCADE, revision BIGINT NOT NULL CHECK (revision >= 1), status TEXT NOT NULL, content_sha256 TEXT NOT NULL, material_version_id TEXT, body_markdown TEXT NOT NULL, approved_at TIMESTAMPTZ, approved_by TEXT, created_at TIMESTAMPTZ)` with `UNIQUE (spec_id, revision)`.
- Goose migration MUST idempotently backfill an initial `spec_revisions` snapshot for every pre-existing row in `specs`.
- `UpsertSpecForRepo` (on insert and on content/metadata update) and `ApproveSpecForRepo` MUST atomically record a new immutable `spec_revisions` row matching the updated `specs.revision` inside the same database transaction (and under lock in `MemoryStore`).
- `SpecRecord` and `queries/specs.sql` MUST read and write `project_id` and `repo_id` (derived from `repositories.project_id` when the repository is registered, else leading `repo_id` namespace, else `"default"`).
- `SpecProposalStore` MUST expose `GetSpecRevision(ctx, specID, revision)` and `ListSpecRevisions(ctx, specID)` returning exact frozen revision snapshots with identical parity in `PGStore` and `MemoryStore`.

#### Scenario: Spec create, update, and approve record immutable spec_revisions snapshots
- **GIVEN** a registered repository `acme/payments` in `project_id = "core"` and an active admin actor `admin-1`
- **WHEN** a specification `checkout` is created with body `"v1"` (revision 1), updated to `"v2"` (revision 2), approved by `admin-1` (revision 3), and later updated to `"v3"` (revision 4)
- **THEN** `ListSpecRevisions` returns revisions `4, 3, 2, 1` in descending order, `GetSpecRevision(specID, 1)` returns `"v1"` with status `draft`, `GetSpecRevision(specID, 3)` returns `"v2"` with status `approved`, `approved_by == "admin-1"`, and non-nil `approved_at`, and revision 3 remains unmodified after revision 4 is written.

#### Scenario: Specs persist and return project_id and repo_id from repository registry
- **GIVEN** repository `org-a/ledger` is registered with explicit `project_id = "finance"`
- **WHEN** `UpsertSpecForRepo` saves specification `ledger-api` for `repo_name = "org-a/ledger"`
- **THEN** `GetSpecByRepoSlug`, `ListSpecsByRepo`, and `ListAllSpecs` return `SpecRecord` with `RepoID == "org-a/ledger"` and `ProjectID == "finance"`.

#### Scenario: Migration backfills spec_revisions for pre-existing specs without losing data
- **GIVEN** a PostgreSQL 17 database containing a pre-existing approved `specs` row at `revision = 2` linked to a material version with body `"approved body"` before the Wave 1 migration runs
- **WHEN** Goose migration `20261211120000_sdd_101_unified_urls_wave1` is applied
- **THEN** `spec_revisions` contains a backfilled row for `(spec_id, revision = 2)` with `status == "approved"`, matching `content_sha256`, `material_version_id`, and `body_markdown == "approved body"`.

### Requirement: Task project_key Inheritance and Case-Insensitive ticket_key Uniqueness
`contracts.Task`, `CreateTask`, `SetTaskRepositories`, `LookupProjectTask`, `ResolveProjectTask`, and `GetTaskByProjectTicket` MUST maintain consistent project scoping and case-insensitive ticket uniqueness across `PGStore` and `MemoryStore`:
- `CreateTask` MUST populate `tasks.project_key` from explicit `CreateTaskInput.ProjectKey` (lowercased) or, when empty, from `CreateTaskInput.PrimaryRepoID -> repositories.project_id`, and MUST validate any non-empty `project_key` with `ValidateProjectSegment`.
- `SetTaskRepositories` MUST backfill `tasks.project_key` from the `primary` repository's `project_id` when the task's `project_key` is empty.
- Uniqueness index `uq_tasks_project_ticket_key` MUST enforce `UNIQUE (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`, and `MemoryStore` MUST enforce identical case-insensitive uniqueness.
- `TaskMailStore` MUST expose `GetTaskByProjectTicket(ctx, projectKey, ticketKey)` performing case-insensitive resolution on both `project_key` and `ticket_key`.

#### Scenario: CreateTask inherits project_key from explicit input or primary repository
- **GIVEN** repository `acme/ledger` is registered with `project_id = "finance"`
- **WHEN** a task is created with `PrimaryRepoID = "acme/ledger"` and empty `ProjectKey`, and another task is created with explicit `ProjectKey = "Payments"`
- **THEN** the first task is stored with `ProjectKey == "finance"`, the second task is stored with `ProjectKey == "payments"`, and `GetTask` and `ListTasks` return the populated `ProjectKey`.

#### Scenario: Case-insensitive ticket_key collision within same project_key is rejected
- **GIVEN** a task already exists with `project_key = "finance"` and `ticket_key = "SDD-101"`
- **WHEN** a caller invokes `CreateTask` with `project_key = "finance"` and `ticket_key = "sdd-101"`
- **THEN** both `PGStore` and `MemoryStore` reject the creation with `ErrConflict` and no duplicate task row is created.

#### Scenario: Identical ticket_key is permitted in different projects and resolvable case-insensitively
- **GIVEN** task T1 exists in `project_key = "proj-a"` with `ticket_key = "SDD-101"`
- **WHEN** task T2 is created in `project_key = "proj-b"` with `ticket_key = "SDD-101"`, and callers invoke `GetTaskByProjectTicket("PROJ-A", "sdd-101")` and `GetTaskByProjectTicket("proj-b", "SDD-101")`
- **THEN** task T2 creation succeeds and `GetTaskByProjectTicket` returns T1 for `proj-a` and T2 for `proj-b`.

### Requirement: Pre-Migration URL Collision Audit Across repositories, tasks, specs, and adrs
The system MUST provide a deterministic, PII-free pre-migration collision audit (`contracts.AuditURLCollisions` and `Repository.AuditURLCollisions(ctx)`) inspecting `repositories`, `tasks`, `specs`, and `adrs` before route cutover:
- The audit MUST detect and report: Level-1 reserved or invalid `project_id`/`project_key`, Level-2 reserved or invalid `repo_slug`, duplicate `(project_id, repo_slug)` across distinct `repo_id`s, case-insensitive duplicate `(LOWER(project_key), LOWER(ticket_key))`, invalid spec `slug` values, missing task `project_key` on repo-bound tasks, and orphan repository references in repo-scoped `specs` or service-scoped `adrs`.
- Findings MUST be deterministically sorted and MUST NOT include raw PII, credentials, or document body content.

#### Scenario: Pre-migration collision audit reports all blocking collisions across repositories, tasks, specs, and adrs
- **GIVEN** a dataset containing a repository with `project_id = "inbox"`, two repositories `org-a/api` and `org-b/api` sharing `(project_id = "pay", repo_slug = "api")`, a repository `org-c/tasks` colliding with a Level-2 reserved segment, two tasks in `pay` with `ticket_key = "SDD-1"` and `"sdd-1"`, a spec with `slug = "bad..slug"`, and a service ADR referencing an unregistered repository
- **WHEN** `AuditURLCollisions` runs on the dataset
- **THEN** `report.HasBlocking` is `true`, `report.Findings` includes deterministic structured findings for every collision code (`reserved_project_segment`, `duplicate_project_repo_slug`, `reserved_repo_slug`, `duplicate_project_ticket_key_ci`, `invalid_spec_slug`, `orphan_repo_reference`), and no finding contains document body text or credentials.

#### Scenario: Clean dataset passes pre-migration collision audit with zero blocking findings
- **GIVEN** a dataset where all repositories, tasks, specs, and ADRs have valid non-reserved project and repository segments, unique `(project_id, repo_slug)`, unique case-insensitive `(project_key, ticket_key)`, valid spec slugs, and valid repository references
- **WHEN** `AuditURLCollisions` runs on the dataset
- **THEN** `report.HasBlocking` is `false` and `report.Findings` is empty.
