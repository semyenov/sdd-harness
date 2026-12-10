# Specification: Pure-Go Tree-sitter (gotreesitter) Multi-Language AST

## ADDED Requirements

### Requirement: Pure-Go multi-language AST symbol extraction
`DiscoverRepository` SHALL extract public symbols and normalized imports for supported non-Go languages (Java, TypeScript/TSX, JavaScript/JSX, Python, Kotlin, Rust) using pure-Go `gotreesitter` without CGO, while continuing to use `go/ast` for Go files.

#### Scenario: Polyglot repository produces unified SymbolGraph
- **WHEN** `DiscoverRepository` scans a repository containing Go, Java, TypeScript, Python, Kotlin, and Rust source files
- **THEN** `DiscoverReport.SymbolGraph` contains deterministic `PackageSymbolIndex` entries for each language directory with `Language`, `Dir`, `Package`, sorted `Symbols`, and deduplicated `Imports`
- **AND** Go packages continue to be parsed via `go/ast` with identical symbol classification

#### Scenario: Private and test symbols are excluded
- **WHEN** a repository contains test files (`*Test.java`, `*.test.ts`, `test_*.py`, `*_test.rs`) and private declarations (`private` in Java/Kotlin, non-exported in TS/JS, `_`-prefixed in Python, non-`pub` in Rust)
- **THEN** test files and private declarations are excluded from `DiscoverReport.SymbolGraph`

### Requirement: Strict MIT-only grammar profile and CGO-free build
The Tree-sitter integration SHALL only register grammars with permissive licenses (MIT / Apache-2.0 / BSD) and SHALL compile with `CGO_ENABLED=0` into `cmd/ctx`.

#### Scenario: Grammar registry enforces permissive allowlist
- **WHEN** the supported grammar registry is inspected
- **THEN** every registered language belongs to the explicit permissive-license allowlist (no GPL/LGPL/AGPL grammars)
- **AND** `CGO_ENABLED=0 go build ./cmd/ctx` succeeds without a C toolchain

### Requirement: Performance bounds and graceful degradation
The multi-language AST extractor SHALL enforce file size and report cardinality limits, lazily initialize grammars, and gracefully skip malformed files without failing discovery.

#### Scenario: Oversized or malformed files do not break discovery
- **WHEN** `DiscoverRepository` encounters a source file exceeding `maxASTFileBytes` (512 KiB) or containing invalid syntax
- **THEN** the file is skipped without error or panic
- **AND** valid files in the same repository are still indexed in `SymbolGraph`

#### Scenario: Report limits and ctxignore are respected
- **WHEN** a repository has more than `maxASTPackagesInReport` directories, more than `maxASTSymbolsPerPackage` symbols per directory, or files matched by `.ctxignore`
- **THEN** `.ctxignore` paths are excluded from AST parsing
- **AND** `SymbolGraph` is deterministically sorted by symbol priority and capped to configured limits
