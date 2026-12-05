# Задачи: Единый интерфейс агента через CLI ctx

## Фаза 1: Реализация в ctxclient и CLI ctx

- [x] **1.1 Добавить `ResolveLocalToken` (loopback-only) и `BuildBrief` в `internal/ctxclient/`**
  - Создать `internal/ctxclient/token.go` и `internal/ctxclient/brief.go`.
- [x] **1.2 Добавить команды `ctx brief`, `ctx pack`, `ctx spec get`, `ctx proposal create`, `ctx check` в `cmd/ctx/main.go`**
  - Подключить `ResolveLocalToken` в `cli.client()`.

## Фаза 2: Обновление harnessd и step-file навыка

- [x] **2.1 Перевести строку инструментов в `internal/harness/engine.go` на единый `CLI (ctx): ...`**
- [x] **2.2 Обновить `.agents/skills/sdd-harness/{SKILL.md,step-01..step-05}` на работу исключительно через `ctx`**

## Фаза 3: Тестирование и публикация

- [x] **3.1 Добавить модульные тесты в `internal/ctxclient/`, `cmd/ctx/main_test.go` и `internal/harness/harness_test.go`**
- [x] **3.2 Прогнать `make check`, `go test -race -count=1 ./cmd/harness-hook/...`, архивировать, закоммитить, пересобрать и проверить `ctx brief` / `ctx pack` вживую**
