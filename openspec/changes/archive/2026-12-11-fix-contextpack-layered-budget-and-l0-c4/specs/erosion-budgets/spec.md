# Capability: erosion-budgets

## ADDED Requirements

### Requirement: ContextPack core functions stay within the 120 LOC erosion budget
`Assemble` (`internal/contextpack/pack.go`), `HybridSearch` (`internal/contextpack/search.go`), `buildC4L1ArchitectureOverview` (`internal/contextpack/pack_arch_l1.go`), and all helpers across modified non-test files in `internal/contextpack/` SHALL be decomposed into cohesive functions of at most 120 LOC each while keeping `CloneRatio <= 0.15` and preserving all exported signatures and runtime behavior.

#### Scenario: Modified internal/contextpack production files pass 120 LOC and clone ratio erosion checks
- **GIVEN** the refactored `pack.go`, `layered_budget.go`, `search.go`, and `pack_arch_l1.go` in `internal/contextpack/`
- **WHEN** `ctx agent arch check --dir .` evaluates Go AST function LOC and clone-ratio erosion budgets
- **THEN** no non-test function in the modified `internal/contextpack/` files exceeds 120 LOC and `CloneRatio` remains within budget
