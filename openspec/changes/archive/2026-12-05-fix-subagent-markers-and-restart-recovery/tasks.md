# Задачи: Маркеры оркестрационных вызовов и восстановление после рестарта harnessd

## Фаза 1: Реализация

- [x] **1.1 Добавить `isOrchestrationTool` и пропуск маркера для `subagent`/`invoke_subagent`**
  - Обновить `internal/harness/policy.go` и `internal/harness/engine.go`.
- [x] **1.2 Добавить `ToolCallID`, `MatchPendingMarker` и снятие стартовой блокировки при закрытии маркера**
  - Обновить `internal/harness/audit_spool.go` и `internal/harness/engine.go`.
- [x] **1.3 Добавить модульные тесты в `internal/harness/reliability_daemon_test.go`**

## Фаза 2: Верификация и публикация

- [x] **2.1 Выполнить `make check` и `go test -race -count=1 ./cmd/harness-hook/...`**
- [x] **2.2 Архивировать изменение, закоммитить в `main`, выполнить `make install-local`, `make up-full-fast` и `ctx sync`**
