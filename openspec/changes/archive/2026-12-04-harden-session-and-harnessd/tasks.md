# Задачи: надежная привязка спецификации сессии, сохранение MCP-учетных данных и жизненный цикл локального harnessd

- [x] 1. Сохранить `.context/materials/` в `harness.MaterializeContext` при `PreserveMaterials=true` и пустом `Materials`, добавить модульные тесты в `internal/harness/`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 2. Добавить обнаружение архивных изменений, однозначную автоперепривязку, fail-closed ошибку при неоднозначности, `UpdateWorktreePhaseWithSpec`, `ClearArchivedSpecBinding` и сохранение материалов в `internal/ctxclient/worktree.go` с тестами в `internal/ctxclient/ctxclient_test.go`.
  - Проверка: `go test -race ./internal/ctxclient/...`
- [x] 3. Добавить флаг `--spec` и вывод `approved` в `ctx worktree phase`, а также очистку архивной привязки в `ctx spec archive` (`cmd/ctx/main.go`) с CLI-тестами в `cmd/ctx/`.
  - Проверка: `go test -race ./cmd/ctx/...`
- [x] 4. Заменить `os.Stat` на живую проверку сокета `IsHarnessDaemonReachable` и сохранение MCP-заголовков авторизации в `internal/ctxclient/chat.go` с тестами в `internal/ctxclient/ctxclient_test.go`.
  - Проверка: `go test -race ./internal/ctxclient/...`
- [x] 5. Обновить цель `agent` в `Makefile` для автоподъема локального `harnessd` при наличии хуков (сохраняя `make agent-status` read-only) и актуализировать `README.md`.
  - Проверка: `make agent-status` и smoke-тест `make agent` на изолированном сокете
- [x] 6. Выполнить полный `make check` и проверку `go test ./cmd/harness-hook/...`, затем заархивировать изменение.
  - Проверка: `make check` и `go test ./cmd/harness-hook/...`
