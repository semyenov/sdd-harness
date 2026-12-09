# Design: refactor-api-monoliths-and-svg

## Architecture

This change performs a behavior-preserving structural refactor of two monolithic files in `internal/api` and fixes text overflow in C1/C2 SVG container cards.

### 1. Decomposition of `internal/api/task_mail.go`

Split `task_mail.go` along clear responsibility boundaries within package `api` (no exported or unexported signature changes):
- `internal/api/task_mail.go`: DTO/input/output structs and `registerTaskMailRoutes` entry point.
- `internal/api/task_mail_messages.go`: handlers for posting task messages (including `draft_answer` L2 signoff page creation), listing task messages, and serving `/api/v1/inbox`.
- `internal/api/task_mail_maintainers.go`: route registration and handlers for `/api/v1/maintainers` (list, upsert, delete, resolve).
- `internal/api/task_mail_inbox.go`: `buildUnifiedInbox` aggregation across action pages, workflow reviews, and task messages.
- `internal/api/task_mail_helpers.go`: ACL checks (`canAccessTaskMail`, `canActorSeeEvent`, `collectRestrictedAudienceActors`, `actionPageActorIDs`), version/display/maintainer resolution helpers, and inbox filter/summary helpers.

### 2. Decomposition of `internal/api/action_pages.go`

Split `action_pages.go` along clear responsibility boundaries within package `api`:
- `internal/api/action_pages.go`: constants, per-page respond mutex map, Huma DTOs, `actionPageDraft`, and `registerActionPageRoutes` (create, get, close, list API routes plus HTML/POST route mounting).
- `internal/api/action_pages_respond.go`: `handleRespondActionPage` (decision persistence, SHA-256 verification, L3 escalation, annotations, draft sanitization, error responses) and validation/scanning helpers.
- `internal/api/action_pages_ssr.go`: `handleGetActionPageHTML`, `actionPageRenderView`, `buildActionPageView`, and `renderHTML`.

### 3. C1/C2 SVG Container Description Wrapping (`internal/api/architecture_svg.go`)

Add a pure helper `wrapSVGText(s string, maxLineRunes, maxLines int) []string`:
- Normalizes newlines/tabs and collapses extra whitespace.
- Wraps words greedily so each line has at most `maxLineRunes` (58) runes; hard-splits any single word longer than `maxLineRunes`.
- Caps output at `maxLines` (2); if remaining text exists beyond line 2, truncates the second line with `...` so its total length remains <= `maxLineRunes` (58 runes, strictly <= 60).
- In `renderC2SVG`:
  - Computes `descLines := wrapSVGText(c.Description, 58, 2)` for each container in both the boundary height calculation pass and the SVG rendering pass.
  - Adds `extraDescH := max(0, len(descLines)-1) * 15` to the container height `h`.
  - Renders `<text class="tg-svg-desc" x="%d" y="%d">` with one `<tspan x="%d" dy="%d">` per line (`dy="0"` for line 0, `dy="15"` for line 1), HTML-escaping each line.
  - Shifts exposed contract pills `exY` down by `extraDescH` (`cy + 62 + extraDescH`) so pills never overlap the second line of description.

## Code Map

- `internal/api/task_mail.go` -- DTOs and top-level `registerTaskMailRoutes`.
- `internal/api/task_mail_messages.go` -- message posting, listing, draft-answer signoff creation, and inbox route handler.
- `internal/api/task_mail_maintainers.go` -- maintainer CRUD and resolution routes.
- `internal/api/task_mail_inbox.go` -- unified inbox aggregation (`buildUnifiedInbox`).
- `internal/api/task_mail_helpers.go` -- task mail ACL, workflow, maintainer, and inbox helpers.
- `internal/api/action_pages.go` -- action page types, lock helper, and CRUD route registration.
- `internal/api/action_pages_respond.go` -- action page response processing, SHA-256/L3/annotation validation, and error rendering helpers.
- `internal/api/action_pages_ssr.go` -- `/p/{id}` SSR handler, view builder, and `renderHTML`.
- `internal/api/architecture_svg.go` -- `wrapSVGText` helper and C1/C2 container multi-line `<tspan>` rendering with dynamic height/badge positioning.
- `internal/api/architecture_svg_test.go` -- unit/HTTP test verifying C2 SVG wrapping (`<tspan>` and line rune count <= 60) for long container descriptions.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/api/...` (covers all existing task mail, action page, and SVG tests plus new C2 SVG wrapping test)
- `ctx agent arch check`
- `ctx agent spec validate --change refactor-api-monoliths-and-svg`
- Verify line count of each resulting file from `task_mail*` and `action_pages*` is <= 600 lines.
