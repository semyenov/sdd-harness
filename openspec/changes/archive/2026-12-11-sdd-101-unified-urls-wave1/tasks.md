# Tasks: SDD-101 Unified CTX Hub URLs -- Wave 1

All tests MUST be hermetic (`t.TempDir()`, `CTX_HOME`/`HOME` isolation) and MUST NOT read or mutate host `~/.ctx` or active `.worktrees/`.

## Vertical Slices

### Slice 1: Reserved Segment Registries, Slug Validation, and Canonical URL Builder (`internal/contracts`)
- [x] Create `internal/contracts/weburl.go` (stdlib-only, directly in package `contracts` so `openspec/architecture.yaml` requires zero edits):
  - Level-1 reserved project segment registry (33 exact entries) + `IsReservedProjectSegment` / `ReservedProjectSegments`.
  - Level-2 reserved repository segment registry (16 exact entries) + `IsReservedRepoSegment` / `ReservedRepoSegments`.
  - `ValidateProjectSegment`, `ValidateRepoSlug`, `DeriveRepoSlug`, typed sentinel errors (`ErrInvalidURLSegment`, `ErrReservedProjectSegment`, `ErrReservedRepoSegment`, `ErrInvalidURLIdentifier`).
  - Full canonical URL builder functions covering global, project-scoped, repository-scoped, global spec/revision, and polymorphic `URLSpec` / `URLSpecRevision` / `URLADR` dispatchers.
- [x] Add comprehensive unit tests in `internal/contracts/weburl_test.go` covering all 33 Level-1 segments, all 16 Level-2 segments, regex edge cases, `..`/`/`/`%`/uppercase/whitespace rejection, every route in the canonical ownership matrix, and revision `<= 0` rejection.
- [x] Verify: `go test -race -v ./internal/contracts` and `ctx agent arch check --dir .`.

### Slice 2: Pre-Migration URL Collision Audit (`internal/contracts` + `internal/store`)
- [x] Create `internal/contracts/url_audit.go` implementing pure `AuditURLCollisions(URLAuditInput) URLAuditReport` across `repositories`, `tasks`, `specs`, and `adrs` with deterministic sorting and zero PII.
- [x] Add unit tests in `internal/contracts/url_audit_test.go` covering clean datasets, reserved project/repo collisions, duplicate `(project_id, repo_slug)`, case-insensitive duplicate `(project_key, ticket_key)`, invalid spec slugs, and orphan repo references.
- [x] Expose `AuditURLCollisions(ctx)` on `Repository`, `PGStore`, and `MemoryStore` (collecting structural fields from `repositories`, `tasks`, `specs`, `adrs` and delegating to `contracts.AuditURLCollisions`).
- [x] Verify: `go test -race ./internal/contracts ./internal/store`.

### Slice 3: PostgreSQL 17 Migration, `schema.sql`, and `sqlc` Code Generation
- [x] Create `internal/store/migrations/20261211120000_sdd_101_unified_urls_wave1.sql` (`+goose Up` and `+goose Down`):
  - `repositories.repo_slug` + backfill + `CHECK (repo_slug <> '')` + `UNIQUE (project_id, repo_slug)`.
  - `spec_revisions` table + `UNIQUE (spec_id, revision)` + `idx_spec_revisions_spec_rev` + backfill from existing `specs`.
  - `tasks.project_key` normalization + backfill from primary `task_repositories` + case-insensitive `uq_tasks_project_ticket_key ON tasks (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> ''`.
- [x] Synchronize `internal/store/schema/schema.sql` with migration `20261210070000` (`specs.project_id`, `specs.repo_id`, `specs.trust_level`) and `20261211120000` (`repositories.repo_slug`, `spec_revisions`, case-insensitive `uq_tasks_project_ticket_key`).
- [x] Update `internal/store/queries/multirepo.sql` and `internal/store/queries/specs.sql`, then run `sqlc generate` to update `internal/store/dbgen/`.
- [x] Verify `TestSQLCAdoptionRemainingTablesFitness` still passes (`multirepo_postgres.go` remains 100% `dbgen`).

