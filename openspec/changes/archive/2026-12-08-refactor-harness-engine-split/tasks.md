# Tasks: refactor-harness-engine-split

- [x] 1. Вынести функции guidance/SessionStart/BeforeTurn в `internal/harness/engine_guidance.go`, обработчики PreTool/PostTool/Stop и activity-форматтеры в `internal/harness/engine_hooks.go`, а разрешение/привязку сессий в `internal/harness/engine_sessions.go`, оставив ядро в `internal/harness/engine.go`
- [x] 2. Прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/harness/...` и `ctx agent spec validate`
