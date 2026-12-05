# Задачи: fix-codex-hook-event-names

- [x] Исправить `hookEventName` на PascalCase-имена Codex CLI в `internal/adapters/codex/adapter.go`
- [x] Добавить тест `TestCodexHookSpecificOutputUsesNativeEventNames` в `internal/adapters/adapters_test.go`
- [x] Прогнать `go test -race -count=1 ./internal/adapters/... ./cmd/harness-hook/...`, пересобрать `make install-local` и проверить живой вывод `harness-hook --agent=codex`
