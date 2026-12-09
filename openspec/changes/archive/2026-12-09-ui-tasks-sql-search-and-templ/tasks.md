# Tasks: ui-tasks-sql-search-and-templ

## Phase 1: Store Filtering Before Pagination

- [x] **1.1 Extend `TaskFilter` and `ListTasks` in `MemoryStore` and `PGStore`**
  - Add `Statuses` and `Offset` to `store.TaskFilter` and expand `Query` matching across task fields and actor names before applying `Offset`/`Limit`.
- [x] **1.2 Scope `ActionPageFilter` and `TaskMessageFilter` by `TaskIDs`**
  - Support `TaskIDs` in `ListActionPages` and `ListTaskMessages` (both memory and Postgres) with ACL enforcement preserved.

## Phase 2: Migrate `/tasks` to `templ` and Single-Source HTMX Partial

- [x] **2.1 Create `internal/api/views/tasks.templ` and generate `tasks_templ.go`**
  - Implement `TasksPage`, `TasksListPartial`, `TasksListSection`, `TasksTabs`, and `TasksClearSearch` without importing `internal/api`.
- [x] **2.2 Update `internal/api/tasks_page.go` and clean up legacy `tasks.html`**
  - Pass status and query filters into `ListTasks`, scope action pages and messages by visible `taskIDs`, render full `TasksPage` or partial `TasksListPartial` for HTMX list requests, and remove `tasks.html` and `tasksPageTmpl`.

## Phase 3: Verification

- [x] **3.1 Add automated tests in `internal/api/ui_tasks_templ_test.go` and verify**
  - Cover all OpenSpec scenarios and run `go vet ./...`, `go test -race -count=1 ./internal/store/... ./internal/api/...`, `ctx agent arch check`, and `ctx agent spec validate`.
