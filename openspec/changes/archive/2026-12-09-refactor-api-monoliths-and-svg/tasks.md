# Tasks: refactor-api-monoliths-and-svg

## Phase 1: Implementation

- [x] **1.1 Decompose `internal/api/task_mail.go`**
  - Split into `task_mail.go`, `task_mail_messages.go`, `task_mail_maintainers.go`, `task_mail_inbox.go`, and `task_mail_helpers.go` with each file <= 600 lines and zero behavior/contract changes.
- [x] **1.2 Decompose `internal/api/action_pages.go`**
  - Split into `action_pages.go`, `action_pages_respond.go`, and `action_pages_ssr.go` with each file <= 600 lines and zero behavior/contract changes.
- [x] **1.3 Fix C1/C2 SVG container description wrapping**
  - Add `wrapSVGText` in `internal/api/architecture_svg.go` and render 1-2 `<tspan>` lines (<= 58 runes per line) with dynamic container height and badge Y-offset.
- [x] **1.4 Add automated tests and verify**
  - Add C2 SVG description wrapping test in `internal/api/architecture_svg_test.go`.
  - Format with `gofmt -s -w` and verify with `go vet ./...`, `go test -race -count=1 ./internal/api/...`, `ctx agent arch check`, and `ctx agent spec validate`.
