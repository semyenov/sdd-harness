# Capability: context-pack

Delta specification for wiring TrustLevel weighting, strict project/repo scoping, phase-adaptive ranking, layered budgets, ADR surfacing, Git ADR sync, and MCP tool parameters.

## ADDED Requirements

### Requirement: TrustLevel classification on ContextPack materials
`contextpack.Assemble` SHALL populate `MaterialItem.TrustLevel` on every assembled material (`canonical` for specs and platform ADRs, `task_evidence` for repo docs, pinned items, and team decisions, `external_evidence` for external sources) so `trustLevelWeight` actively governs U-shaped ordering.

#### Scenario: Canonical specs outrank external evidence in U-shaped ordering
- **GIVEN** a ContextPack with a canonical spec material and an external evidence material
- **WHEN** `contextpack.Assemble` builds the response
- **THEN** the spec material has `TrustLevel == "canonical"` and the external material has `TrustLevel == "external_evidence"`
- **AND** canonical materials receive higher `uShapePriority` than external evidence

### Requirement: Strict project and unified repo scoping in ContextPack and HybridSearch
`contextpack.Assemble` and `contextpack.HybridSearch` SHALL filter active materials (FTS, team decisions, and relations) by `ProjectID` when provided, and SHALL extract repository identifiers using `openviking.ExtractRepoFromPath` supporting both unified (`viking://resources/projects/<project>/repos/<repo>/...`) and legacy (`viking://resources/repos/<repo>/...`) URIs.

#### Scenario: Cross-project materials are excluded when ProjectID is set
- **GIVEN** active materials belonging to `project-a` and `project-b`
- **WHEN** `contextpack.Assemble` or `contextpack.HybridSearch` is called with `ProjectID: "project-a"`
- **THEN** only `project-a` materials are returned in results, team decisions, and relations

### Requirement: Phase-adaptive ranking and layered budget enforcement in Assemble
`contextpack.Assemble` SHALL apply `FilterAndRankCandidates` (using `Phase` and `PathScopes`) to search candidates and `ApplyLayeredBudget` (reserving L0 C4 architecture overview before L1-L3 quotas) while preserving backward compatibility when `ProjectID` and `Phase` are empty.

#### Scenario: Layered budget reserves L0 architecture overview before L1-L3 materials
- **GIVEN** a request with `ProjectID` or `Phase` set and a store containing C4 architecture metadata and materials
- **WHEN** `contextpack.Assemble` runs within `MaxBytes`
- **THEN** `ArchitectureOverview` is reserved within the L0 quota before L1-L3 materials are selected
- **AND** phase and path scopes boost matching candidates during ranking

### Requirement: Relevant ADRs surfaced in ContextPack and synced from Git
`contextpack.Assemble` SHALL include relevant ADRs from `ADRStore.ListADRs` in `Response.ADRs` when `ProjectID` or `RepoName` is specified. `gitsource.Sync` SHALL parse ADR Markdown files using `internal/adrparser` and upsert them into `ADRStore` without affecting repositories that have no ADRs.

#### Scenario: Git sync parses and upserts ADR files into ADRStore
- **GIVEN** a Git repository containing `docs/adr/0001-use-postgres.md`
- **WHEN** `gitsource.Sync` runs against an `ADRStore`-capable repository
- **THEN** the ADR is parsed via `adrparser.ParseBytes` and upserted via `UpsertADR`
- **AND** `contextpack.Assemble` returns the ADR in `Response.ADRs`

### Requirement: MCP repo persistence and phase/project parameters
`sdd_propose_note` SHALL call `CreateProposalForRepo` to persist `repo_id` in `proposals.repo_name`. `decisionMatchesRepo` SHALL use `openviking.ExtractRepoFromPath`. `sdd_get_context_pack` SHALL accept `project_id`, `phase`, and `path_scopes`, and `sdd_search_context` SHALL accept `project_id`.

#### Scenario: sdd_propose_note persists repo_id on the created proposal
- **GIVEN** an authenticated MCP call to `sdd_propose_note` with `repo_id: "org/repo-a"`
- **WHEN** the proposal is created
- **THEN** the stored proposal has `RepoName == "org/repo-a"`
