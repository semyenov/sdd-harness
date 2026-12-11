# Design: fix-contextpack-layered-budget-and-l0-c4

## Architecture

All changes stay strictly inside the `contextpack` C3 component (`internal/contextpack/`) and preserve every exported type and function signature (`Request`, `Response`, `MaterialItem`, `SearchOptions`, `Assemble`, `HybridSearch`, `ApplyLayeredBudget`, `ProjectScopedTargetURIs`). No changes to `internal/store`, `internal/openviking`, HTTP/MCP contracts, or PostgreSQL schema are needed.

```mermaid
flowchart TD
    REQ["Assemble(req)"] --> PIN["Pinned + Team + Relations"]
    PIN --> RET["Hybrid Retrieval (FTS + Semantic)"]
    RET -->|"Unified ProjectScopedTargetURIs + Per-Channel URI Dedup"| RANK["FilterAndRankCandidates + hybrid/fts/semantic"]
    RANK --> LAYER["ApplyLayeredBudget (L0 C4 + L0/L1/L2/L3)"]
    LAYER -->|"Monotonic fitMaterialToLayer (no l0->l1 upgrade)"| MATS["Bounded Materials + Recomputed TierCounts"]
    MATS --> ADR["attachRelevantADRs (selectRelevantADRs + Byte Cap)"]
    ADR --> USHAPE["OrderUShaped -> Response (TotalBytes <= maxBytes)"]
```

### 1. Root Cause and Fix for `TestAssemblePhasePathScopeLayeredBudgetAndADRs` L0 C4 Regression

- **Root Cause:** Commit `d2b625db` (`feat(urls): apply sdd-101-unified-urls-wave1`) changed `MemoryStore.UpsertRepository` (and `PGStore.UpsertRepository`) to always resolve `rec.ProjectID` via `resolveRepositoryProjectAndSlug` (`internal/store/multirepo.go:138-168`), deriving `rec.ProjectID = "org"` from `RepoID = "org/payments"` when `ProjectID` is omitted. In `internal/contextpack/layered_wiring_test.go:138-146`, `TestAssemblePhasePathScopeLayeredBudgetAndADRs` calls `mem.UpsertRepository` without `ProjectID: "proj-pay"` while its ADR, materials, and `Assemble` request all specify `ProjectID: "proj-pay"`. Previously `rec.ProjectID` remained `""` and hit the `scopedRepo == rec.RepoID` fallback in `repoMatchesProject`; now `rec.ProjectID == "org"` fails `strings.EqualFold("org", "proj-pay")`, yielding `resp.ArchitectureOverview == ""`.
- **Clean Fix:**
  1. Tighten `repoMatchesProject(rec store.RepositoryRecord, projectID string) bool` in `internal/contextpack/pack_arch_l1.go` to enforce strict project isolation per `openviking-and-context-pack/spec.md`: when `projectID != ""`, return `strings.EqualFold(rp, want)` if `rec.ProjectID != ""`, else match the `repo_id` namespace prefix `<projectID>/`. Remove the unsafe `scopedRepo == rec.RepoID` bypass so cross-project C4 data can never leak via a matching `RepoName`.
  2. Update `TestAssemblePhasePathScopeLayeredBudgetAndADRs` (`internal/contextpack/layered_wiring_test.go`) to set `ProjectID: "proj-pay"` on `store.RepositoryRecord`, consistent with its ADR, material URIs, and `Assemble` request.
  3. Add a negative regression test confirming that a repository in another project (including an auto-derived `"org"` project for `"org/payments"`) is excluded from `ArchitectureOverview` when `Request.ProjectID: "proj-pay"` and `Request.RepoName: "org/payments"`.

### 2. Progressive Monotonic Tier Degradation (`internal/contextpack/layered_budget.go`)

Replace drop-on-overflow in `fillLayer` with `fitMaterialToLayer(it MaterialItem, remaining int) (MaterialItem, int, bool)` using `minLayeredTruncateBytes = 128`:

1. If `remaining <= 0`: return `false`.
2. If `it.BodyText != "" && len(it.BodyText) <= remaining`: keep unchanged.
3. Let `isL0 := strings.EqualFold(strings.TrimSpace(it.Tier), "l0")`.
4. If `!isL0 && it.Overview != "" && len(it.Overview) <= remaining`: set `BodyText = it.Overview`, `Tier = "l1"`, `Truncated = false`.
5. If `it.Abstract != "" && len(it.Abstract) <= remaining`: set `BodyText = it.Abstract`, `Tier = "l0"`, `Truncated = false`.
6. If `remaining < 128`: return `false` (skip).
7. Otherwise (`remaining >= 128`): truncate in order `it.Abstract != ""` (`Tier = "l0"`), else `!isL0 && it.Overview != ""` (`Tier = "l1"`), else `it.BodyText != ""` (preserve `it.Tier`, default `"l2"` when empty) via `truncateUTF8(..., remaining)` with `Truncated = true`.

