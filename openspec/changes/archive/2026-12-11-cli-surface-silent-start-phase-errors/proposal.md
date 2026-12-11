---
owned_paths:
  - cmd/ctx/worktree_audit_cmd.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/core_cmd.go
  - cmd/ctx/main_test.go
  - cmd/ctx/agent_task_binding_test.go
  - internal/ctxclient/worktree.go
  - internal/ctxclient/workflow.go
  - internal/ctxclient/workflow_test.go
  - internal/ctxclient/ctxclient_test.go
---
# Proposal: Устранение тихих ошибок в ctx agent start и ctx agent phase

Основание: утвержденное командное предложение `dbc90c93-fd3f-4abe-9076-6c28cf9b6eb6`.

## Why

В клиентской CLI-поверхности (`cmd/ctx`) и локальной оркестрации SDD-процесса (`internal/ctxclient`) присутствуют две тихие ошибки, которые скрывают проблемы до более поздних этапов работы агента и разработчика:

1. **Тихий переход в `phase implement` без утвержденной спецификации (`cmd/ctx/worktree_audit_cmd.go:49-77`, `internal/ctxclient/worktree.go`):**
   Команда `ctx agent phase implement` (а также `ctx worktree phase implement`, использующая тот же обработчик `WorktreePhaseCmd.Run`) записывает `phase=implement` в `.ctx/session.json` и `.ctx/brief.md`, отправляет события синхронизации этапа задачи, lease heartbeat и L0-заметку в CTX Hub, выводит в `stdout` подтверждение обновления фазы и лишь затем печатает предупреждение в `stderr`, завершаясь с кодом `0`, даже когда `SpecApproved == false`, `SpecSlug == ""` или `SpecSHA256 == ""`. В результате на следующем же ходе модели CTX Daemon блокирует работу по fail-closed правилу отсутствия утвержденной спецификации, что приводит к потерянным ходам агента и поврежденному состоянию локальной сессии.

2. **Тихое проглатывание ошибок синхронизации задач CTX Hub в `StartFeature` (`internal/ctxclient/workflow.go:480-611`):**
   При создании нового worktree через `ctx agent start` или `ctx start` функция `StartFeature`:
   - полностью игнорирует ошибку вызова `client.PatchTask` (`_, _ = client.PatchTask(taskCtx, taskID, patch)`), а также ошибки `ResolveProjectTask` и `GetTask` при явном указании `--ticket`;
   - молча отбрасывает ошибку вызова `client.CreateTask` после успешного `ListTasksByChangeSlug` (когда CTX Hub доступен и авторизован, но отклонил создание задачи);
   - не отражает ошибки синхронизации задачи при недоступности CTX Hub в результате `StartFeatureResult` и выводе CLI, скрывая рассинхронизацию локального worktree и задач в CTX Hub.

Устранение этих тихих ошибок обеспечивает fail-fast диагностику на границе CLI, сохраняет чистоту локального состояния при отказе и делает состояние задач в CTX Hub предсказуемым.

## What Changes

1. **Fail-fast валидация утвержденной спецификации при переходе в `phase implement` (`internal/ctxclient/worktree.go`, `cmd/ctx/worktree_audit_cmd.go`):**
   - Добавить в `internal/ctxclient/worktree.go` опциональный режим строгой проверки при обновлении фазы (`PhaseUpdateOptions{Spec, RequireApprovedSpec}` / `UpdateWorktreePhaseWithOptions`), проверяющий инвариант `SpecApproved && SpecSlug != "" && SpecSHA256 != ""` для `phase == implement` **до** материализации `.ctx/brief.md` и сохранения `.ctx/session.json`.
   - Перевести `WorktreePhaseCmd.Run` (`cmd/ctx/worktree_audit_cmd.go`, обслуживающий `ctx agent phase` и `ctx worktree phase`) на строгий режим `RequireApprovedSpec: true`, чтобы переход в `implement` без утвержденной спецификации завершался ошибкой (ненулевой код возврата) без изменения `.ctx/session.json`/`.ctx/brief.md` и без побочных вызовов CTX Hub (`SyncTaskStage`, `SyncWorktreeLeaseState`, L0-заметка).
   - Удалить устаревшее post-hoc предупреждение о неутвержденной фазе `implement` с кодом возврата `0` в `WorktreePhaseCmd.Run`.

