# Design: Wire Layered ContextPack, TrustLevel, ADR Sync, and MCP Scoping

## 1. ContextPack TrustLevel and Project/Repo Isolation (`internal/contextpack/`)
- Add `Phase string` and `PathScopes []string` to `contextpack.Request`, and `ProjectID string` to `contextpack.SearchOptions`.
- Add `ADRs []contracts.ADR` to `contextpack.Response`.
- Classify `MaterialItem.TrustLevel` via a deterministic helper `classifyTrustLevel(m store.MaterialRecord, reason string) string`:
  - `canonical`: specs (`openspec/specs/`, `/specs/`), platform ADRs (`/platform/`, `/adr/`, `/ADR/`).
  - `external_evidence`: external sources (`/external/`, `external:` prefix, or provenance `kind` in `confluence`, `jira`, `owa`, `achat`, `external`).
  - `task_evidence`: repo docs, pinned items, team decisions, and other repository-local materials.
- Update `materialRepoName` to use `openviking.ExtractRepoFromPath(m.VikingURI)` as fallback after provenance `repo_name`/`repo_id`, supporting both unified `viking://resources/projects/<project>/repos/<repo>/...` and legacy `viking://resources/repos/<repo>/...`.
- Add `materialMatchesProject(m store.MaterialRecord, projectID string) bool`: when `projectID != ""`, only materials whose URI starts with `openviking.ProjectPrefixURI(projectID)` or whose provenance `project_id` matches `projectID` are included in `byURI`/`byID`/`teamDecisions`.
- Wire `FilterAndRankCandidates` into `Assemble` for RRF search candidates (converting each candidate to `PackCandidate`, applying `phase`, `path_scopes`, and freshness classification) before selecting into the pack.
- Wire `ApplyLayeredBudget` into `Assemble` when `req.ProjectID != ""` or `req.Phase != ""` (or via reserving L0 C4 overview first and enforcing L0 <= 15%, L1 <= 20%, L2 <= 45%, L3 <= 20% quotas) while preserving exact backward compatibility when both `ProjectID` and `Phase` are empty.
- Query `repo.ListADRs` (when `ProjectID != ""` or `RepoName != ""`) and attach up to 5 relevant ADRs to `Response.ADRs`.

## 2. Git Sync ADR Ingestion (`internal/sources/git/sync.go`)
- Add optional `ProjectID string` to `gitsource.Config` (defaulting to `"default"` if empty when upserting ADRs) and `SyncedADRs int` to `gitsource.SyncSummary`.
- During `gitsource.Sync`, check if a synced Markdown path matches ADR path conventions (`adr/` or `ADR/` directory segment).
- Parse the sanitized Markdown bytes with `adrparser.ParseBytes(rel, []byte(sanitized), adrparser.Config{})` and upsert into `repo.UpsertADR` if `repo` implements `store.ADRStore`.
- Non-ADR repositories continue syncing with zero behavioral change.

## 3. MCP Server Wiring (`internal/mcp/server.go`)
- In `sdd_propose_note`, resolve `repoID := effectiveRepoID(ctx, in.RepoID)` before creating the proposal and call `repo.CreateProposalForRepo(ctx, repoID, in.SpecID, actor.ID, kind, sanitizedTitle, sanitized)`.
- In `decisionMatchesRepo`, replace manual `"viking://resources/repos/"` prefix parsing with `openviking.ExtractRepoFromPath(m.VikingURI)`.
- In `sdd_get_context_pack`, expose optional `project_id`, `phase`, and `path_scopes` (via `contextpack.Request`).
- In `sdd_search_context`, expose optional `project_id` and pass it to `contextpack.SearchOptions.ProjectID`.
