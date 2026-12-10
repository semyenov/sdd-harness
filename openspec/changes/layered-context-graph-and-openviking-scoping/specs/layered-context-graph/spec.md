# layered-context-graph Specification

## Purpose

Define canonical project scoping, repository role semantics, trust-level persistence, unified OpenViking URI layout, 4-layer budgeted `ContextPack` assembly, and two-level project/repo Web UI scoping.

## ADDED Requirements

### Requirement: Canonical Project ID Resolution
The system MUST resolve a repository's `project_id` deterministically via `openspec.ResolveProjectID(cfg, arch, repoID)` using the precedence order: `openspec/config.yaml` (`project_id`), then `openspec/architecture.yaml` (`project_id`), then `lower(split_part(repo_id, '/', 1))`, and finally `"default"`.

#### Scenario: Config project_id takes highest precedence
- **GIVEN** `openspec/config.yaml` sets `project_id: "Payments"` and `openspec/architecture.yaml` sets `project_id: "Platform"` for `repo_id: "acme/billing-api"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"payments"`

#### Scenario: Architecture project_id is used when config omits it
- **GIVEN** `openspec/config.yaml` has no `project_id` and `openspec/architecture.yaml` sets `project_id: "CorePlatform"` for `repo_id: "acme/billing-api"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"coreplatform"`

#### Scenario: Repo namespace fallback when configs omit project_id
- **GIVEN** neither `openspec/config.yaml` nor `openspec/architecture.yaml` sets `project_id` and `repo_id` is `"AlfaOrg/checkout-service"`
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"alfaorg"`

#### Scenario: Default fallback when repo_id has no namespace
- **GIVEN** neither config sets `project_id` and `repo_id` is `"standalone-repo"` without a slash
- **WHEN** `openspec.ResolveProjectID(cfg, arch, repoID)` is called
- **THEN** it returns `"default"`

### Requirement: Repository Roles and Archive/Ignore Path Filtering
`openspec/config.yaml` MUST support `repo_role` with allowed values `service`, `architecture`, and `analytics` (defaulting to `service`), as well as configurable `archive_paths` and `ignore_paths` glob lists. Files matching `archive_paths` or `ignore_paths` MUST be excluded from C4/C3 extraction and active `ContextPack` retrieval. For `analytics` repositories, files under `<TICKET-KEY>/...` MUST be bound to `ticket_key` for Layer 3 task evidence, and files under `Inbox/` MUST be classified with `trust_level = external_evidence`.

#### Scenario: Archived notes are excluded from C4/C3 and active ContextPack
- **GIVEN** an `analytics` repository configures `archive_paths: ["notes/архив/**"]`
- **WHEN** C4/C3 extraction or active `ContextPack` indexing runs on `notes/архив/2025/old-spec.md`
- **THEN** the file is excluded from C4/C3 graphs and is not included in active `ContextPack` results

#### Scenario: Analytics ticket folder binds to Layer 3 task evidence
- **GIVEN** a repository with `repo_role: analytics` contains `PROJ-421/analysis.md`
- **WHEN** the repository is indexed
- **THEN** the material is associated with `ticket_key = "PROJ-421"`, assigned `trust_level = task_evidence`, and eligible for Layer 3 of `ContextPack`

#### Scenario: Analytics Inbox folder is classified as external evidence
- **GIVEN** a repository with `repo_role: analytics` contains `Inbox/vendor-notes.md`
- **WHEN** the repository is indexed
- **THEN** the material is assigned `trust_level = external_evidence`

### Requirement: Backward-Compatible Schema Migration and Trust Levels
A Goose SQL migration MUST add `project_id`, `repo_id`, and `trust_level` (constrained to `CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))`) across `repositories`, `materials`, `specs`, and `sources` as applicable, with deterministic SQL backfill for existing rows so no legacy data is lost or rejected.

#### Scenario: Existing rows are backfilled without data loss
- **GIVEN** a PostgreSQL 17 database containing pre-migration rows in `repositories`, `materials`, `specs`, and `sources`
- **WHEN** the Goose migration runs
- **THEN** every existing row receives a non-null `project_id` derived from its repository or `lower(split_part(repo_id, '/', 1))` (or `'default'`) and a valid `trust_level` in `('canonical', 'task_evidence', 'external_evidence')`

#### Scenario: Invalid trust_level is rejected by database constraint
- **GIVEN** the migration has been applied
- **WHEN** a caller attempts to insert a row into `materials` with `trust_level = 'untrusted'`
- **THEN** PostgreSQL rejects the statement with a check constraint violation

### Requirement: Unified OpenViking URIs and Provenance Normalization
All OpenViking resource URIs managed by the control plane MUST follow the unified project-scoped hierarchy:
- `viking://resources/projects/<project_id>/platform/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/specs/<slug>/...`
- `viking://resources/projects/<project_id>/repos/<repo_id>/docs/...`
- `viking://resources/projects/<project_id>/external/<source_kind>/...`

