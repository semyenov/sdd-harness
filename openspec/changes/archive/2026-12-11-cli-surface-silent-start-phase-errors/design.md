# Design: cli-surface-silent-start-phase-errors

## Architecture

Изменение строго ограничено двумя C3-компонентами из `openspec/architecture.yaml`:
- `ctxclient` (`internal/ctxclient/worktree.go`, `internal/ctxclient/workflow.go`) -- оркестрация локальных worktree и REST-клиент CTX Hub;
- `cmd-ctx` (`cmd/ctx/worktree_audit_cmd.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`) -- CLI-команды разработчика и агента.

Новые зависимости между C3-компонентами не вводятся (`cmd-ctx` уже разрешено импортировать `ctxclient`, `contracts`, `harness`). Внешние wire/HTTP/MCP-контракты не изменяются. Граница OpenViking AGPL-3.0 сохраняется без изменений: контейнер OpenViking не модифицируется, взаимодействие с ним идет исключительно по HTTP/MCP, а запись в `viking://resources/` выполняется только через governance-слой `ctx-serve`.

### Владение данными и контракты

- **Локальное состояние worktree:** `.ctx/session.json` (`harness.SessionBinding`), `.ctx/brief.md`, `.ctx/spec.md` и `openspec/changes/<slug>/.task-id` принадлежат локальной рабочей копии и обновляются только через `internal/ctxclient` / `internal/harness`.
- **Серверное состояние задач:** таблица `tasks` в CTX Hub (`cmd/ctx-serve`, PostgreSQL 17), доступная по существующим REST-эндпоинтам `GET /api/v1/tasks`, `POST /api/v1/tasks`, `GET /api/v1/tasks/{id}`, `PATCH /api/v1/tasks/{id}` и резолву проектных тикетов через `internal/ctxclient`. Изменения HTTP/OpenAPI-контрактов не требуются.

### 1. Fail-fast проверка фазы `implement` (`internal/ctxclient/worktree.go`, `cmd/ctx/worktree_audit_cmd.go`)

Текущая проблема: `updateWorktreePhase` при `phase == contracts.PhaseImplement` пытается подобрать локальное изменение OpenSpec, но при отсутствии валидного локального изменения (или когда `prev.SpecSlug` указывает на невалидное изменение / неутвержденный slug без `SpecSHA256`) все равно перезаписывает `.ctx/brief.md` и `.ctx/session.json` фазой `implement` с `SpecApproved=false`. После этого `WorktreePhaseCmd.Run` выполняет сетевые вызовы `syncWorktreeTaskStageBestEffort`, `SyncWorktreeLeaseState`, `emitPhaseStatusNoteBestEffort`, печатает успешный статус в `stdout`, выводит `ПРЕДУПРЕЖДЕНИЕ` в `stderr` и возвращает `nil`.

Решение:
- В `internal/ctxclient/worktree.go` ввести структуру опций и экспортируемую функцию:
  ```go
  type PhaseUpdateOptions struct {
      Spec                string
      RequireApprovedSpec bool
  }

  func UpdateWorktreePhaseWithOptions(worktreeRoot string, phase contracts.SDDPhase, opts PhaseUpdateOptions) (*harness.SessionBinding, error)
  ```
- Существующие функции `UpdateWorktreePhase` и `UpdateWorktreePhaseWithSpec` делегируют в внутреннюю `updateWorktreePhase(worktreeRoot, phase, changeName, false)`, сохраняя обратную совместимость для внутренних вызовов (таких как `reconcileLaunchSession` в `internal/ctxclient/chat.go`) и существующих тестов.
- Внутри `updateWorktreePhase(worktreeRoot, phase, changeName, requireApprovedSpec bool)`:
  1. Выполнить прежнюю логику разрешения локальной спецификации (`trimmedChange`, `prevSlug`, либо единственное валидное активное изменение в `openspec/changes/`).
  2. Если `requireApprovedSpec && phase == contracts.PhaseImplement`:
     - Проверить единый инвариант утвержденной привязки, идентичный проверке CTX Daemon:
       `!binding.SpecApproved || strings.TrimSpace(binding.SpecSlug) == "" || strings.TrimSpace(binding.SpecSHA256) == ""`
     - При нарушении инварианта **до** вызова `harness.MaterializeContext` и **до** `SaveSessionBinding` вернуть диагностическую ошибку:
       - если `prevSlug != ""` и каталог `openspec/changes/<prevSlug>` существует на диске (значит, изменение не прошло валидацию OpenSpec), указать в ошибке имя изменения и рекомендацию проверить его через `ctx agent spec validate --change <prevSlug>` или передать `--spec <change>`;
       - в остальных случаях указать, что переход в `phase implement` отклонен из-за отсутствия утвержденной привязки спецификации, и предложить указать валидное изменение `--spec <change>`, выполнить `ctx agent spec validate` или синхронизировать спецификацию через `ctx worktree sync` / `ctx worktree prepare`.
     - Благодаря проверке до записи на диск `.ctx/session.json` и `.ctx/brief.md` остаются в исходном состоянии (атомарность при отказе).