In `pack.go`, `applyArchitectureAndBudget` recomputes `Response.TotalBytes = len(ArchitectureOverview) + sum(len(m.BodyText))` and `Response.TierCounts` from post-degradation items.

### 3. Hybrid Reason, Per-Channel RRF Dedup, and Unified TargetURI Validation

1. **Hybrid Reason:** Shared helper `classifyRetrievalReason(hasFTS, hasSem bool) string` returns `"hybrid"` when `hasFTS && hasSem`, `"semantic"` when `hasSem`, else `"fts"`. Used in both `pack.go` and `search.go`. Update `pack_test.go` expectation for the dual-hit `RISKINT-168 BKI Contract` material to `"hybrid"`.
2. **Per-Channel Canonical URI RRF Deduplication:** Shared helper `resolveSemanticHitMaterial(h, scoreThreshold, byURI, byDir)` handles direct URI hits and dot-prefixed sidecar hits (`.abstract.md` / `.overview.md`) via `byDir`. Both `pack.go` and `search.go` guard RRF accumulation with `if (isSem && entry.hasSem) || (!isSem && entry.hasFTS) { return }` so each canonical `VikingURI` receives at most one RRF increment per channel (at its best rank).
3. **Hardened `ProjectScopedTargetURIs` + Unified Filtering:**
   - Reject ASCII control chars (`r < 0x20 || r == 0x7f`) via `hasASCIIControl` and multi-segment `/` in `projectID` (after trimming whitespace and outer slashes), falling back to `openviking.ProjectPrefixURI("default")`.
   - For each requested URI: trim ASCII spaces only (`strings.Trim(raw, " ")`) so embedded or trailing tabs/control chars are rejected; reject empty, control-char, or `//`-suffixed strings; validate via `openviking.ValidateResourceURI`; require `clean == prefixTrimmed || strings.HasPrefix(clean, prefix)`; preserve single trailing `/` if requested; deduplicate; fall back to `[]string{prefix}` if none survive.
   - Compute `effectiveTargets` once in `pack.go` (`effectiveTargetURIs()`) and `search.go` (`normalizeSearchOptions`) and pass that exact slice to BOTH `FindScoped` and post-retrieval `matchesTargetURIs`.

### 4. ADR Selection Parity and Byte Budgeting (`internal/contextpack/pack.go`)

- Keep `main`'s `Request` fields (`TicketKey`, `C4Ref`, `C4Refs`), `GetTask` fallback (`taskRec.TicketKey`, `taskRec.ProjectKey`), `selectRelevantADRs`, and `buildADRC4Candidates` intact.
- In `attachRelevantADRs`, run `boundADRsToBudget(adrs, remaining)` against `remaining = maxBytes - out.TotalBytes`:
  - Each ADR costs `len(adr.Title) + len(adr.BodyMD)`.
  - If `len(adr.Title) > remaining`: skip ADR.
  - Let `bodyBudget = remaining - len(adr.Title)`. If `len(adr.BodyMD) > bodyBudget`: truncate `adr.BodyMD` via `truncateUTF8(adr.BodyMD, bodyBudget)` if `bodyBudget >= 128`, otherwise skip ADR.
  - Accumulate accepted ADR bytes into `out.TotalBytes` and stop when `remaining <= 0`.

### 5. Function Decomposition (<= 120 LOC Erosion Budget)

- `pack.go`: `packAssembler` with methods `tryAdd`, `addPinnedMaterials`, `addTeamDecisions`, `expandRelations`, `effectiveTargetURIs`, `fetchRetrievalHits`, `addHybridSearchMaterials`, `applyArchitectureAndBudget`, `attachRelevantADRs`, plus helpers `boundADRsToBudget`, `selectRelevantADRs`, `buildADRC4Candidates`, `classifyRetrievalReason`, `resolveSemanticHitMaterial`.
- `search.go`: `normalizeSearchOptions`, `buildSearchMaterialIndex`, `fetchHybridSearchHits`, `mergeAndRankSearchHits`.
- `pack_arch_l1.go`: `repoMatchesProject`, `filterAndSortProjectRepos`, `collectNeighborRepos`, `appendArchRepoSection`, `appendArchContainers`, `appendArchComponents`.

## Code Map

