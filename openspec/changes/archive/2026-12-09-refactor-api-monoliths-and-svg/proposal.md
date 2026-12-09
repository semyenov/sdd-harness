# Proposal: refactor-api-monoliths-and-svg

## Why

Two core files in `internal/api` have grown into large monoliths: `task_mail.go` (1724 lines) and `action_pages.go` (1273 lines), combining route registration, DTO definitions, business logic, unified inbox aggregation, SSR rendering, and helper functions in single files. This makes navigation, code review, and maintenance harder.

Additionally, `internal/api/architecture_svg.go` renders container descriptions in C1/C2 SVG diagrams as a single line truncated at 82 characters. Because the container box inner width is ~372 px (~58-60 characters per line), descriptions longer than ~60 characters overflow past the right border of the container rectangle.

## What Changes

- Decompose `internal/api/task_mail.go` into focused files by responsibility (`task_mail.go`, `task_mail_messages.go`, `task_mail_maintainers.go`, `task_mail_inbox.go`, `task_mail_helpers.go`), each under 600 lines, without changing any HTTP/OpenAPI contracts, function signatures, or runtime behavior.
- Decompose `internal/api/action_pages.go` into focused files by responsibility (`action_pages.go`, `action_pages_respond.go`, `action_pages_ssr.go`), each under 600 lines, without changing any HTTP/OpenAPI contracts, function signatures, or runtime behavior.
- Update `internal/api/architecture_svg.go` so C1/C2 container descriptions wrap cleanly into 1-2 `<tspan>` lines (at most 58 runes per line, up to ~115 runes total with `...` truncation on the second line) and adjust container height and exposed-contract badge Y coordinates so wrapped descriptions never overlap badges or overflow the container box.
- Add automated test coverage in `internal/api/architecture_svg_test.go` verifying `<tspan>` line wrapping, line length bounds (<= 60 runes), and adjusted layout for long container descriptions in C1/C2 SVG.

## Boundaries & Constraints

- **Always:** Preserve all existing HTTP routes, Huma OpenAPI schemas, ACL rules, fail-closed security scanning, SHA-256 checks, and SSR output behavior for `task_mail` and `action_pages`.
- **Ask First:** Any change to public API contracts, database schema, or unrelated packages.
- **Never:** Modify files outside `openspec/changes/refactor-api-monoliths-and-svg/` and the targeted `internal/api/{task_mail*,action_pages*,architecture_svg*}` files.

## Non-Goals

- Changing runtime behavior, endpoints, or data models of task mail, unified inbox, maintainers, or action pages.
- Refactoring C3 or Landscape SVG layouts beyond preserving their existing behavior.
- Modifying packages outside `internal/api`.
