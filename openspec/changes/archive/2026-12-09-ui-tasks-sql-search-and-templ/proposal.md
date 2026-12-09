# Proposal: ui-tasks-sql-search-and-templ

## Why

The `/tasks` SSR page currently fetches the first 200 tasks via `ListTasks(Limit: 200)` without passing the status or search query to the store, then filters in memory. As a result, tasks beyond the first 200 records cannot be found by search or status filtering, and related action pages and messages are fetched globally rather than scoped to the visible filtered tasks. In addition, `/tasks` still uses a legacy `html/template` file (`internal/api/templates/tasks.html`) instead of the shared pure-Go `templ` layout (`internal/api/views`).

## What Changes

- Push task status and literal search query filtering into `store.TaskFilter` (`Statuses`, `Query`, `Offset`, `Limit`) in both `MemoryStore` and `PGStore` so filtering happens before pagination and matches `id`, `ticket_key`, `change_slug`, `spec_slug`, `title`, `description`, `created_by`, `assignee_actor_id`, and actor display names.
- Scope `ActionPageFilter` and `TaskMessageFilter` by `TaskIDs` in `MemoryStore` and `PGStore` so `/tasks` computes ACL-filtered open/total action page counts, message counts, and active agent waiting links for the visible filtered tasks without losing records beyond global limits.
- Migrate `/tasks` from `internal/api/templates/tasks.html` to `internal/api/views/tasks.templ` (and generated `internal/api/views/tasks_templ.go`) composed with `BaseLayout`, removing `tasks.html`, `tasksPageTmpl`, and dead `page_templates.go` task view structs.
- Extract a single-source `TasksListSection` component rendered both inside the full `GET /tasks` page and inside partial HTMX responses (`HX-Request: true` without `HX-Boosted: true` targeting `#tasks-list-wrap`), while preserving OOB updates for `#tasks-tabs` and `#tasks-clear-search`.

## Boundaries & Constraints

- **Always:** Preserve pure-Go `templ` architecture (`internal/api/views` must not import `internal/api`), fail-closed authentication before DB reads, ACL enforcement on action pages and messages, strict CSP with zero inline `style="..."` attributes, and backward compatibility with all existing `/tasks` UI tests.
- **Ask First:** Any breaking change to REST API contracts or database schema migrations requires explicit human confirmation.
- **Never:** Modify shared layout/CSS/JS files outside the `/tasks` and store boundary, bypass SDD phase gates, or leak restricted pages/messages to unauthorized viewers.

## Non-Goals

- Changing `/inbox`, `/agents`, `/t/{id}`, `/p/{id}`, `styles.css`, `layout.templ`, or `ui_enhance.js`.
- Adding database schema migrations or new HTTP routes.
