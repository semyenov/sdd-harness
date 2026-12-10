# Design: Layered Context Graph and OpenViking Scoping

## Context

CTX Hub indexes multiple repositories and external sources into PostgreSQL 17 and OpenViking (`viking://`). Without a canonical `project_id` boundary, repository role semantics, and layered token budgets, `ContextPack` assembly mixes unrelated projects, indexes archived notes into C4/C3 graphs, and allows low-trust external evidence to displace canonical specifications.

## Goals / Non-Goals

### Goals
- Provide a single deterministic `project_id` resolver shared by CLI, ingestion, OpenViking, `ContextPack`, and Web UI.
- Support `service`, `architecture`, and `analytics` repository roles with configurable `archive_paths` and `ignore_paths`.
- Evolve PostgreSQL schema (`repositories`, `materials`, `specs`, `sources`) in a backward-compatible way with SQL backfill.
- Standardize OpenViking resource URIs under `viking://resources/projects/<project_id>/...` and fix `provenance["repo"]` / `extractRepoFromPath` bugs.
- Enforce a 4-layer `ContextPack` budget (`L0 <= 15%`, `L1 <= 20%`, `L2 <= 45%`, `L3 <= 20%`) with trust-level priority and `ArchitectureOverview` reservation.
- Support two-level `ActiveScope{Kind: all|project|repo}` in `repo_scope.go` and group `SidebarRepoSwitcher` by `project_id`.

### Non-Goals
- Changing the core Go + PostgreSQL 17 + Huma v2 + OpenViking stack.
- Allowing agents to write directly to `viking://resources/` (all writes remain mediated by the control-plane governance layer).
- Deleting historical OpenViking paths without migration/read fallback during rollout.

## Decisions

### 1. Canonical Project ID Resolution
`openspec.ResolveProjectID(cfg, arch, repoID)` resolves `project_id` in strict precedence order:
1. `cfg.ProjectID` from `openspec/config.yaml` (trimmed, lowercased) if non-empty.
2. `arch.ProjectID` from `openspec/architecture.yaml` (trimmed, lowercased) if non-empty.
3. `lower(split_part(repo_id, '/', 1))` when `repoID` contains `/` and the leading segment is non-empty.
4. `"default"` fallback.

### 2. Repository Roles and Path Filtering
`openspec/config.yaml` adds:
- `repo_role`: enum `service | architecture | analytics` (default: `service`).
- `archive_paths`: list of glob patterns (e.g., `notes/архив/**`) excluded from C4/C3 extraction and active `ContextPack` retrieval.
- `ignore_paths`: list of glob patterns excluded from indexing and C4/C3 extraction.

Role-specific behavior:
- `service`: standard code, C4/C3, and OpenSpec indexing; specs and architecture artifacts are `canonical`.
- `architecture`: cross-repo platform architecture and shared ADRs; published under `platform/` with `canonical` trust level.
- `analytics`: ticket-centric analysis and notes; files matching `<TICKET-KEY>/...` are bound to `ticket_key` and routed to Layer 3 (`task_evidence`); files under `Inbox/` are classified as `external_evidence`. Archived paths are excluded from C4/C3 and active `ContextPack`.

### 3. Backward-Compatible Database Migration
A new Goose migration adds (if not exists) and backfills:
- `project_id TEXT NOT NULL DEFAULT 'default'` on `repositories`, `materials`, `specs`, `sources`.
- `repo_id TEXT NOT NULL DEFAULT ''` on `materials`, `specs`, `sources` (and ensures consistency with `repositories`).
- `trust_level TEXT NOT NULL DEFAULT 'external_evidence' CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'))` on `materials`, `specs`, `sources` (with `specs` defaulting to `'canonical'`).

SQL backfill rules:
- Populate `project_id` from linked `repositories.project_id` or `lower(split_part(repo_id, '/', 1))` when `repo_id` contains `'/'`, otherwise `'default'`.
- Preserve existing rows without breaking older readers; add supporting composite indexes on `(project_id, repo_id)` and `(project_id, trust_level)`.

### 4. Unified OpenViking URIs and Provenance Fixes
All control-plane uploads to OpenViking use canonical project-scoped URIs:
- Platform / architecture repo docs: `viking://resources/projects/<project_id>/platform/<path>`
- Repo specs: `viking://resources/projects/<project_id>/repos/<repo_id>/specs/<slug>/<file>`
- Repo docs: `viking://resources/projects/<project_id>/repos/<repo_id>/docs/<path>`
- External sources: `viking://resources/projects/<project_id>/external/<source_kind>/<path>`

Provenance and path parsing fixes:
- Normalize provenance metadata so `repo_id` is always populated consistently alongside `provenance["repo"]` (eliminating mismatch between `"repo"` and `"repo_id"` keys).
- Update `extractRepoFromPath` to parse two-segment `org/repo` identifiers after `/repos/` instead of truncating at the first slash.

### 5. 4-Layer ContextPack Architecture
`ContextPack` assembly enforces strict layer quotas over the total token budget:
- **L0 (<= 15%)**: Global/project orientation, including a reserved slice for `ArchitectureOverview` so it is never evicted by lower layers.
- **L1 (<= 20%)**: 1-hop related graph neighbors (`depth=1`) within the same `project_id`, tracked with a `visited` set to prevent cycles and duplicate inclusions.
- **L2 (<= 45%)**: Primary target repo specs, code/C3 boundaries, and canonical docs.
- **L3 (<= 20%)**: Task-specific evidence (`<TICKET-KEY>/...` from `analytics` repos, linked task materials) and scoped external evidence.

Retrieval and ranking invariants:
- `FindScoped` builds `TargetURIs` strictly inside `viking://resources/projects/<project_id>/...` so cross-project results cannot leak.
- `uShapePriority` orders items by trust level `canonical > task_evidence > external_evidence` before applying U-shaped placement (high-priority items at the start and end of the prompt window).

### 6. Two-Level Web UI Scope (`ActiveScope`)
In `repo_scope.go`:
- Represent active selection as `ActiveScope{Kind: all | project | repo, ProjectID: string, RepoID: string}`.
- Parse `ctx_repo` cookie values:
  - Empty or `"all"` -> `Kind: all`
  - `"project:<ns>"` -> `Kind: project, ProjectID: <ns>`
  - `"org/repo"` -> `Kind: repo, RepoID: "org/repo", ProjectID: ResolveProjectID(..., "org/repo")`
- Group `SidebarRepoSwitcher` options by `project_id`, displaying a project-level selection entry (`project:<ns>`) above each group's repositories.

## Risks / Trade-offs

- **Legacy URI compatibility**: Existing OpenViking objects under old URIs will need re-sync or dual-prefix read fallback during rollout. Mitigation: keep backfill/re-sync idempotent via SHA-256 content hashes.
- **Strict L0-L3 quotas**: Very small token budgets might truncate L2/L3 aggressively. Mitigation: reserve minimum `ArchitectureOverview` bytes in L0 and redistribute unused quota deterministically only after primary layer caps are respected.
