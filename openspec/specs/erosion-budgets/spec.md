# Erosion Budgets Specification

## Requirements

### Requirement: Go AST function LOC budget

`CheckErosionBudgets` SHALL inspect all non-test `.go` files under `cmd/` and `internal/` using `go/parser` and `go/ast`, and report any function whose line count exceeds `MaxFunctionLOC` (default `120`) in `OversizedFunctions` with a corresponding warning.

#### Scenario: Functions within LOC budget pass without warnings
- GIVEN a Go repository under `cmd/` and `internal/` where all non-test functions have at most 120 lines
- AND there are no duplicate code blocks exceeding `MaxCloneRatio`
- WHEN `CheckErosionBudgets` runs with default configuration
- THEN `Passed` is `true`
- AND `OversizedFunctions` is empty
- AND `Warnings` is empty

#### Scenario: Oversized function fails LOC budget and emits warning
- GIVEN a Go repository with a non-test function in `internal/` exceeding `MaxFunctionLOC`
- WHEN `CheckErosionBudgets` runs on the repository
- THEN `Passed` is `false`
- AND `OversizedFunctions` contains an entry with the file path, function name, line range, and exact line count
- AND `Warnings` contains a message referencing the oversized function

#### Scenario: Test files are excluded from erosion budgets
- GIVEN a Go repository where only `*_test.go` files contain functions exceeding `MaxFunctionLOC` or duplicated blocks
- WHEN `CheckErosionBudgets` runs on the repository
- THEN `Passed` is `true`
- AND `OversizedFunctions` and `DuplicateBlocks` are empty

### Requirement: Deterministic sliding-window clone ratio budget

`CheckErosionBudgets` SHALL compute a deterministic `CloneRatio` across non-test `.go` files under `cmd/` and `internal/` using a sliding-window hash of normalized code lines with window size `MinDuplicateBlockLines` (default `8`), and fail the budget when `CloneRatio` exceeds `MaxCloneRatio` (default `0.15`).

#### Scenario: Duplicated code blocks exceeding clone ratio fail budget
- GIVEN a Go repository with repeated normalized code blocks of at least `MinDuplicateBlockLines` lines across `internal/` files such that `CloneRatio` exceeds `MaxCloneRatio`
- WHEN `CheckErosionBudgets` runs on the repository
- THEN `Passed` is `false`
- AND `CloneRatio` is greater than `MaxCloneRatio`
- AND `DuplicateBlocks` lists the duplicated block hashes and their file/line locations
- AND `Warnings` contains a clone ratio budget warning

#### Scenario: Repeated runs produce deterministic results
- GIVEN a Go repository with both oversized functions and duplicate blocks
- WHEN `CheckErosionBudgets` runs twice with the same configuration
- THEN both `ErosionReport` results are identical in `CloneRatio`, `OversizedFunctions`, `DuplicateBlocks`, and `Warnings`

### Requirement: ContextPack core functions stay within the 120 LOC erosion budget
`Assemble` (`internal/contextpack/pack.go`), `HybridSearch` (`internal/contextpack/search.go`), `buildC4L1ArchitectureOverview` (`internal/contextpack/pack_arch_l1.go`), and all helpers across modified non-test files in `internal/contextpack/` SHALL be decomposed into cohesive functions of at most 120 LOC each while keeping `CloneRatio <= 0.15` and preserving all exported signatures and runtime behavior.

#### Scenario: Modified internal/contextpack production files pass 120 LOC and clone ratio erosion checks
- **GIVEN** the refactored `pack.go`, `layered_budget.go`, `search.go`, and `pack_arch_l1.go` in `internal/contextpack/`
- **WHEN** `ctx agent arch check --dir .` evaluates Go AST function LOC and clone-ratio erosion budgets
- **THEN** no non-test function in the modified `internal/contextpack/` files exceeds 120 LOC and `CloneRatio` remains within budget
