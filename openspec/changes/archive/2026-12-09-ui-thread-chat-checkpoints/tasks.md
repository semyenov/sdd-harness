# Tasks: ui-thread-chat-checkpoints

## Phase 1: Implementation

- [x] **1.1 Add unified chronological timeline view model in `internal/api/page_templates.go` and `internal/api/thread_page.go`**
  - Add `threadTimelineItemView` and `Timeline` field to `threadPageView`.
  - Merge visible `ActionPage` checkpoints and `TaskMessage` entries sorted ascending by `CreatedAt` with filtering for `view=all`, `view=docs`, and `view=messages`.
- [x] **1.2 Render unified chat feed with compact checkpoint cards in `internal/api/templates/thread.html`**
  - Replace separate `#task-docs` and `#task-messages` blocks with a single chronological `#task-messages` feed.
  - Render checkpoints as compact chat items with gate badge, author + agent badge, timestamp, title, status, one-line response summary, and direct `Открыть ->` link to `/pages/{id}` without inline document body expansion.
  - Preserve strict CSP (no inline `style="..."`, no `http://`).
- [x] **1.3 Update and add automated tests and verify**
  - Add tests for chronological ordering, compact checkpoint card rendering, and `view=all`/`docs`/`messages` filtering.
  - Run `go vet ./...`, `go test -race ./internal/api/...`, and `ctx agent arch check`.
