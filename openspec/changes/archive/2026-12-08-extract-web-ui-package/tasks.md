# Tasks: extract-web-ui-package

- [x] 1. Создать пакет `internal/web` (`markdown.go`, `assets.go`, `web_test.go`)
- [x] 2. Перевести `internal/api/markdown_render.go` и `internal/api/ui_assets.go` на делегирование в `internal/web`
- [x] 3. Прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/web/... ./internal/api/...` и `ctx agent spec validate`
