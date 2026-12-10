# Specification: God-Files Decomposition and Harness Modularization

## ADDED Requirements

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
