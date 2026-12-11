# Tasks: fix-contextpack-layered-budget-and-l0-c4

## Phase 1: Layered Budget Degradation and TargetURI Hardening

- [x] **1.1 Implement monotonic tier degradation in `layered_budget.go`** (`internal/contextpack/layered_budget.go`)
  - Add `fitMaterialToLayer` degrading `BodyText` -> `Overview` (`l1`) -> `Abstract` (`l0`) -> `truncateUTF8` when `remaining >= 128`, skipping below 128 bytes, and never upgrading an `l0` item to `l1`.
- [x] **1.2 Harden `ProjectScopedTargetURIs` in `layered_budget.go`** (`internal/contextpack/layered_budget.go`)
  - Validate target URIs with `openviking.ValidateResourceURI`, reject ASCII control chars (`< 0x20`, `0x7f`), `//`-suffixes, traversal segments, and multi-segment `/` `projectID` (falling back to `"default"`), preserving single trailing slashes and falling back to `[]string{prefix}`.

## Phase 2: ContextPack Assembly, HybridSearch, and C4 L1 Decomposition

- [x] **2.1 Refactor `Assemble` and harmonize ADR selection + byte budgeting** (`internal/contextpack/pack.go`)
  - Decompose `Assemble` into `packAssembler` stage helpers each `<= 120 LOC` and shared `classifyRetrievalReason` / `resolveSemanticHitMaterial`.
  - Emit `Reason = "hybrid"` when `hasFTS && hasSem` and deduplicate per-channel canonical `VikingURI` before RRF score accumulation.
  - Apply `effectiveTargetURIs()` consistently to both `FindScoped` and post-retrieval `matchesTargetURIs`.
  - Recompute `TotalBytes` and `TierCounts` after `ApplyLayeredBudget`.
  - Preserve `selectRelevantADRs` (`TicketKey`/`C4Ref`/`C4Refs`/`GetTask` fallback) and add `boundADRsToBudget` so ADR bytes (`len(Title) + len(BodyMD)`) are accounted in `TotalBytes`, truncated with `truncateUTF8` when `remaining - len(Title) >= 128`, or omitted so `TotalBytes <= maxBytes`.
- [x] **2.2 Refactor `HybridSearch` with unified target filtering and RRF dedup** (`internal/contextpack/search.go`)
  - Decompose `HybridSearch` into `<= 120 LOC` helpers, compute project-scoped `targets` in `normalizeSearchOptions` for both `FindScoped` and `matchesTargetURIs`, and reuse `resolveSemanticHitMaterial` / `classifyRetrievalReason` with per-channel canonical URI RRF dedup.
- [x] **2.3 Harden `repoMatchesProject` and decompose `buildC4L1ArchitectureOverview`** (`internal/contextpack/pack_arch_l1.go`)
  - Enforce strict `ProjectID` isolation in `repoMatchesProject` without `scopedRepo` cross-project bypass and extract repo-filtering, neighbor-collection, repo-section, C2, and C3 helpers each `<= 120 LOC`.

## Phase 3: Tests and Verification

- [x] **3.1 Add unit tests for monotonic tier degradation and hardened `ProjectScopedTargetURIs`** (`internal/contextpack/layered_budget_test.go`)
  - Cover L2->L1, L0/UTF-8 truncation, monotonic `l0` (no upgrade to `l1`), skip below 128B, and traversal/control-char/multi-segment `projectID` rejection.
- [x] **3.2 Fix `TestAssemblePhasePathScopeLayeredBudgetAndADRs` and add wiring tests** (`internal/contextpack/layered_wiring_test.go`, `internal/contextpack/pack_test.go`)
  - Set `ProjectID: "proj-pay"` in `TestAssemblePhasePathScopeLayeredBudgetAndADRs`, add `TestAssembleExcludesCrossProjectRepoFromC4Overview`, `TestAssembleAssignsHybridReason`, `TestSemanticSidecarHitsDoNotDoubleBoostRRF`, `TestAssembleADRByteAccountingAndTruncation`, `TestAssembleAndHybridSearchFallbackWhenTargetURIsOnlyTraversal`, and align `pack_test.go` dual-hit `Reason` to `"hybrid"`.
- [x] **3.3 Run full verification**
  - Run `go test -race -v ./internal/contextpack/...`, `make check`, and `ctx agent arch check --dir .`.
