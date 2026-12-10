# Tasks: UI Thread Page Templ Migration

- [x] Create OpenSpec change `ui-thread-page-templ-migration` (`proposal.md`, `design.md`, `tasks.md`, `specs/web-ui-and-design-system/spec.md`)
- [x] Implement `internal/api/views/thread.templ` using `BaseLayout`, `views/ui/card`, `views/ui/badge`, and `views/ui/button`
- [x] Generate `internal/api/views/thread_templ.go` via `templ generate`
- [x] Add `buildTaskThreadTemplData` in `internal/api/thread_page_view.go` and switch `/tasks/{id}` rendering to `views.ThreadPage`
- [x] Run `go vet ./internal/api/...` and `go test -race ./internal/api/...`
