# Задачи: FIFO-очередь маркеров аудита и команда ctx audit reconcile

- [x] 1. Заменить одиночный слот `pendingActions` на FIFO-очередь `pendingByTool` + `pendingByCall` в `internal/harness/engine.go` и добавить тест параллельных вызовов без `tool_call_id` в `internal/harness/reliability_daemon_test.go`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 2. Добавить `ListPendingMarkers` и штамп живой операторской сверки в `internal/harness/audit_spool.go` с тестом в `internal/harness/reliability_daemon_test.go`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 3. Добавить подкоманды `ctx audit status` и `ctx audit reconcile` в `cmd/ctx/main.go` с CLI-тестом в `cmd/ctx/main_test.go`.
  - Проверка: `go test -race ./cmd/ctx/...`
- [x] 4. Выполнить `make check`, заархивировать изменение, закоммитить, пересобрать хостовые и Linux/Docker-бинарники и контейнеры `control-plane` и `agent-host`.
  - Проверка: `make check`, `make build`, `make build-linux`, `docker compose ps`
