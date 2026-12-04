# Задачи: корректное разрешение SDD-сессии для вложенных worktree

- [x] 1. Обновить `resolveSession`, `findNearestSessionRoot` и выбор целевого вложенного worktree в `internal/harness/engine.go`, добавить тесты в `internal/harness/harness_test.go`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 2. Выполнить `make check`, заархивировать изменение, закоммитить, пересобрать `./bin/` и перезапустить локальный `harnessd`.
  - Проверка: `make check`, `make build`, живая проверка `harness-hook` для `.worktrees/feat-redesign-ctx-tui/openspec/...`