- В `cmd/ctx/worktree_audit_cmd.go`:
  - В `WorktreePhaseCmd.Run` заменить вызов `ctxclient.UpdateWorktreePhaseWithSpec(c.Dir, contracts.SDDPhase(c.Phase), c.Spec)` на:
    ```go
    b, err := ctxclient.UpdateWorktreePhaseWithOptions(c.Dir, contracts.SDDPhase(c.Phase), ctxclient.PhaseUpdateOptions{
        Spec:                c.Spec,
        RequireApprovedSpec: true,
    })
    ```
  - При `err != nil` немедленно вернуть `err` до `syncWorktreeTaskStageBestEffort`, `SyncWorktreeLeaseState`, `emitPhaseStatusNoteBestEffort` и печати в `stdout`.
  - Удалить мертвую ветку post-hoc предупреждения (`ПРЕДУПРЕЖДЕНИЕ: фаза implement не имеет утвержденной привязки спецификации...`) на строках 73-75.
  - Флаги обхода (`--force` и аналоги) не добавляются.

### 2. Устранение тихих ошибок синхронизации задач в `StartFeature` (`internal/ctxclient/workflow.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`)

Текущая проблема: в `StartFeature` (`internal/ctxclient/workflow.go:467-538`) ошибки вызовов `ResolveProjectTask`, `GetTask`, `PatchTask` (`_, _ = client.PatchTask(...)`), `ListTasksByChangeSlug` и `CreateTask` полностью отбрасываются без возврата ошибки и без предупреждения.

Решение:
- Расширить `StartFeatureResult` (`internal/ctxclient/workflow.go:72-79`) полем:
  ```go
  SyncError string `json:"sync_error,omitempty"`
  ```
  по аналогии с существующими полями `ArchiveChangeResult.SyncError` и `FinishChangeResult.SyncError`.
- Выделить внутреннюю функцию `syncStartFeatureTask(ctx context.Context, client *Client, opts startTaskSyncOptions) (taskID string, syncWarning string, err error)` с `defer taskCancel()` для контекста с таймаутом `3 * time.Second`, чтобы гарантировать освобождение ресурсов контекста на всех путях возврата.
- Правила обработки ошибок и неизвестного исхода в `syncStartFeatureTask`:
  1. **Явно указан `--ticket` (`ticket != ""`):**
     - Если `client == nil || strings.TrimSpace(client.BaseURL) == ""`: вернуть фатальную ошибку `привязка --ticket %q требует настроенного CTX Hub`.
     - Вызвать `client.ResolveProjectTask(taskCtx, project, ticket, rawName)`: при `err != nil` или пустом `id` вернуть фатальную ошибку `привязка задачи по тикету %s в CTX Hub (ResolveProjectTask): ...`.
     - Вызвать `client.GetTask(taskCtx, taskID)`: при `gErr != nil` или `cur == nil` вернуть фатальную ошибку `чтение задачи %s в CTX Hub (GetTask): ...`.
     - Сформировать `PatchTaskRequest` (`ExpectedRevision: cur.Revision`, `ChangeSlug`, `Description`, `AssigneeActorID`, `Status`, `Phase`). Если `needPatch == true`, вызвать `_, pErr := client.PatchTask(taskCtx, taskID, patch)`: при `pErr != nil` вернуть фатальную ошибку `обновление задачи %s в CTX Hub (PatchTask): %w`.
     - При любой фатальной ошибке из ветки `--ticket` `StartFeature` обязан выполнить `rollbackStart()` (удаление worktree и ветки `feat/<slug>`) и вернуть ошибку вызывающему коду.
  2. **Ветка без `--ticket` (`ticket == ""`):**
     - Если `client == nil || strings.TrimSpace(client.BaseURL) == ""`: вернуть `"", "", nil` (чистый локальный офлайн-режим без обращений к сети).
     - Вызвать `existing, listErr := client.ListTasksByChangeSlug(taskCtx, slug)`:
       - Если `listErr != nil` (CTX Hub выключен, недоступен по сети, отсутствует эндпоинт `/api/v1/tasks` или нет авторизации в офлайн-сценарии): НЕ прерывать локальное создание worktree, но зафиксировать санитизированную диагностику в `syncWarning` (передается в `StartFeatureResult.SyncError`), чтобы проблема синхронизации никогда не оставалась скрытой.
       - Если `listErr == nil`: значит CTX Hub доступен и отвечает по API задач. Выполнить поиск активной задачи с тем же `ChangeSlug` (`status != done && status != archived`). Если найдена -- переиспользовать ее `ID`.
       - Если активная задача не найдена -- вызвать `created, cErr := client.CreateTask(taskCtx, ...)`. При `cErr != nil` или `created == nil || strings.TrimSpace(created.ID) == ""` вернуть фатальную ошибку `создание задачи для %q в CTX Hub (CreateTask): ...`.
     - При фатальной ошибке `CreateTask` `StartFeature` обязан выполнить `rollbackStart()` (удалить worktree и локальную ветку `feat/<slug>`) и вернуть ошибку вызывающему коду.
