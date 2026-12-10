# Proposal: Wire Layered ContextPack, TrustLevel, ADR Sync, and MCP Scoping

## Problem
Several foundational building blocks for layered context assembly, trust-level weighting, phase/path-scope ranking, ADR ingestion, and multi-repo MCP scoping exist in the codebase but are not yet wired into the live execution paths:
1. `contextpack.Assemble` does not populate `MaterialItem.TrustLevel`, leaving `trustLevelWeight` inactive during U-shaped ordering.
2. `contextpack.Assemble` and `contextpack.HybridSearch` do not strictly filter `activeMats` (Postgres FTS, team decisions, relations) by `ProjectID`, and `materialRepoName` only recognizes legacy `viking://resources/repos/` URIs instead of using `openviking.ExtractRepoFromPath`.
3. `FilterAndRankCandidates` (phase, path_scopes, freshness) and `ApplyLayeredBudget` (guaranteed L0 C4 overview before L1-L3 quotas) are not wired into `contextpack.Assemble`.
4. Relevant first-class ADRs from `ADRStore` are not surfaced in `ContextPack`.
5. `gitsource.Sync` does not parse ADR Markdown files via `internal/adrparser` or upsert them into `ADRStore`.
6. `internal/mcp/server.go` calls `CreateProposal` instead of `CreateProposalForRepo` in `sdd_propose_note` (dropping `repo_id`), uses legacy prefix matching in `decisionMatchesRepo`, and lacks `project_id`, `phase`, `path_scopes` parameters in `sdd_get_context_pack` and `project_id` in `sdd_search_context`.

## Solution
Wire all of these components end-to-end while preserving full backward compatibility when `ProjectID`, `Phase`, or `PathScopes` are omitted:
- Populate `TrustLevel` on every `MaterialItem` (`canonical`, `task_evidence`, `external_evidence`).
- Enforce strict `ProjectID` and `openviking.ExtractRepoFromPath` scoping across `contextpack.Assemble` and `contextpack.HybridSearch`.
- Integrate `FilterAndRankCandidates` and `ApplyLayeredBudget` into `contextpack.Assemble` when phase/layered budgeting applies, guaranteeing L0 C4 architecture overview reservation.
- Surface relevant ADRs in `contextpack.Response.ADRs` when `repo` provides `ListADRs`.
- Parse and upsert ADR files during `gitsource.Sync` using `internal/adrparser`.
- Update MCP tools (`sdd_propose_note`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_search_context`) for repo/project scoping and phase-adaptive parameters.
