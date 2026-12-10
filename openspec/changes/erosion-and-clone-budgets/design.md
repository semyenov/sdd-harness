# Design: Erosion and Clone Fitness Budgets

## Overview

`CheckErosionBudgets(dir string, cfg ErosionBudgetConfig) (ErosionReport, error)` performs two deterministic, pure-Go static analyses over non-test `.go` files under `cmd/` and `internal/`.

## Configuration and Defaults

```go
const (
    DefaultMaxFunctionLOC         = 120
    DefaultMinDuplicateBlockLines = 8
    DefaultMaxCloneRatio          = 0.15
)

type ErosionBudgetConfig struct {
    MaxFunctionLOC         int     `json:"max_function_loc"`
    MinDuplicateBlockLines int     `json:"min_duplicate_block_lines"`
    MaxCloneRatio          float64 `json:"max_clone_ratio"`
}
```

Zero or negative values fall back to the defaults (`120`, `8`, `0.15`).

## Report Data Model

- `OversizedFunction`: `File`, `Name`, `StartLine`, `EndLine`, `Lines`
- `DuplicateLocation`: `File`, `StartLine`, `EndLine`
- `DuplicateBlock`: `Hash`, `Lines`, `Occurrences []DuplicateLocation`
- `ErosionReport`:
  - `CheckedFiles int`
  - `CheckedFunctions int`
  - `TotalNormalizedLines int`
  - `DuplicatedLines int`
  - `CloneRatio float64`
  - `MaxFunctionLOC int`
  - `MinDuplicateBlockLines int`
  - `MaxCloneRatio float64`
  - `OversizedFunctions []OversizedFunction`
  - `DuplicateBlocks []DuplicateBlock`
  - `Warnings []string`
  - `Passed bool`

## Algorithms

### 1. Function LOC Analysis (`go/ast`)
- Walk `cmd/` and `internal/` in deterministic lexicographical order, skipping `*_test.go` and missing root directories.
- Parse each file with `go/parser.ParseFile(fset, path, src, 0)`.
- For each `*ast.FuncDecl`, compute `startLine = fset.Position(fn.Pos()).Line` and `endLine = fset.Position(fn.End()).Line`, and `lines = endLine - startLine + 1`.
- Format receiver methods as `(RecvType).MethodName` for clarity.
- If `lines > maxFunctionLOC`, append to `OversizedFunctions` and emit a warning.
- Sort `OversizedFunctions` deterministically by `(File, StartLine, Name)`.

### 2. Sliding-Window Clone Detection
- For each production `.go` file, normalize lines:
  - Strip `//` line comments and trim leading/trailing whitespace.
  - Collapse internal whitespace runs to single spaces.
  - Ignore empty lines and trivial boilerplate lines (`package ...`, `import`, `(`, `)`, `{`, `}`).
  - Retain each normalized line with its original 1-based line number.
- Slide a window of size `W = MinDuplicateBlockLines` over each file's normalized lines.
- Hash each window with SHA-256 (`hex.EncodeToString(sum[:8])` for compact deterministic fingerprint).
- Record all `(fileIdx, windowStartIdx, origStartLine, origEndLine)` occurrences per hash.
- A hash is a duplicate if it has `>= 2` non-overlapping occurrences (either across different files or non-overlapping line ranges within the same file).
- Mark every normalized line index covered by any duplicate window occurrence as duplicated; compute `CloneRatio = float64(duplicatedLines) / float64(totalNormalizedLines)` (or `0` when `totalNormalizedLines == 0`).
- Sort `DuplicateBlocks` deterministically by `(Hash, first occurrence File, StartLine)`.
- If `CloneRatio > MaxCloneRatio`, emit a warning.
- `Passed` is `len(OversizedFunctions) == 0 && CloneRatio <= MaxCloneRatio`.
