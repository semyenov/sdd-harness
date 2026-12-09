# Tasks: fix-stop-hook-unmanaged-workspace

- [x] 1. Добавить проверку `isOpenSpecManagedWorkspace` в `Engine.handleStop` (`internal/harness/engine_hooks.go`), возвращая `DecisionAllow` (`unmanaged_workspace`) для каталогов без OpenSpec и `.ctx/session.json`.
- [x] 2. Добавить тесты в `internal/harness/stop_unmanaged_test.go` (неуправляемый каталог, управляемый каталог без `config.yaml`, валидный OpenSpec-каталог) и прогнать `go vet ./...`, `go test -race ./internal/harness/...`.