### Slice 4: Repository `project_id` and `repo_slug` Persistence, Uniqueness, and Lookups
- [x] Add `RepoSlug` to `store.RepositoryRecord`; add `GetRepositoryByProjectSlug` and `ListRepositoriesByProject` to `RepositoryRegistryStore`.
- [x] Update `internal/store/multirepo_postgres.go` and `internal/store/multirepo_memory.go` to normalize, validate, persist, and read `project_id` and `repo_slug`, enforcing zero silent collisions (rejecting reserved segments and duplicate `(project_id, repo_slug)` across distinct `repo_id`s).
- [x] Update `internal/api/repos_api.go` (`POST /api/v1/repos/register`) to accept optional `project_id`/`repo_slug` and map validation errors to `422` and slug collisions to `409`.
- [x] Add unit and PG 17 parity tests in `internal/store/sdd101_wave1_test.go` and `internal/store/sdd101_wave1_pg_test.go` (plus update `TestDBGenDomainMappers` in `sqlc_adoption_test.go`).

### Slice 5: Immutable `spec_revisions` History and `specs` Project/Repo Scoping
- [x] Add `ProjectID`, `RepoID` to `store.SpecRecord`; add `SpecRevisionRecord` and `GetSpecRevision` / `ListSpecRevisions` to `SpecProposalStore`.
- [x] Update `UpsertSpecForRepo` and `ApproveSpecForRepo` in `PGStore` (transactional via `s.q.WithTx(tx)`) and `MemoryStore` to populate `project_id`/`repo_id` and record immutable `spec_revisions` snapshots on insert, content/metadata update, and approval.
- [x] Add unit and PG 17 parity tests verifying revision immutability across draft -> update -> approve -> subsequent draft edits, plus migration backfill of pre-existing specs.

### Slice 6: Task `project_key` Inheritance and Case-Insensitive `ticket_key` Uniqueness
- [x] Add `ProjectKey` to `contracts.Task`, `store.CreateTaskInput`, and `store.TaskFilter`; add `PrimaryRepoID` to `store.CreateTaskInput`; add `GetTaskByProjectTicket` to `TaskMailStore`.
- [x] Update `CreateTask`, `UpdateTask`, `SetTaskRepositories`, `LookupProjectTask`, `ResolveProjectTask`, `taskSelectBase`, and `scanTaskRow` in `PGStore` and `MemoryStore` to populate `project_key`, validate non-empty `project_key` against Level-1 reserved segments, and enforce case-insensitive `(LOWER(project_key), LOWER(ticket_key))` uniqueness.
- [x] Update `POST /api/v1/tasks` in `internal/api/tasks.go` to pass primary `repo_id` into `CreateTaskInput.PrimaryRepoID` and map invalid project segments to `422`.
- [x] Add unit, API, and PG 17 parity tests covering case-insensitive collisions (`SDD-101` vs `sdd-101`), cross-project reuse (`proj-a/SDD-101` and `proj-b/SDD-101`), primary-repo inheritance, and `GetTaskByProjectTicket`.