Provenance metadata MUST consistently populate `repo_id` alongside `provenance["repo"]`, and `extractRepoFromPath` MUST extract two-segment `org/repo` identifiers accurately.

#### Scenario: Spec upload uses unified project and org/repo URI
- **GIVEN** a spec with slug `"checkout-flow"` in repository `"acme/payments-api"` resolved to `project_id = "payments"`
- **WHEN** the control plane constructs its OpenViking URI
- **THEN** the URI starts with `viking://resources/projects/payments/repos/acme/payments-api/specs/checkout-flow/`

#### Scenario: extractRepoFromPath preserves org/repo
- **GIVEN** a unified URI `viking://resources/projects/payments/repos/acme/payments-api/docs/runbook.md`
- **WHEN** `extractRepoFromPath` parses the URI
- **THEN** it returns `"acme/payments-api"`

#### Scenario: Provenance repo and repo_id remain consistent
- **GIVEN** a material ingested from repository `"acme/payments-api"`
- **WHEN** provenance metadata is written and read back during retrieval
- **THEN** `repo_id` and `provenance["repo"]` both resolve to `"acme/payments-api"`

### Requirement: Four-Layer ContextPack Assembly with Quotas and Trust Priority
`ContextPack` assembly MUST partition its token budget into four layers with hard upper bounds: `L0 <= 15%`, `L1 <= 20%`, `L2 <= 45%`, and `L3 <= 20%`. `L0` MUST reserve space for `ArchitectureOverview`. `L1` graph traversal MUST use a `visited` set with `depth=1` strictly within the active `project_id`. `FindScoped` MUST restrict `TargetURIs` strictly to `viking://resources/projects/<project_id>/...`. `uShapePriority` MUST rank items by trust level `canonical > task_evidence > external_evidence`.

#### Scenario: Layer quotas and ArchitectureOverview reservation are enforced
- **GIVEN** a `ContextPack` request with a fixed token budget and abundant candidates in all four layers
- **WHEN** the pack is assembled
- **THEN** `L0` includes `ArchitectureOverview` within `<= 15%` of the budget, `L1 <= 20%`, `L2 <= 45%`, and `L3 <= 20%`

#### Scenario: L1 traversal prevents cycles and cross-project leakage
- **GIVEN** a graph with a cycle `A -> B -> A` in project `"alpha"` and an edge `A -> C` where `C` belongs to project `"beta"`
- **WHEN** `L1` expansion runs from `A` with `depth=1` in project `"alpha"`
- **THEN** each visited node is included at most once and node `C` from project `"beta"` is excluded

#### Scenario: FindScoped restricts TargetURIs to active project_id
- **GIVEN** an active `project_id` of `"payments"`
- **WHEN** `FindScoped` constructs `TargetURIs` for OpenViking search
- **THEN** every target URI is prefixed with `viking://resources/projects/payments/`

#### Scenario: uShapePriority orders canonical above task_evidence and external_evidence
- **GIVEN** candidate items with trust levels `external_evidence`, `task_evidence`, and `canonical`
- **WHEN** `uShapePriority` ranks the candidates
- **THEN** `canonical` items take priority over `task_evidence` items, which take priority over `external_evidence` items

### Requirement: Two-Level Project and Repo Web UI Scope
`repo_scope.go` MUST represent the active Web UI scope as `ActiveScope{Kind: all | project | repo}` parsed from the `ctx_repo` cookie, supporting `"project:<ns>"` for project scope and `"org/repo"` for repository scope. `SidebarRepoSwitcher` MUST group repositories by `project_id` and expose project-level selection entries.

#### Scenario: Project cookie value resolves to project scope
- **GIVEN** an HTTP request with cookie `ctx_repo=project:payments`
- **WHEN** `repo_scope.go` parses the active scope
- **THEN** it returns `ActiveScope` with `Kind = "project"` and `ProjectID = "payments"`

#### Scenario: Repo cookie value resolves to repo scope
- **GIVEN** an HTTP request with cookie `ctx_repo=acme/payments-api`
- **WHEN** `repo_scope.go` parses the active scope
- **THEN** it returns `ActiveScope` with `Kind = "repo"` and `RepoID = "acme/payments-api"`

#### Scenario: SidebarRepoSwitcher groups repositories by project_id
- **GIVEN** repositories belonging to projects `"payments"` and `"platform"`
- **WHEN** `SidebarRepoSwitcher` renders
- **THEN** repositories are grouped under their respective `project_id` headings with selectable `project:<project_id>` entries