- `internal/contextpack/layered_budget.go` -- add `fitMaterialToLayer`, `hasASCIIControl`, monotonic L2->L1->L0->truncate degradation, and hardened `ProjectScopedTargetURIs`.
- `internal/contextpack/pack.go` -- decompose `Assemble` into `packAssembler` helpers (`<= 120 LOC`), emit `"hybrid"` reason, deduplicate RRF per canonical URI, unify `effectiveTargetURIs`, preserve `selectRelevantADRs`/`GetTask` fallback, and enforce ADR byte budgeting in `attachRelevantADRs` / `boundADRsToBudget`.
- `internal/contextpack/search.go` -- decompose `HybridSearch` into `<= 120 LOC` helpers, unify `ProjectScopedTargetURIs` in `normalizeSearchOptions`, reuse `resolveSemanticHitMaterial` and `classifyRetrievalReason`, and deduplicate RRF per canonical URI.
- `internal/contextpack/pack_arch_l1.go` -- enforce strict `ProjectID` isolation in `repoMatchesProject` and decompose `buildC4L1ArchitectureOverview` into `<= 120 LOC` helpers.
- `internal/contextpack/layered_budget_test.go` -- unit tests for progressive monotonic degradation (`l2->l1`, `l0`, `Overview`/`BodyText` UTF-8 truncation, `l0` never upgrading to `l1`, skip `< 128B`) and hardened `ProjectScopedTargetURIs` (traversal, control chars, multi-segment `projectID`).
- `internal/contextpack/layered_wiring_test.go` -- fix `TestAssemblePhasePathScopeLayeredBudgetAndADRs` (`ProjectID: "proj-pay"`), add cross-project C4 exclusion test, hybrid reason test, sidecar RRF dedup test, ADR byte accounting/truncation test, and traversal fallback survival test for `Assemble` and `HybridSearch`.
- `internal/contextpack/pack_test.go` -- update dual-hit material expected `Reason` to `"hybrid"` and keep `TestAssembleADRsByTicketKeyAndC4Ref` passing.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (2026-12-11): `intent_gap=0, bad_spec=0, patch=3 (2 medium, 1 low), defer=0, reject=0`. Addressed: (1) preserved legacy-URI materials matched via `Provenance["project_id"]` when `TargetURIs`/`TargetURI` is empty by passing `ProjectScopedTargetURIs` to `FindScoped` while passing `nil` to post-retrieval `matchesTargetURIs` unless caller supplied explicit target URIs (`pack.go`, `search.go`); (2) checked `hasASCIIControl(projectID)` before trimming in `ProjectScopedTargetURIs` (`layered_budget.go`) and trimmed only ASCII spaces on `opts.TargetURI` when `ProjectID != ""` in `normalizeSearchOptions` (`search.go`) so leading/trailing `\t`/`\n`/`\r` trigger safe fallback; (3) added regression tests for leading/trailing control chars in `projectID`/`TargetURI`, legacy-URI `Provenance["project_id"]` preservation, and empty-`ProjectID` `repoMatchesProject` rejection (`layered_budget_test.go`, `layered_wiring_test.go`).

## Verification Strategy

### Scenario -> Test Mapping

| OpenSpec Scenario | Automated Test / Check |
| --- | --- |
| Oversized L2 material degrades cleanly to L1 Overview within layer quota | `TestLayeredBudgetDegradesL2ToL1Overview` (`layered_budget_test.go`) |
| Material exceeding L1 Overview degrades to L0 Abstract or UTF-8 truncated body when remaining is at least 128 bytes | `TestLayeredBudgetDegradesToL0AndUTF8Truncation` (`layered_budget_test.go`) |
| L0 material never upgrades to L1 Overview during layered budget degradation | `TestLayeredBudgetMonotonicL0NeverUpgradesToL1` (`layered_budget_test.go`) |
| Oversized material is skipped when remaining layer budget is below 128 bytes | `TestLayeredBudgetSkipsWhenRemainingBelow128` (`layered_budget_test.go`) |
| Assemble assigns hybrid reason when a material hits both FTS and semantic channels | `TestAssembleAssignsHybridReason` (`layered_wiring_test.go`), `TestAssembleMergesPinnedTeamFTSAndSemanticWithBudget` (`pack_test.go`) |
| Duplicate semantic direct and sidecar hits do not double-boost RRF score | `TestSemanticSidecarHitsDoNotDoubleBoostRRF` (`layered_wiring_test.go`) |
| ProjectScopedTargetURIs rejects traversal, control characters, malformed URIs, and multi-segment projectIDs | `TestProjectScopedTargetURIsRejectsTraversalAndMalformed` (`layered_budget_test.go`) |
| Assemble and HybridSearch apply unified fallback target URIs to both FindScoped and post-retrieval filtering | `TestAssembleAndHybridSearchFallbackWhenTargetURIsOnlyTraversal` (`layered_wiring_test.go`) |
| Assemble preserves TicketKey, C4Ref, and GetTask fallback ADR matching under project isolation | `TestAssembleADRsByTicketKeyAndC4Ref` (`pack_test.go`) |
| Assemble accounts for ADR bytes and truncates or omits oversized ADR bodies within maxBytes | `TestAssembleADRByteAccountingAndTruncation` (`layered_wiring_test.go`) |
| Project-scoped repository reserves C4 L1 ArchitectureOverview in L0 | `TestAssemblePhasePathScopeLayeredBudgetAndADRs` (`layered_wiring_test.go`) |
| Cross-project repository is excluded from C4 L1 ArchitectureOverview even when RepoName matches | `TestAssembleExcludesCrossProjectRepoFromC4Overview` (`layered_wiring_test.go`) |
| Modified internal/contextpack production files pass 120 LOC and clone ratio erosion checks | `ctx agent arch check --dir .` + `make check` |
