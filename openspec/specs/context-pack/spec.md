# Capability: context-pack

Delta specification for Go AST symbol graph extraction in `ctx agent discover` and U-shaped ordering in `ctx agent pack`.

## Requirements

### Requirement: Pure-Go AST symbol graph in repository discovery
`openspec.DiscoverRepository` SHALL extract exported Go symbols (`interface`, `struct`, `type`, and top-level `func`) per package using Go stdlib `go/ast` and `go/parser` without invoking external tools. Test files (`*_test.go`), ignored directories, and files with syntax errors MUST be skipped safely. The resulting `DiscoverReport.SymbolGraph` MUST be deterministically sorted and bounded by hard limits on both the number of packages (`<= 25`) and symbols per package (`<= 15`). `FormatDiscoverMarkdown` SHALL render the symbol graph when present.

#### Scenario: Extracting exported Go symbols per package
- **GIVEN** a Go repository containing packages with exported interfaces, structs, types, top-level functions, unexported identifiers, and `_test.go` files
- **WHEN** `DiscoverRepository` runs on the repository root
- **THEN** `DiscoverReport.SymbolGraph` includes each package directory with its exported symbols classified as `interface`, `struct`, `type`, or `func`
- **AND** unexported identifiers and symbols from `_test.go` files are excluded

#### Scenario: Enforcing hard limits on AST symbol graph size
- **GIVEN** a Go repository containing more than 25 packages or a package with more than 15 exported symbols
- **WHEN** `DiscoverRepository` runs on the repository root
- **THEN** `DiscoverReport.SymbolGraph` contains at most 25 packages and at most 15 symbols per package
- **AND** interfaces and structs are prioritized ahead of generic types and functions in deterministic order

### Requirement: U-shaped ordering of Context Pack materials
`contextpack.Assemble` SHALL apply deterministic U-shaped ordering (`contextpack.OrderUShaped`) to the selected `Response.Materials` slice to mitigate the Lost in the Middle effect. The highest-relevance items (top-1 and top-2) MUST be placed at index `0` (start) and index `len(Materials)-1` (end), while lower-priority items such as L0 summaries MUST be placed in the middle of the slice.

#### Scenario: Highest-relevance items at edges and L0 summaries in the middle
- **GIVEN** a Context Pack with 5 selected materials spanning pinned L2, team decision L2, hybrid L1, and lower-priority L0 summaries
- **WHEN** `contextpack.OrderUShaped` (or `contextpack.Assemble`) orders the materials
- **THEN** the top-1 material is placed at index `0` and the top-2 material is placed at index `len(Materials)-1`
- **AND** the lowest-priority L0 summary is placed in the middle of the resulting slice

#### Scenario: Deterministic stability for small packs
- **GIVEN** a Context Pack with 0, 1, or 2 materials
- **WHEN** `contextpack.OrderUShaped` orders the materials
- **THEN** the relative order of top-1 and top-2 is preserved without dropping or duplicating items

### Requirement: Query-gated team decision injection in Context Pack
`contextpack.Assemble` SHALL NOT unconditionally inject up to 3 arbitrary active `team_decision` materials before hybrid search when a non-empty search `query` is present. When `query != ""`, `ZoneTeam` decisions SHALL enter the pack only when matched by pinned URIs, relations, or hybrid search (Postgres FTS / OpenViking semantic). When `query == ""` and `IncludeTeamDecisions` is enabled, `contextpack.Assemble` SHALL retain fallback injection of up to 3 active `team_decision` materials.

#### Scenario: Non-empty query excludes unrelated team decisions
- **GIVEN** active `ZoneTeam` decisions unrelated to `"postgres migrations"` and an active `ZoneConfirmed` spec matching `"postgres migrations"`
- **WHEN** `contextpack.Assemble` is called with `Query: "postgres migrations"` and `IncludeTeamDecisions: true`
- **THEN** the unrelated `ZoneTeam` decisions are NOT injected with `Reason: "team_decision"`
- **AND** the matching `ZoneConfirmed` spec is returned in `Response.Materials`

#### Scenario: Empty query retains fallback team decisions
- **GIVEN** active `ZoneTeam` decisions and no search query (`Query: ""` and no `SpecSlug`)
- **WHEN** `contextpack.Assemble` is called with `IncludeTeamDecisions: true`
- **THEN** up to 3 active `ZoneTeam` decisions are included with `Reason: "team_decision"`
