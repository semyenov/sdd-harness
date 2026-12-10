# Tasks: UI Activity Hub and templUI Cleanup

- [x] Create OpenSpec proposal, design, tasks, and delta spec in `openspec/changes/ui-activity-hub-and-templui-cleanup/`
- [x] Consolidate `/timeline` and `/events` sidebar navigation into "Активность" in `internal/api/views/nav.templ`
- [x] Add unified Activity Hub tab switcher ("Вехи и решения" / "Аудит-лог") to `internal/api/views/timeline.templ` and `internal/api/views/events.templ`
- [x] Regenerate templ files (`go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate -path internal/api/views`)
- [x] Remove unused `internal/api/views/ui/*` packages and their unused JS files in `internal/api/templates/ui/*`
- [x] Add/update tests in `internal/api/` and verify with `go vet ./internal/api/...`, `go test -race ./internal/api/...`, and `go build ./...`
