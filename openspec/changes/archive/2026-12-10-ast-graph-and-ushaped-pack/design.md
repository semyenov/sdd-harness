# Design: Go AST Symbol Graph and U-Shaped Context Pack

## 1. Go AST Symbol Graph in `internal/openspec`

- File: `internal/openspec/discover_ast.go`, wired into `DiscoverRepository` and `FormatDiscoverMarkdown` in `internal/openspec/discover.go`.
- Uses only Go stdlib (`go/ast`, `go/parser`, `go/token`).
- During `DiscoverRepository`, non-test `.go` files (excluding `_test.go`, ignored/meta directories, and secret filenames) are parsed with `parser.ParseFile`. Parse errors on individual files are skipped safely so broken files do not fail discovery.
- Extracted exported symbols (`ast.IsExported`):
  - `interface` (`*ast.InterfaceType`)
  - `struct` (`*ast.StructType`)
  - `type` (other exported `TypeSpec`)
  - `func` (top-level exported `FuncDecl` with `Recv == nil`)
- Deterministic ordering and hard bounds:
  - Within each package, symbols are deduplicated and sorted by kind priority (`interface` < `struct` < `type` < `func`), then alphabetically by `Name`, capped at `maxASTSymbolsPerPackage = 15`.
  - Packages with at least one exported symbol are sorted by descending symbol count, then alphabetically by relative `Dir`, capped at `maxASTPackagesInReport = 25`.
- `FormatDiscoverMarkdown` renders a compact `## Go AST Symbol Graph` section when `SymbolGraph` is non-empty.

## 2. U-Shaped Ordering in `internal/contextpack`

- Function: `OrderUShaped(items []MaterialItem) []MaterialItem` in `internal/contextpack/pack.go`, invoked at the end of `Assemble` after budget-bounded selection completes.
- Ranking before U-placement (stable sort, descending relevance):
  1. Effective priority weight combining `Reason` (`pinned` > `team_decision` > `hybrid`/`fts`/`semantic` > `related`) and `Tier` (`l2` > `l1` > `l0`).
  2. `Score` descending.
  3. Original selection order preserved for ties.
- U-placement algorithm for ranked list `r[0..n-1]`:
  - For `n <= 2`, return a copy as-is (`r[0]` at start, `r[1]` at end).
  - For `n > 2`, place even ranks (`0, 2, 4, ...`) from the front (`left = 0, 1, ...`) and odd ranks (`1, 3, 5, ...`) from the back (`right = n-1, n-2, ...`).
  - Example for `[r0, r1, r2, r3, r4]`: result is `[r0, r2, r4, r3, r1]`.
  - `r0` (top-1) is at index `0`, `r1` (top-2) is at index `n-1`, and the lowest-priority items (e.g. L0 summaries) land in the middle.
