# Tasks: cli-surface-silent-start-phase-errors

Все тесты обязаны быть герметичными (`CTX_HOME`, `HOME`, `t.TempDir()`) без обращения к хостовому `~/.ctx` или рабочим `.worktrees/`.

## Slice 1: Fail-fast проверка утвержденной спецификации в `phase implement`

- [x] 1.1 Добавить `PhaseUpdateOptions` и `UpdateWorktreePhaseWithOptions` в `internal/ctxclient/worktree.go`, выполняя проверку `RequireApprovedSpec` (`SpecApproved && SpecSlug != "" && SpecSHA256 != ""`) для `phase == implement` до вызова `harness.MaterializeContext` и `SaveSessionBinding` (сохраняя обратную совместимость `UpdateWorktreePhase` и `UpdateWorktreePhaseWithSpec`).
- [x] 1.2 Перевести `WorktreePhaseCmd.Run` (`cmd/ctx/worktree_audit_cmd.go`) на `ctxclient.UpdateWorktreePhaseWithOptions` с `RequireApprovedSpec: true`, гарантируя немедленный возврат ошибки до `syncWorktreeTaskStageBestEffort`, `SyncWorktreeLeaseState`, `emitPhaseStatusNoteBestEffort` и `stdout`, и удалить устаревшее post-hoc предупреждение.
- [x] 1.3 Добавить герметичные тесты в `internal/ctxclient/ctxclient_test.go` и `cmd/ctx/main_test.go` / `cmd/ctx/agent_task_binding_test.go` для всех позитивных и негативных сценариев `phase implement`, `phase spec` и `phase review`.

## Slice 2: Устранение тихих ошибок синхронизации задач с CTX Hub в `StartFeature`

- [x] 2.1 Добавить поле `SyncError string` (`json:"sync_error,omitempty"`) в `StartFeatureResult` и выделить вспомогательную функцию `syncStartFeatureTask` с `defer taskCancel()` в `internal/ctxclient/workflow.go`.
- [x] 2.2 Реализовать fail-fast обработку ошибок с `rollbackStart()` для `CreateTask` (после успешного `ListTasksByChangeSlug`), а также для `ResolveProjectTask`, `GetTask`, `PatchTask` и отсутствующего URL CTX Hub при `--ticket`; для ошибки `ListTasksByChangeSlug` без `--ticket` сохранять локальное создание worktree с заполнением `StartFeatureResult.SyncError`.
- [x] 2.3 Выводить предупреждение `ПРЕДУПРЕЖДЕНИЕ: ...` в `cli.stderr()` при непустом `res.SyncError` в `AgentStartCmd.Run` (`cmd/ctx/agent_cmd.go`) и `StartCmd.Run` (`cmd/ctx/core_cmd.go`).
- [x] 2.4 Добавить герметичные тесты в `internal/ctxclient/workflow_test.go` и `cmd/ctx/agent_task_binding_test.go` для ошибок `CreateTask`, `PatchTask`, `ResolveProjectTask`, `GetTask`, `--ticket` без URL, успешного старта и офлайн-предупреждения `SyncError`/`stderr`.

## Slice 3: Полная верификация

- [x] 3.1 Выполнить таргетные прогоны `go test -race ./internal/ctxclient/... ./cmd/ctx/...`.
- [x] 3.2 Выполнить полную базовую верификацию: `make check`, `ctx agent spec validate --dir . --change cli-surface-silent-start-phase-errors` и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| Scenario (из `specs/ctx-cli-and-home/spec.md`) | Test Function | File |
| --- | --- | --- |
| `ctx agent phase implement без утвержденной спецификации отклоняется fail-fast без изменения состояния` | `TestCLIPhaseImplementRejectsUnapprovedSpecAtomically` | `cmd/ctx/main_test.go` |
| `ctx agent phase implement с невалидным локальным изменением OpenSpec отклоняется fail-fast` | `TestUpdateWorktreePhaseStrictRejectsInvalidLocalSpec` | `internal/ctxclient/ctxclient_test.go` |
| `ctx agent phase implement с валидным локальным изменением OpenSpec завершается успешно` | `TestCLISpecArchiveClearsSessionAndWorktreePhaseSpecFlag` / `TestCLIPhaseImplementAcceptsValidLocalSpec` | `cmd/ctx/main_test.go` |
| `ctx agent phase implement сохраняет и принимает уже утвержденную привязку из CTX Hub` | `TestUpdateWorktreePhaseStrictAllowsApprovedHubSpec` | `internal/ctxclient/ctxclient_test.go` |
| `ctx agent phase spec и review не требуют утвержденной спецификации` | `TestCLIPhaseSpecAndReviewAllowUnapprovedSpec` | `cmd/ctx/main_test.go` |
| `StartFeature откатывает worktree и ветку при ошибке CreateTask` | `TestStartFeatureRollsBackOnCreateTaskError` | `internal/ctxclient/workflow_test.go` |
| `StartFeature с --ticket откатывает worktree и ветку при ошибке PatchTask` | `TestStartFeatureRollsBackOnPatchTaskError` | `internal/ctxclient/workflow_test.go` |
| `StartFeature с --ticket откатывает worktree и ветку при ошибке ResolveProjectTask, GetTask или отсутствии URL CTX Hub` | `TestStartFeatureRollsBackOnTicketResolveAndGetErrors` | `internal/ctxclient/workflow_test.go` |
| `StartFeature успешно создает или обновляет задачу в CTX Hub без ошибок синхронизации` | `TestCLIAgentStartAutoBindsTaskIDAndReusesInPageMailAndPhase` | `cmd/ctx/agent_task_binding_test.go` |
| `StartFeature без --ticket сохраняет офлайн-старт и сообщает о недоступности CTX Hub в SyncError и stderr` | `TestStartFeatureOfflineHubSetsSyncErrorAndCLIWarnsStderr` | `cmd/ctx/agent_task_binding_test.go` |
