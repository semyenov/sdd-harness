# Proposal: Erosion and Clone Fitness Budgets (SDD-54)

## Problem Statement

As the codebase evolves through automated and human contributions, two forms of structural erosion commonly accumulate:
1. Monolithic functions that grow beyond reasonable readability and maintainability limits.
2. Copy-pasted code blocks across production files that increase maintenance burden and bug propagation risk.

Currently, `internal/openspec` checks file-level line budgets (`LegibilityReport`), but has no pure-Go AST function-length budget or deterministic clone-ratio budget.

## Proposed Solution

Add a pure-Go erosion and clone fitness analyzer in `internal/openspec/erosion_fitness.go`:
- `CheckErosionBudgets(dir string, cfg ErosionBudgetConfig) (ErosionReport, error)`
- Function LOC budget (`MaxFunctionLOC`, default `120`): scans non-test `.go` files in `cmd/` and `internal/` via `go/parser` and `go/ast`, reporting functions exceeding the limit in `OversizedFunctions`.
- Duplicate clone ratio budget (`MinDuplicateBlockLines`, default `8`; `MaxCloneRatio`, default `0.15`): runs a deterministic sliding-window hash over normalized code lines across production `.go` files in `cmd/` and `internal/`, computing `CloneRatio` and reporting `DuplicateBlocks`.
- Returns `Passed bool` (`true` when no oversized functions and `CloneRatio <= MaxCloneRatio`) and human-readable `Warnings`.

## Scope

- `openspec/changes/erosion-and-clone-budgets/`
- `internal/openspec/erosion_fitness.go`
- `internal/openspec/erosion_fitness_test.go`

## Non-Goals

- External static analysis binaries or non-Go runtimes.
- Analyzing `*_test.go` files or directories outside `cmd/` and `internal/`.
