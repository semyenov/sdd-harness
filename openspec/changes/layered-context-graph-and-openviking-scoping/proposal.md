# Proposal: Layered Context Graph and OpenViking Scoping

## Why

As teams connect multiple repositories (application services, shared architecture repositories, and analytics/notes repositories) to CTX Hub, flat context retrieval and single-repo scoping break down:

1. Cross-project context leakage occurs when OpenViking queries or `ContextPack` assembly do not enforce a canonical `project_id` boundary.
2. Non-service repositories (such as central architecture repos or analytics/notes repos with archived folders like `notes/архив/**` or raw `Inbox/` drops) pollute C4/C3 extraction and active context packs when treated identically to service codebases.
3. OpenViking URI layouts and provenance metadata have drifted (`provenance["repo"]` vs `repo_id`, and `extractRepoFromPath` mishandling `org/repo` segments), making deterministic project/repo scoping unreliable.
4. `ContextPack` assembly lacks explicit layer budgets and trust-level ordering (`canonical > task_evidence > external_evidence`), allowing noisy external evidence or deep graph expansion to crowd out `ArchitectureOverview` and canonical specs.
5. The Web UI repo switcher (`ctx_repo` cookie and `SidebarRepoSwitcher`) only supports a flat repository list rather than a two-level `project` / `repo` hierarchy.

## What Changes

- Introduce canonical `project_id` resolution via `openspec.ResolveProjectID(cfg, arch, repoID)` with deterministic fallback order: `openspec/config.yaml` -> `openspec/architecture.yaml` -> `lower(split_part(repo_id, '/', 1))` -> `"default"`.
- Add repository roles (`repo_role`: `service | architecture | analytics`) and configurable `archive_paths` / `ignore_paths` in `openspec/config.yaml`, excluding archived paths from C4/C3 extraction and active `ContextPack`, binding `<TICKET-KEY>/...` in `analytics` repos to `ticket_key` in Layer 3, and classifying `Inbox/` as `external_evidence`.
- Add a backward-compatible Goose SQL migration extending `repositories`, `materials`, `specs`, and `sources` with `project_id`, `repo_id`, and `trust_level IN ('canonical', 'task_evidence', 'external_evidence')`, complete with deterministic SQL backfill.
- Unify OpenViking resource URIs under `viking://resources/projects/<project_id>/...` (`platform/`, `repos/<repo_id>/specs/<slug>/`, `repos/<repo_id>/docs/`, `external/<source_kind>/`), fix `provenance["repo"]` vs `repo_id` consistency, and fix `extractRepoFromPath` for `org/repo` paths.
- Implement a 4-layer `ContextPack` assembly pipeline with strict token quotas (`L0 <= 15%`, `L1 <= 20%` with `visited` set and `depth=1` within `project_id`, `L2 <= 45%`, `L3 <= 20%`), reserved budget for `ArchitectureOverview`, `TargetURIs` scoped strictly inside `project_id` in `FindScoped`, and `uShapePriority` enforcing `canonical > task_evidence > external_evidence`.
- Upgrade `repo_scope.go` to a two-level `ActiveScope{Kind: all|project|repo}` supporting `ctx_repo` cookie values `project:<ns>` and `org/repo`, and group `SidebarRepoSwitcher` items by `project_id`.

## Capabilities

### New Capabilities

- `layered-context-graph`: Canonical project scoping, repository roles and archive/ignore filtering, backward-compatible database schema with trust levels, unified OpenViking URI hierarchy, 4-layer budgeted `ContextPack` assembly, and two-level project/repo Web UI scoping.

## Impact

- `internal/openspec/`: `ResolveProjectID`, `repo_role`, `archive_paths`, `ignore_paths` config schema.
- `internal/store/migrations/` and `internal/store/sqlc/`: Goose migration + backfill for `project_id`, `repo_id`, `trust_level`.
- `internal/openviking/` and ingestion/export pipelines: unified `viking://resources/projects/<project_id>/...` URIs, provenance normalization, `extractRepoFromPath` fix for `org/repo`.
- `internal/contextpack/`: 4-layer quota engine, `visited` + `depth=1` graph traversal, `ArchitectureOverview` reservation, `FindScoped` `TargetURIs` project isolation, `uShapePriority` trust-level ordering.
- `internal/web/` (`repo_scope.go`, `SidebarRepoSwitcher`): two-level `ActiveScope` and grouped sidebar switcher.
