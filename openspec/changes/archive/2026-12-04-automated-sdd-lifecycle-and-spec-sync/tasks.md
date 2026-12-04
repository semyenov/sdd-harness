# Задачи: Автоматический сквозной цикл SDD и синхронизация спецификации от реализации

## Фаза 1: Единый расчет OpenSpec и защита от расхождения в harnessd

- [x] **1.1 Добавить `openspec.ChangeSpecBundle` и тесты**
  - Реализовать детерминированный расчет канонического тела и SHA-256 активного изменения в `internal/openspec/openspec.go`.
  - Перевести `resolveNamedLocalOpenSpec` в `internal/ctxclient/worktree.go` на `openspec.ChangeSpecBundle`.
- [x] **1.2 Исправить `fetchContextPack`, добавить обзор worktree и локальный drift в `harnessd`**
  - Исправить URL в `internal/harness/daemon.go` на `/api/v1/context/pack` и добавить fallback-запрос по `RepoName`.
  - Добавить `InspectLinkedWorktrees`, автоподгрузку пустых материалов на первом `BeforeTurn`, отображение связанных worktree/задач в `buildGuidanceBlock` (в пределах 1800 байт) и обнаружение `LOCAL SPEC CHANGED` на `BeforeTurn` и `Stop`.
- [x] **1.3 Исправить корреляцию вложенных worktree, закрытие маркеров и политику governance**
  - Добавить резервное закрытие маркеров вложенных сессий в `Engine.consumePendingAction` и распознавание `cd <nested>` / `git -C <nested>` в `findNestedSessionRootForTool`.
  - Добавить блокировку команд обхода governance (`ctx spec approve`, `ctx proposal approve/reject`, `ctx audit reconcile`) в `PolicyEngine`.

## Фаза 2: CLI `ctx`, единая архивация, `pi-go` и LaunchAgent

- [x] **2.1 Добавить `ctx spec repin`, `ctx worktree sync` и `NextStepRepinSpec`**
  - Реализовать `ctxclient.RepinLocalSpec`, шаг `NextStepRepinSpec` в `ComputeNextStep`/`InspectNextStep`, подкоманды `ctx spec repin` и `ctx worktree sync`.
- [x] **2.2 Унифицировать архивацию с гарантированной синхронизацией контекста**
  - Реализовать `ctxclient.ArchiveChange` (сохраняя `.context/materials/` при сбросе привязки и запуская `SyncSources` в `control-plane`) и подключить в `SpecArchiveCmd`, `NextStepArchiveChange` и `internal/tui/workbench/operations.go`.
- [x] **2.3 Обновить патч `pi-go`, `Makefile` (`LaunchAgent`) и общий навык `sdd-harness`**
  - Обновить `deploy/docker/patches/pigo-enforcing-hooks.patch`, чтобы `after_tool` передавал `args` вместе с `result` и `error`, пересобрать `pi-go`.
  - Добавить `scripts/launch-harnessd-local.sh` и установку macOS `LaunchAgent` в `Makefile` (`install-local`).
  - Обновить `.agents/skills/sdd-harness/SKILL.md` полным автоматическим сценарием и веткой обновления спецификации от реализации.

## Фаза 3: Тестирование, пересборка и проверка окружения

- [x] **3.1 Добавить и прогнать все модульные и интеграционные проверки**
  - Покрыть тестами все новые сценарии в `internal/openspec`, `internal/harness`, `internal/ctxclient`, `cmd/ctx`, `internal/tui/workbench`.
  - Выполнить `make check` и `go test -race ./cmd/harness-hook/...`.
- [x] **3.2 Пересобрать бинарники, `pi-go`, `LaunchAgent` и Docker-стек**
  - Выполнить `make install-local`, пересобрать `pi-go`, проверить `LaunchAgent`, `ctx audit status`, `make up-full-fast` и архивировать изменение OpenSpec.
