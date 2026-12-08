# Tasks: fix-harness-session-race

- [x] 1. Проверить все места чтения/записи полей `SessionBinding` в `internal/harness/engine*.go`, возвращать безопасную копию из `resolveSession` и синхронизировать мутации кеша под `e.mu`
- [x] 2. Прогнать `go build ./...`, `go vet ./...`, `go test -race -count=3 ./internal/harness/...` и `ctx agent spec validate`