### Slice 7: Full Verification Suite (Including Ephemeral PostgreSQL 17)
- [x] Run `make check` (`golangci-lint`, `govulncheck`, `go vet ./...`, `go test -race ./...`, `ctx agent spec validate --dir .`).
- [x] Run `ctx agent arch check --dir .` and verify `c3_status == passed` with zero modifications to `openspec/architecture.yaml`.
- [x] Spin up an ephemeral `postgres:17` container, run `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (including `TestPGStoreDataModelWave2ProjectKeyAndAssignments` and new `TestPGStoreSDD101Wave1*` tests including migration up/down/up), and remove the temporary container.

## Scenario -> Test Mapping

| Capability | Scenario | Automated Test(s) | Package |
|------------|----------|-------------------|---------|
| `c4-architecture-and-multirepo` | Valid project_id and repo_slug pass validation and derive default slug | `TestValidateProjectAndRepoSegments`, `TestDeriveRepoSlug` | `internal/contracts` |
| `c4-architecture-and-multirepo` | Reserved Level-1 project segment and Level-2 repo segment are rejected | `TestReservedProjectSegmentsRejected`, `TestReservedRepoSegmentsRejected` | `internal/contracts` |
| `c4-architecture-and-multirepo` | Malformed segments with traversal, slashes, encoding, whitespace, or uppercase are rejected | `TestMalformedSegmentsRejected` | `internal/contracts` |
| `c4-architecture-and-multirepo` | UpsertRepository persists project_id and derived repo_slug and supports project lookups | `TestRepositoryProjectSlugPersistenceAndLookup`, `TestPGStoreSDD101Repositories` | `internal/store` |
| `c4-architecture-and-multirepo` | Duplicate repo_slug within same project fails deterministically while explicit override succeeds | `TestRepositorySlugCollisionAndExplicitOverride`, `TestPGStoreSDD101Repositories` | `internal/store`, `internal/api` |
| `c4-architecture-and-multirepo` | Derived repo_slug matching Level-2 reserved segment is rejected unless explicit slug is supplied | `TestRepositoryReservedSlugRejected`, `TestPGStoreSDD101Repositories` | `internal/store`, `internal/api` |
| `c4-architecture-and-multirepo` | Same repo_slug is permitted across distinct projects | `TestRepositorySameSlugDifferentProjects`, `TestPGStoreSDD101Repositories` | `internal/store` |
| `c4-architecture-and-multirepo` | Spec create, update, and approve record immutable spec_revisions snapshots | `TestSpecRevisionsLifecycleParity`, `TestPGStoreSDD101SpecRevisions` | `internal/store` |
| `c4-architecture-and-multirepo` | Specs persist and return project_id and repo_id from repository registry | `TestSpecProjectAndRepoScopingParity`, `TestPGStoreSDD101SpecRevisions` | `internal/store` |
| `c4-architecture-and-multirepo` | Migration backfills spec_revisions for pre-existing specs without losing data | `TestPGStoreSDD101MigrationBackfillAndRollback` | `internal/store` |
| `c4-architecture-and-multirepo` | CreateTask inherits project_key from explicit input or primary repository | `TestTaskProjectKeyInheritanceParity`, `TestPGStoreSDD101TasksProjectKey` | `internal/store`, `internal/api` |
| `c4-architecture-and-multirepo` | Case-insensitive ticket_key collision within same project_key is rejected | `TestTaskTicketKeyCaseInsensitiveCollisionParity`, `TestPGStoreSDD101TasksProjectKey` | `internal/store` |
| `c4-architecture-and-multirepo` | Identical ticket_key is permitted in different projects and resolvable case-insensitively | `TestTaskTicketKeyCrossProjectAndLookupParity`, `TestPGStoreSDD101TasksProjectKey` | `internal/store` |
| `c4-architecture-and-multirepo` | Pre-migration collision audit reports all blocking collisions across repositories, tasks, specs, and adrs | `TestAuditURLCollisionsDetectsAllCollisionTypes`, `TestStoreAuditURLCollisionsParity`, `TestPGStoreSDD101CollisionAudit` | `internal/contracts`, `internal/store` |
| `c4-architecture-and-multirepo` | Clean dataset passes pre-migration collision audit with zero blocking findings | `TestAuditURLCollisionsCleanDataset` | `internal/contracts`, `internal/store` |
| `web-ui-and-design-system` | Canonical URL builder formats global, project-scoped, repository-scoped, and global spec routes | `TestURLBuilderCanonicalOwnershipMatrix` | `internal/contracts` |
| `web-ui-and-design-system` | Polymorphic URLSpec and URLADR dispatchers route by repository ownership and ADR scope | `TestURLSpecAndADRDispatchers` | `internal/contracts` |
| `web-ui-and-design-system` | URL builder fails closed on reserved segments, traversal sequences, and non-positive revisions | `TestURLBuilderFailClosedValidation` | `internal/contracts` |
