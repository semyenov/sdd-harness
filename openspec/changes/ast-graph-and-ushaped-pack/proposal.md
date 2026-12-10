# Proposal: Go AST Symbol Graph in Discover and U-Shaped Ordering in Context Pack

## Motivation

1. `ctx agent discover` currently reports languages, build manifests, entrypoints, and top-level modules, but lacks a structural map of exported Go symbols (interfaces, structs, types, and top-level functions) per package. Without a compact symbol index, agents must open many files just to locate key abstractions and entry functions.
2. `contextpack.Assemble` (`ctx agent pack`) currently emits materials in strictly descending priority order. Large Language Models suffer from the "Lost in the Middle" / Context Rot effect: items placed in the middle of a prompt receive lower attention than items at the beginning and the very end.

## Scope

- Add a lightweight pure-Go `go/ast` symbol extractor to `internal/openspec` (`DiscoverRepository`) that populates `DiscoverReport.SymbolGraph` with exported Go symbols per package under strict package and per-package limits.
- Add deterministic U-shaped ordering (`OrderUShaped`) to `internal/contextpack` (`Assemble`) so the highest-relevance artifacts sit at the beginning and very end of `Response.Materials`, while lower-priority summaries (such as L0 items) sit in the middle.
- Add unit tests covering AST extraction, limits, and U-shaped ordering.

## Non-Goals

- Cross-language AST parsing (only pure-Go `go/ast` is in scope).
- Full call-graph or type-checker (`go/types`) analysis.
- Changing external HTTP/MCP schemas beyond additive fields (`DiscoverReport.SymbolGraph`).
