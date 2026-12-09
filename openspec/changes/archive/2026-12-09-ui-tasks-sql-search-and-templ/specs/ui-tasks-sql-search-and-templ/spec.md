# Capability: ui-tasks-sql-search-and-templ

## ADDED Requirements

### Requirement: Pre-Pagination Task Search and Status Filtering
The system SHALL pass normalized status filters and literal search queries into `store.TaskFilter` before applying pagination limits in `ListTasks`, matching case-insensitively across `id`, `ticket_key`, `change_slug`, `spec_slug`, `title`, `description`, `created_by`, `assignee_actor_id`, and creator/assignee actor display names in both `MemoryStore` and `PGStore`.

#### Scenario: Search finds a matching task beyond the first 200 records
- **GIVEN** more than 200 tasks exist in the store and an older task beyond position 200 has a unique ticket key, title, description, or participant name
- **WHEN** an authenticated user requests `GET /tasks?q=<needle>` (optionally combined with `status=<filter>`)
- **THEN** `ListTasks` applies the status and literal query filter before the 200-item page limit
- **AND** the response includes the matching task beyond position 200 while excluding non-matching tasks

#### Scenario: Status filter groups and literal query escaping work consistently in store
- **GIVEN** tasks across `todo`, `in_progress`, `in_review`, `done`, and `archived` statuses
- **WHEN** `ListTasks` is called with `Statuses` (such as `active` or `done` groups) or `Query` containing SQL wildcard characters (`_`, `%`)
- **THEN** only tasks whose status is in `Statuses` are returned before `Offset`/`Limit`
- **AND** literal wildcard characters in `Query` do not match arbitrary characters

### Requirement: ACL-Scoped Page and Message Counts for Visible Tasks
The system SHALL compute open action page counts, total action page counts, and task message counts on `/tasks` by querying `ListActionPages` and `ListTaskMessages` scoped to the visible filtered task IDs with `EnforceACL: true`.

#### Scenario: Visible filtered task beyond 200 records displays accurate ACL-filtered counts
- **GIVEN** a task beyond position 200 that has an open team action page, a restricted action page for another actor, and a visible task message
- **WHEN** a non-admin member searches for that task on `GET /tasks?q=<needle>`
- **THEN** the rendered task card reports accurate open page, total page, and message counts for the visible records
- **AND** restricted pages or messages inaccessible to the viewer are excluded from the counts

### Requirement: Pure-Go templ Rendering and Single-Source HTMX Partial for `/tasks`
The system SHALL render `GET /tasks` via `internal/api/views/tasks.templ` (composed with `BaseLayout`) without `internal/api/views` importing `internal/api`, remove `internal/api/templates/tasks.html` and `tasksPageTmpl`, and render the task list from a single `TasksListSection` component for both full page loads and partial HTMX requests (`HX-Request: true`, not `HX-Boosted: true`, targeting `#tasks-list-wrap`).

#### Scenario: Full GET /tasks renders templ page with DOM, CSP, and XSS parity
- **GIVEN** an authenticated user and tasks with untrusted characters in title or description
- **WHEN** `GET /tasks` is requested without partial HTMX target headers
- **THEN** the response returns `200 OK` with `Content-Security-Policy`, `Cache-Control: no-store`, `TopNav` with active `tasks` link, `#tasks-region`, `#tasks-tabs`, search form, `#tasks-list-wrap`, `data-utc` timestamps, zero inline `style="` attributes, and escaped untrusted text

#### Scenario: Partial HTMX request renders TasksListSection fragment matching full GET rows
- **GIVEN** an authenticated user and matching tasks for a filter/search query
- **WHEN** `GET /tasks?status=<filter>&q=<needle>` is requested with `HX-Request: true` and `HX-Target: tasks-list-wrap` (and without `HX-Boosted: true`)
- **THEN** the response returns `200 OK` containing `#tasks-list-wrap` with the exact same task list markup as the full `GET /tasks` response, plus `#tasks-tabs` and `#tasks-clear-search` for OOB updates
- **AND** the partial response omits the full document shell (`<!doctype html>`, `<header class="tg-topbar-wrap">`)
