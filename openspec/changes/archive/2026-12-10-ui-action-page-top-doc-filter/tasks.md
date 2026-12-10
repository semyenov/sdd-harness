# Tasks: Top Document Filter Bar on Action Pages (/pages/{id})

- [x] 1. Add a horizontal document filter/tab bar above `.ctx-body` in `internal/api/views/action_page.templ` for all `DocSections` + `Все` and regenerate `action_page_templ.go`.
- [x] 2. Update `internal/api/templates/ui/60_doc_ui.js` so all `[data-doc-tabs]` instances on `/pages/{id}` stay synchronized when switching tabs.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
