# Capability: god-files-decomposition

## ADDED Requirements

### Requirement: Decomposition of Oversized C4 Trace Engine in internal/openspec
The oversized production file `internal/openspec/c4_trace.go` (2,314 lines) MUST be decomposed into four cohesive, single-responsibility files within package `openspec` -- `c4_trace.go` (public DTOs, validators, entrypoints), `c4_trace_snapshot.go` (worktree and Git revision snapshot loaders), `c4_trace_index.go` (Go AST index, symbol/route/DI lookups, ownership resolution), and `c4_trace_graph.go` (C1-to-C4 trace graph builder and AST helpers) -- with zero exported API or runtime behavioral changes. Every resulting `c4_trace*.go` file MUST contain strictly fewer than 1000 lines, and every newly created or decomposed helper function MUST contain at most 120 lines.

#### Scenario: All decomposed c4_trace files stay below 1000 lines and helpers stay within 120 lines
- **GIVEN** the decomposed production files `internal/openspec/c4_trace.go`, `internal/openspec/c4_trace_snapshot.go`, `internal/openspec/c4_trace_index.go`, and `internal/openspec/c4_trace_graph.go`
- **WHEN** line counts of each file and of each newly created or decomposed helper function are measured via Go AST/line inspection
- **THEN** every `c4_trace*.go` file has strictly fewer than 1000 lines
- **AND** every newly created or decomposed helper function has at most 120 lines

#### Scenario: Full behavioral and architectural parity after c4_trace decomposition
- **GIVEN** the existing `internal/openspec/c4_trace_test.go` test suite and `openspec/architecture.yaml` C3 boundary manifest
- **WHEN** `go test -race ./internal/openspec/...` and `ctx agent arch check --dir .` are executed
- **THEN** all existing tests pass without weakening assertions or changing exported signatures
- **AND** `ctx agent arch check --dir .` passes with zero violations and no cyclic imports
