# Design: ui-tasks-sql-search-and-templ

## Architecture

- **Store layer (`internal/store`)**:
  - Extend `TaskFilter` with `Statuses []contracts.TaskStatus` and `Offset int` while keeping existing `Status` and `Limit` fields backward compatible.
  - Align `TaskFilter.Query` in `MemoryStore.ListTasks` and `PGStore.ListTasks` to perform literal case-insensitive substring matching (escaping SQL LIKE wildcards `%`, `_`, `\`) across `id`, `ticket_key`, `change_slug`, `spec_slug`, `title`, `description`, `created_by`, creator actor `name`, `assignee_actor_id`, and assignee actor `name`, strictly before applying `Offset` and `Limit`.
  - Extend `ActionPageFilter` and `TaskMessageFilter` with `TaskIDs []string` in both `MemoryStore` and `PGStore` so callers can fetch ACL-filtered action pages and messages scoped to a specific set of visible task UUIDs.
- **View layer (`internal/api/views`)**:
  - Add `internal/api/views/tasks.templ` defining `TaskOverviewItem`, `TasksPageData`, `TasksPage`, `TasksListPartial`, `TasksListSection`, `TasksTabs`, and `TasksClearSearch`.
  - Keep `internal/api/views` decoupled from `internal/api` (zero imports of `internal/api`).
  - Compose `TasksPage` with `BaseLayout` (`ActiveNav: "tasks"`), preserving all existing DOM IDs (`#tasks-region`, `#tasks-tabs`, `#tasks-clear-search`, `#tasks-list-wrap`), classes, `data-utc`, HTMX attributes, and badges.
  - Generate `internal/api/views/tasks_templ.go` via `go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate -path internal/api/views`.
- **Handler layer (`internal/api/tasks_page.go`, `internal/api/page_templates.go`)**:
  - Map UI status filter (`all`, `active`, `in_review`, `done`, `todo`, `in_progress`, `archived`) to `store.TaskFilter.Statuses` and pass trimmed `q` as `store.TaskFilter.Query` before `Limit: 200`.
  - Query `ListActionPages`, `ListTaskMessages`, and `ListWorkflows` scoped to the visible `taskIDs` with `EnforceACL: true`, deriving `openVisiblePages` directly from the scoped action pages for active agent lease enrichment.
  - Detect partial HTMX list requests (`HX-Request: true`, not `HX-Boosted: true`, `HX-Target` equal to `tasks-list-wrap` or `#tasks-list-wrap`) and render `views.TasksListPartial(data)` without building the full page layout or navigation shell; render `views.TasksPage(data, uiAssets.viewPaths())` for full page and boosted requests.
  - Remove `internal/api/templates/tasks.html`, `tasksPageTmpl`, `taskOverviewItemView`, and `tasksOverviewPageView` from `internal/api/page_templates.go`.

## Code Map

- `internal/store/interface.go` -- add `Statuses` and `Offset` to `TaskFilter`.
- `internal/store/tasks_sessions_memory.go` -- filter by `Statuses`, expanded `Query` (including actor names), and `Offset`/`Limit` before pagination.
- `internal/store/tasks_sessions_postgres.go` -- SQL filtering for `Statuses`, `LEFT JOIN actors` for `Query` before `LIMIT`/`OFFSET`.
- `internal/store/action_pages.go`, `action_pages_memory.go`, `action_pages_postgres.go` -- add `TaskIDs` filtering to `ActionPageFilter` and `ListActionPages`.
- `internal/store/task_mail.go`, `task_mail_memory.go`, `task_mail_postgres.go` -- add `TaskIDs` filtering to `TaskMessageFilter` and `ListTaskMessages`.
- `internal/api/views/tasks.templ` and `internal/api/views/tasks_templ.go` -- pure-Go `templ` components for `/tasks` full page and partial HTMX list fragment.
- `internal/api/tasks_page.go` -- store-level search/status filtering, scoped ACL page/message counting, and `templ` full/partial rendering.
- `internal/api/page_templates.go` -- remove `tasksPageTmpl` and legacy task overview structs.
- `internal/api/templates/tasks.html` -- remove obsolete HTML template.
- `internal/api/ui_tasks_templ_test.go` -- automated tests covering all OpenSpec scenarios.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Run `go vet ./...`.
- Run `go test -race -count=1 ./internal/store/... ./internal/api/...` including new tests in `internal/api/ui_tasks_templ_test.go` verifying search beyond 200 tasks, ACL-scoped counts, templ parity, XSS escaping, and HTMX partial vs full GET row parity.
- Run `ctx agent arch check` and `ctx agent spec validate`.
