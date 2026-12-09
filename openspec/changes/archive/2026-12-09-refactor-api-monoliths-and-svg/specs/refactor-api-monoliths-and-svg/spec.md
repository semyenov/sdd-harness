# Capability: refactor-api-monoliths-and-svg

## ADDED Requirements

### Requirement: Modular API File Boundaries
The system SHALL organize `internal/api` task mail and action page implementations into focused files by responsibility so that no file produced by decomposing `task_mail.go` or `action_pages.go` exceeds 600 lines, while preserving all HTTP routes, OpenAPI contracts, ACL checks, and runtime behavior.

#### Scenario: Task mail and action page routes preserve behavior after decomposition
- **GIVEN** `internal/api/task_mail.go` and `internal/api/action_pages.go` are split into focused responsibility files
- **WHEN** `go test -race -count=1 ./internal/api/...` and `ctx agent arch check` are executed
- **THEN** all existing API, ACL, SHA-256, L2/L3 gate, and SSR tests pass without regression and every split file is at most 600 lines

### Requirement: C1/C2 SVG Container Description Wrapping
The system SHALL wrap container descriptions in C1/C2 architecture SVG diagrams into 1 to 2 `<tspan>` lines with at most 58 runes per line (truncating overflow on the second line with `...` while keeping line length within 58 runes) and SHALL adjust container box height and exposed-contract badge vertical offsets so wrapped text does not overflow the container boundary or overlap badges.

#### Scenario: Long container description wraps cleanly into two tspan lines
- **GIVEN** a repository architecture manifest containing a container with a description longer than 80 characters and at least one exposed contract
- **WHEN** `renderC2SVG` or `GET /architecture` renders the C1/C2 SVG diagram
- **THEN** the container description is rendered inside `<text class="tg-svg-desc">` with two `<tspan>` elements, each `<tspan>` has at most 60 runes, and exposed contract pills are positioned below the second line without overlapping it
