# Задачи: Неймспейс `ctx agent` и эргономика SDD-цикла

## Фаза 1: Операции `ctxclient` и CLI `ctx agent`

- [x] **1.1 Добавить `FinishChange`, `CleanReviewDiff` и `BehindMain`/`WebUIURL` в `internal/ctxclient/`**
- [x] **1.2 Реализовать дерево подкоманд `ctx agent` в `cmd/ctx/agent_cmd.go` и подключить в `cmd/ctx/main.go`**

## Фаза 2: Багфиксы и политика `harnessd`

- [x] **2.1 Починить очистку `SpecSlug` в `refreshSessionFromDisk`, добавить UI-инструменты в `isOrchestrationTool` и блокировку TTY-команд в `PolicyEngine`**
- [x] **2.2 Обновить подсказку `buildGuidanceBlock` на `CLI (ctx agent): ...`**

## Фаза 3: Навык, тесты и публикация

- [x] **3.1 Обновить все 7 файлов `.agents/skills/sdd-harness/` на команды `ctx agent ...`**
- [x] **3.2 Добавить модульные тесты, выполнить `make check`, `go test -race -count=1 ./cmd/harness-hook/...`, архивировать, закоммитить, пересобрать и проверить вживую**
