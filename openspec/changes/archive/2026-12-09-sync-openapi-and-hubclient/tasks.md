# Tasks: Синхронизация `api/openapi.json` и `internal/hubclient` (`sync-openapi-and-hubclient`)

- [x] 1. Запустить `make gen-hubclient` в worktree для обновления `api/openapi.json` и `internal/hubclient`.
- [x] 2. Проверить `TestExportOpenAPI30`, `go test -race ./internal/hubclient/...`, `go vet ./...`, `ctx agent spec validate` и `ctx agent arch check`.