- Поведение при неизвестном исходе (например, таймаут `context.DeadlineExceeded` на `CreateTask` или `PatchTask`): трактуется fail-closed как ошибка операции с откатом локального worktree/ветки и явным сообщением, что позволяет агенту безопасно повторить старт (повторный `ListTasksByChangeSlug` или `ResolveProjectTask` идемпотентно подхватит задачу, если сервер успел ее создать).
- Вывод CLI (`cmd/ctx/agent_cmd.go` и `cmd/ctx/core_cmd.go`):
  - В `AgentStartCmd.Run` и `StartCmd.Run`, если `res.SyncError != ""`, печатать в `cli.stderr()` строку:
    `ПРЕДУПРЕЖДЕНИЕ: синхронизация задачи в CTX Hub не выполнена: <res.SyncError>`
  - При `err != nil` (ошибки `CreateTask`, `PatchTask`, `ResolveProjectTask`, `GetTask`) обе команды возвращают `err`, обеспечивая ненулевой код завершения CLI и вывод ошибки.

### Границы безопасности

- Тексты ошибок и `SyncError` содержат только операцию (`CreateTask`, `PatchTask`, `ResolveProjectTask`, `GetTask`, `ListTasksByChangeSlug`), идентификаторы задачи/slug и HTTP/транспортную ошибку `ctxclient` без заголовков `Authorization`, bearer-токенов, учетных данных и PII.
- Отсутствие флага обхода в `WorktreePhaseCmd` сохраняет целостность SDD-шлюза.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/ctxclient/worktree.go` | Добавление `PhaseUpdateOptions` и `UpdateWorktreePhaseWithOptions`, pre-save проверка `RequireApprovedSpec` в `updateWorktreePhase` для `phase == implement` |
| `cmd/ctx/worktree_audit_cmd.go` | Перевод `WorktreePhaseCmd.Run` на `UpdateWorktreePhaseWithOptions(..., RequireApprovedSpec: true)` и удаление post-hoc предупреждения |
| `internal/ctxclient/workflow.go` | Добавление `StartFeatureResult.SyncError`, выделение `syncStartFeatureTask`, fail-fast + `rollbackStart()` для `CreateTask`/`PatchTask`/`ResolveProjectTask`/`GetTask`, явный `SyncError` при ошибке `ListTasksByChangeSlug` |
| `cmd/ctx/agent_cmd.go` | Вывод `ПРЕДУПРЕЖДЕНИЕ` в `cli.stderr()` при непустом `res.SyncError` в `AgentStartCmd.Run` |
| `cmd/ctx/core_cmd.go` | Вывод `ПРЕДУПРЕЖДЕНИЕ` в `cli.stderr()` при непустом `res.SyncError` в `StartCmd.Run` |
| `cmd/ctx/main_test.go`, `cmd/ctx/agent_task_binding_test.go` | Герметичные CLI-тесты для `ctx agent phase implement`, `ctx worktree phase implement`, `ctx agent start` и `ctx start` |
| `internal/ctxclient/workflow_test.go`, `internal/ctxclient/ctxclient_test.go` | Герметичные unit-тесты для `UpdateWorktreePhaseWithOptions` и `StartFeature` (ошибки `CreateTask`, `PatchTask`, `ResolveProjectTask`, `GetTask`, `ListTasksByChangeSlug` и откат worktree/ветки) |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| Fail-fast отказ `ctx agent phase implement` / `ctx worktree phase implement` без утвержденной спецификации с сохранением исходного `.ctx/session.json` и без побочных вызовов CTX Hub | 1.1-1.3 | `go test -race -run "TestUpdateWorktreePhaseStrict\|TestCLIPhaseImplement" ./internal/ctxclient/... ./cmd/ctx/...` |
| Успешный переход `ctx agent phase implement` с валидным локальным изменением или уже утвержденной привязкой CTX Hub, а также переходы в `spec`/`review` | 1.1-1.3 | `go test -race ./internal/ctxclient/... ./cmd/ctx/...` |
| Fail-fast и откат worktree/ветки `feat/<slug>` при ошибках `CreateTask`, `PatchTask`, `ResolveProjectTask`, `GetTask` и `--ticket` без URL | 2.1-2.4 | `go test -race -run "TestStartFeature.*Error\|TestCLIAgentStart.*Error" ./internal/ctxclient/... ./cmd/ctx/...` |
| Сохранение офлайн-старта без `--ticket` с диагностикой в `StartFeatureResult.SyncError` и `stderr` при недоступном CTX Hub | 2.1-2.4 | `go test -race -run "TestStartFeatureOffline\|TestCLIAgentStartAutoBinds" ./internal/ctxclient/... ./cmd/ctx/...` |
| Полная проверка качества, спецификаций и C3-границ | 3.1-3.2 | `make check` и `ctx agent arch check --dir .` |

## Spec Change Log

<!-- Заполняется при уточнениях спецификации в ходе реализации -->
