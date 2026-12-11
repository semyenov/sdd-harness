# Specification: God-Files Decomposition and Harness Modularization

## Requirements

### Requirement: Pure-Go Embedded JS Bundle Assembly
The web UI enhancement script MUST be authored as modular vanilla JavaScript files under `internal/api/templates/ui/` and assembled deterministically into the `/assets/ui_enhance.<hash>.js` asset in pure Go using `go:embed`, without Node.js, external bundlers, or SPA frameworks.

#### Scenario: Deterministic bundle assembly and content-addressed serving
- **WHEN** the server initializes UI assets via `go:embed`
- **THEN** all modules in `internal/api/templates/ui/` are concatenated in deterministic order into a single `ui_enhance` JavaScript asset
- **AND** the asset is served at `/assets/ui_enhance.<sha256-prefix>.js` with `Content-Type: application/javascript; charset=utf-8`
- **AND** the assembled bundle contains no `innerHTML` assignments and preserves all existing DOM, SSE, Command Palette, Inbox Triage, Inline Annotation, and Notification Center behaviors.

#### Scenario: Each JS module remains bounded in size
- **WHEN** line counts of files under `internal/api/templates/ui/` are measured
- **THEN** every `.js` module file contains strictly fewer than 1000 lines.

### Requirement: Decomposition of Oversized Go Production Files
Hand-written Go production files in `internal/api/`, `internal/contextpack/`, and `internal/harness/` that previously exceeded 1000 lines (`thread_page.go`, `decision_actions.go`, `server.go`, `pack.go`, `recovery_cursor.go`) MUST be split into cohesive, single-responsibility files within their respective packages without altering external HTTP, CLI, or Go API contracts.

#### Scenario: No hand-written production file exceeds 1000 lines
- **WHEN** line counts are measured across non-generated, non-test `.go` and `.js` files in `cmd/` and `internal/`
- **THEN** none of the decomposed files (`thread_page*.go`, `decision_*.go`, `proposals_page.go`, `server.go`, `routes_*.go`, `pack*.go`, `recovery_*.go`, `templates/ui/*.js`) exceeds 1000 lines.

#### Scenario: Full behavioral parity across decomposed packages
- **WHEN** `go test -race ./internal/api/... ./internal/contextpack/... ./internal/harness/...` is executed
- **THEN** all existing unit and integration tests pass without weakening assertions or modifying external API contracts.

### Requirement: Modular Subpackages in internal/harness
Pure, self-contained concerns within `internal/harness` (event notice formatting/sanitization and recovery cursor/snapshot persistence) MUST be extracted into dedicated internal subpackages (`internal/harness/notice` and `internal/harness/cursor`) while preserving full backward compatibility of the `internal/harness` package API.

#### Scenario: Notice formatting and cursor persistence are independently testable
- **WHEN** `go test -race ./internal/harness/notice/... ./internal/harness/cursor/...` is executed
- **THEN** notice formatting/sanitization and atomic cursor checkpoint persistence pass unit tests without requiring a running `Daemon` instance.

#### Scenario: Architecture boundaries remain valid
- **WHEN** `ctx agent arch check --dir .` is executed after modularization
- **THEN** the architecture check completes with zero errors and no cyclic imports.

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
