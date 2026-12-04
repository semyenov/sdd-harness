# Задачи: Сборка контекста задачи

- [x] **1.1 Добавить семантический метод OpenViking `Find` и гибридный `POST /api/v1/context/pack` + MCP `sdd_get_context_pack`**
  - Обновить `internal/openviking/client.go`, `internal/api/server.go` и `internal/mcp/server.go`.
  - Верификация: `go test -race ./internal/openviking/... ./internal/api/...`
- [x] **1.2 Автоматически подключать конфигурации MCP для локальных `agy`, `codex` и `pigo` в `internal/ctxclient/chat.go`**
  - Записывать исключенные из git конфигурации MCP с правами `0600` рядом с хуками.
  - Верификация: `go test -race ./internal/ctxclient/...`
- [x] **1.3 Заполнять `.context/materials/` из гибридного пакета контекста в `PrepareWorktree`, `SyncWorktreeContext` и `UpdateWorktreePhase`**
  - Добавить метод клиента `BuildContextPack` и автоматическое извлечение запроса из спецификации/ветки/`proposal.md`.
  - Верификация: `go test -race ./internal/ctxclient/...`
- [x] **1.4 Обогатить ориентацию `SessionStart` и Just-in-Time поиск по ID тикетов в `BeforeTurn` в `internal/harness/`**
  - Выводить открытые пункты `tasks.md`, индекс `.context/materials/`, подсказки MCP и ограниченный поиск тикетов <= 150 ms.
  - Верификация: `go test -race ./internal/harness/... ./cmd/harness-hook/...`
- [x] **1.5 Полная верификация, быстрая перезагрузка `control-plane` и живые smoke-проверки**
  - Верификация: `make spec-validate && make test && make build && make reload-cp`
