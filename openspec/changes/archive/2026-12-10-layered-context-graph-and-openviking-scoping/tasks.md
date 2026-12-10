# Tasks: Layered Context Graph and OpenViking Scoping

## 1. Config & Canonical Project ID
- [ ] 1.1 Implement `openspec.ResolveProjectID(cfg, arch, repoID)` with precedence `openspec/config.yaml` -> `openspec/architecture.yaml` -> `lower(split_part(repo_id, '/', 1))` -> `"default"`.
- [ ] 1.2 Extend `openspec/config.yaml` schema and parser with `repo_role` (`service | architecture | analytics`), `archive_paths`, and `ignore_paths`.
- [ ] 1.3 Enforce `archive_paths` / `ignore_paths` exclusion in C4/C3 extraction and active `ContextPack` indexing, and implement `analytics` role rules (`<TICKET-KEY>/...` -> `ticket_key` in Layer 3, `Inbox/` -> `external_evidence`).
- [ ] 1.4 Add unit tests covering `ResolveProjectID`, repository roles, and archive/ignore path filtering.

## 2. Database Migration & Store Backfill
- [ ] 2.1 Add backward-compatible Goose migration adding `project_id`, `repo_id`, and `trust_level IN ('canonical', 'task_evidence', 'external_evidence')` to `repositories`, `materials`, `specs`, and `sources` with SQL backfill and indexes.
- [ ] 2.2 Update `sqlc` queries and store models to read/write `project_id`, `repo_id`, and `trust_level`.
- [ ] 2.3 Verify migration and backfill against disposable PostgreSQL 17 via `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres`.

## 3. Unified OpenViking URIs & Provenance
- [ ] 3.1 Update OpenViking URI builders to emit `viking://resources/projects/<project_id>/platform/...`, `.../repos/<repo_id>/specs/<slug>/...`, `.../repos/<repo_id>/docs/...`, and `.../external/<source_kind>/...`.
- [ ] 3.2 Fix `provenance["repo"]` vs `repo_id` normalization across ingestion and retrieval paths.
- [ ] 3.3 Fix `extractRepoFromPath` to accurately parse `org/repo` identifiers from unified URIs and add unit tests.

## 4. 4-Layer ContextPack Assembly
- [ ] 4.1 Implement 4-layer token quota enforcement (`L0 <= 15%`, `L1 <= 20%`, `L2 <= 45%`, `L3 <= 20%`) with reserved budget for `ArchitectureOverview`.
- [ ] 4.2 Implement `L1` graph traversal with a `visited` set and `depth=1` strictly scoped to `project_id`.
- [ ] 4.3 Scope `TargetURIs` in `FindScoped` strictly inside `project_id`.
- [ ] 4.4 Update `uShapePriority` to enforce `canonical > task_evidence > external_evidence` trust ordering.
- [ ] 4.5 Add unit tests for every layer quota, cycle prevention, cross-project isolation, and trust-level priority.

## 5. Two-Level Web UI Scope
- [ ] 5.1 Refactor `repo_scope.go` to `ActiveScope{Kind: all|project|repo}` parsing `ctx_repo` cookie values `project:<ns>` and `org/repo`.
- [ ] 5.2 Update `SidebarRepoSwitcher` to group repositories by `project_id` with project-level selection entries.
- [ ] 5.3 Add HTTP and template tests for `ActiveScope` cookie parsing and grouped `SidebarRepoSwitcher` rendering.

## 6. Verification
- [ ] 6.1 Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
