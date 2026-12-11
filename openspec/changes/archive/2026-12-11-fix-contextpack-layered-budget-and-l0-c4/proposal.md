---
wave: 3
owned_paths:
  - internal/contextpack/pack.go
  - internal/contextpack/layered_budget.go
  - internal/contextpack/search.go
  - internal/contextpack/pack_arch_l1.go
  - internal/contextpack/layered_wiring_test.go
  - internal/contextpack/layered_budget_test.go
  - internal/contextpack/pack_test.go
---
# Proposal: fix-contextpack-layered-budget-and-l0-c4

## Why

1. **L0 C4 `ArchitectureOverview` test regression on `main`:** Commit `d2b625db` (`feat(urls): apply sdd-101-unified-urls-wave1`) updated `UpsertRepository` to populate `rec.ProjectID` via `resolveRepositoryProjectAndSlug` (deriving `"org"` from `"org/payments"` when `ProjectID` is omitted). `TestAssemblePhasePathScopeLayeredBudgetAndADRs` (`layered_wiring_test.go:138-146`) omits `ProjectID: "proj-pay"` when upserting `org/payments` even though its ADR, materials, and `Assemble` request all target `ProjectID: "proj-pay"`. As a result, `repoMatchesProject` rejects the repo (`"org" != "proj-pay"`), leaving `resp.ArchitectureOverview == ""`. Meanwhile, `repoMatchesProject` still contains a legacy `scopedRepo == rec.RepoID` fallback branch for empty `rec.ProjectID` that weakens project isolation against mock/legacy stores.
2. **Layered budget drops instead of degrading:** `fillLayer` in `layered_budget.go` skips oversized candidates instead of monotonically degrading `BodyText` -> `Overview` (`l1`) -> `Abstract` (`l0`) -> `truncateUTF8` when `remaining >= 128`, and must never upgrade an `l0` item to `l1`.
3. **Missing `"hybrid"` reason in `Assemble`:** Candidates matched by both FTS and semantic channels are labeled `"fts"` instead of `"hybrid"`, diverging from `HybridSearch` and the `MaterialItem.Reason` contract.
4. **RRF double-boosting from duplicate/sidecar hits:** Direct hits and `.abstract.md` / `.overview.md` sidecar hits resolving to the same canonical `VikingURI` accumulate multiple RRF increments per channel in `pack.go` and `search.go`.
5. **Unvalidated `TargetURIs` and filter divergence:** `ProjectScopedTargetURIs` uses naive prefix matching without `openviking.ValidateResourceURI`, ASCII control-char rejection, or multi-segment `projectID` rejection, and `Assemble`/`HybridSearch` apply raw `TargetURIs` to post-retrieval `matchesTargetURIs` while sending fallback-scoped URIs to `FindScoped`.
6. **Unbudgeted `Response.ADRs`:** `Assemble` attaches ADRs selected via `selectRelevantADRs` without bounding `len(Title) + len(BodyMD)` against `maxBytes` or adding them to `Response.TotalBytes`.
7. **Oversized core functions:** `Assemble` (~392 LOC), `HybridSearch` (~205 LOC), and `buildC4L1ArchitectureOverview` (~168 LOC) exceed the `120 LOC` erosion budget.

## What Changes

- **Capability `openviking-and-context-pack`:**
  - Implement monotonic progressive tier degradation (`fitMaterialToLayer`) in `layered_budget.go` with post-degradation `TotalBytes` and `TierCounts` recomputation in `pack.go`.
  - Emit `Reason = "hybrid"` in `Assemble` when `hasFTS && hasSem` and update `pack_test.go` expectations.
  - Deduplicate FTS and semantic hits (including `.abstract.md` / `.overview.md` sidecars) per canonical `VikingURI` before RRF accumulation in `pack.go` and `search.go`.
  - Harden `ProjectScopedTargetURIs` (`openviking.ValidateResourceURI`, ASCII control-char and multi-segment `projectID` rejection) and unify effective target URI filtering for both `FindScoped` and post-retrieval `matchesTargetURIs`.
  - Preserve `main`'s `selectRelevantADRs` (`TicketKey`/`C4Ref`/`C4Refs`/`GetTask` fallback) while enforcing ADR byte accounting (`len(Title) + len(BodyMD)`) and UTF-8 truncation (`>= 128` bytes) so `Response.TotalBytes <= maxBytes`.
  - Keep strict `ProjectID` isolation in `repoMatchesProject` (`pack_arch_l1.go`) without `scopedRepo` cross-project bypass, fix `TestAssemblePhasePathScopeLayeredBudgetAndADRs` to register `org/payments` with `ProjectID: "proj-pay"`, and add a cross-project exclusion regression test.
- **Capability `erosion-budgets`:**
  - Decompose `Assemble`, `HybridSearch`, and `buildC4L1ArchitectureOverview` so every non-test function in modified `internal/contextpack/` files is `<= 120 LOC` and `CloneRatio <= 0.15`.

## Boundaries & Constraints

- **Always:** Preserve all exported signatures in `internal/contextpack`, `main`'s `selectRelevantADRs` (`TicketKey`, `C4Ref`, `C4Refs`, `GetTask` fallback), strict project isolation, UTF-8 validity, and `TotalBytes <= maxBytes`.
- **Ask First:** Any public API signature change, schema migration, or edits outside the 7 `owned_paths`.
- **Never:** Bypass SDD phase gates, weaken `ProjectID` isolation in `repoMatchesProject`, allow `l0 -> l1` tier upgrades, leak cross-project materials/ADRs/C4 architecture, or touch files outside `owned_paths`.

## Non-Goals

- Changes to `internal/store`, `internal/openviking`, HTTP/MCP endpoints, database migrations, or Web UI templates.