2. **Устранение тихих ошибок синхронизации задач в `StartFeature` (`internal/ctxclient/workflow.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`):**
   - При явном `--ticket`: обрабатывать ошибки `ResolveProjectTask`, `GetTask` и `PatchTask` (а также отсутствие настроенного URL CTX Hub) в режиме fail-fast с полным откатом созданного worktree и локальной ветки `feat/<slug>` через `rollbackStart()` и возвратом явной диагностической ошибки.
   - В ветке без `--ticket`: после успешного `ListTasksByChangeSlug` обрабатывать ошибку или пустой идентификатор от `CreateTask` в режиме fail-fast с откатом worktree и ветки `feat/<slug>` через `rollbackStart()` и возвратом явной диагностической ошибки.
   - Сохранить работоспособность офлайн-старта без `--ticket`, когда CTX Hub не настроен (`client == nil || BaseURL == ""`) или недоступен на этапе `ListTasksByChangeSlug`: в случае ошибки `ListTasksByChangeSlug` фиксировать диагностику в новом поле `StartFeatureResult.SyncError` (`json:"sync_error,omitempty"`) и выводить предупреждение в `cli.stderr()` в `AgentStartCmd.Run` и `StartCmd.Run`.

3. **Автоматизированные герметичные тесты (`cmd/ctx/`, `internal/ctxclient/`):**
   - Покрыть все позитивные, негативные и пограничные сценарии для `ctx agent phase implement`, `ctx worktree phase implement`, `StartFeature` и `ctx agent start` с изоляцией `CTX_HOME`/`HOME`/`t.TempDir()`.

## Boundaries & Constraints

- **Always:**
  - Сохранять стек pure Go 1.26+, единый `go.mod`, два бинарника (`cmd/ctx` и `cmd/ctx-serve`), работу с Git исключительно через нативный `git` (`os/exec`), PostgreSQL 17 в серверном контуре, изоляцию личных источников и C3-границы из `openspec/architecture.yaml` (`cmd-ctx` -> `ctxclient`, без новых кросс-компонентных зависимостей).
  - Сохранять герметичность всех новых и существующих тестов (`CTX_HOME`/`HOME`/`t.TempDir()`, без обращений к хостовому `~/.ctx` или `.worktrees/`).
  - Сохранять обратную совместимость существующих библиотечных функций `ctxclient.UpdateWorktreePhase` и `ctxclient.UpdateWorktreePhaseWithSpec` для внутренних вызовов (`reconcileLaunchSession` и существующие unit-тесты).
  - Не логировать и не включать в тексты ошибок сырые PII, учетные данные или секреты.
- **Ask First:**
  - Любые изменения HTTP/OpenAPI/MCP-контрактов CTX Hub, схемы PostgreSQL или поведения CEL-политик CTX Daemon (для данного изменения не требуются).
  - Изменение поведения офлайн-режима `ctx start` / `ctx agent start` без `--ticket` (например, запрет офлайн-старта при недоступном Hub).
- **Never:**
  - Не добавлять флаги обхода SDD-шлюза (такие как `--force` или `--skip-spec`) в `ctx agent phase` или `ctx worktree phase`.
  - Не изменять серверный бинарник `cmd/ctx-serve/`, `internal/api/`, `internal/store/`, `internal/harness/`, `internal/openviking/` и границу OpenViking AGPL-3.0.

## Non-Goals

- Изменение REST API, Huma-схем, OpenAPI-спецификации или серверных обработчиков задач в `cmd/ctx-serve` / `internal/api`.
- Изменение правил допуска ходов модели или CEL-политик внутри `internal/harness` (CTX Daemon сохраняет существующую fail-closed проверку как вторую линию защиты).
- Введение новых миграций PostgreSQL 17 или изменение клиентских коннекторов личных источников.
- Изменение логики `ctx agent finish`, `ctx agent merge-sync` или TUI-режима `ctx` сверх совместимости с обновленным `StartFeatureResult`.
