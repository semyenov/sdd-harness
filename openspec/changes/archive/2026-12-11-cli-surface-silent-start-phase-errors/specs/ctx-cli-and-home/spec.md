# Delta Spec: ctx-cli-and-home

## ADDED Requirements

### Requirement: Fail-fast проверка утвержденной спецификации при переходе в phase implement

Команды `ctx agent phase implement` и `ctx worktree phase implement` (`WorktreePhaseCmd.Run` в `cmd/ctx/worktree_audit_cmd.go`) MUST выполнять переход в фазу `implement` через строгий режим `ctxclient.UpdateWorktreePhaseWithOptions` с флагом `RequireApprovedSpec: true` (`internal/ctxclient/worktree.go`). При `phase == implement` и `RequireApprovedSpec == true` функция MUST проверять наличие утвержденной привязки спецификации (`SpecApproved == true`, непустой `SpecSlug` и непустой `SpecSHA256`) **до** материализации `.ctx/brief.md` и записи `.ctx/session.json`. Если утвержденная привязка отсутствует (нет валидного активного изменения OpenSpec, указанное или ранее привязанное изменение не проходит валидацию, либо в сессии отсутствует утвержденный дайджест `SpecSHA256`), команда MUST завершиться с ненулевым кодом возврата и понятным диагностическим сообщением с инструкцией по исправлению (`--spec <change>`, `ctx agent spec validate`, `ctx worktree sync` или `ctx worktree prepare`), MUST NOT изменять `.ctx/session.json` и `.ctx/brief.md` на диске и MUST NOT выполнять побочные вызовы синхронизации этапа задачи, lease heartbeat или публикации L0-заметки в CTX Hub. Команда MUST NOT предоставлять флаг обхода данной проверки. Переходы в фазы `spec` и `review` MUST сохранять работу без требования утвержденной спецификации.

#### Scenario: ctx agent phase implement без утвержденной спецификации отклоняется fail-fast без изменения состояния
- **GIVEN** герметичный git-worktree в фазе `spec` без активных валидных изменений в `openspec/changes/` и с `SpecApproved=false` в `.ctx/session.json`, а также тестовый HTTP-сервер CTX Hub для отслеживания вызовов синхронизации
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>` (или `ctx worktree phase implement --dir <worktree>`)
- **THEN** команда завершается с ошибкой (ненулевой код возврата), сообщение об ошибке указывает на отсутствие утвержденной спецификации и предлагает `--spec <change>` или `ctx worktree prepare`, файл `.ctx/session.json` остается в `phase=spec`, и на сервер CTX Hub не отправляются запросы обновления задачи, lease heartbeat или L0-заметки

#### Scenario: ctx agent phase implement с невалидным локальным изменением OpenSpec отклоняется fail-fast
- **GIVEN** герметичный git-worktree в фазе `spec` с `SpecSlug="broken-spec"` (`SpecApproved=false`), где каталог `openspec/changes/broken-spec/` содержит невалидную спецификацию OpenSpec (например, отсутствует `specs/` или `tasks.md`)
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>` без флага `--spec`
- **THEN** команда завершается с ошибкой до записи `.ctx/session.json`, диагностика ссылается на проблемное изменение и проверку `ctx agent spec validate`, а фаза в `.ctx/session.json` остается `spec`

#### Scenario: ctx agent phase implement с валидным локальным изменением OpenSpec завершается успешно
- **GIVEN** герметичный git-worktree в фазе `spec` с валидным активным изменением `openspec/changes/valid-change/`
- **WHEN** выполняется `ctx agent phase implement --dir <worktree> --spec valid-change` (либо без `--spec`, если это единственное валидное активное изменение)
- **THEN** команда завершается с кодом `0`, закрепляет `SpecSlug="valid-change"`, `SpecApproved=true` и непустой `SpecSHA256` в `.ctx/session.json`, материализует `.ctx/spec.md` и `.ctx/brief.md` и выводит подтверждение обновления фазы в `stdout`

#### Scenario: ctx agent phase implement сохраняет и принимает уже утвержденную привязку из CTX Hub
- **GIVEN** герметичный git-worktree в фазе `spec`, в `.ctx/session.json` которого уже сохранена утвержденная серверная привязка (`SpecSlug="hub-spec"`, `SpecApproved=true`, непустой `SpecSHA256`), при отсутствии локального каталога `openspec/changes/hub-spec/`
- **WHEN** выполняется `ctx agent phase implement --dir <worktree>`
- **THEN** команда завершается с кодом `0`, переводит `.ctx/session.json` в `phase=implement` и сохраняет исходные `SpecSlug="hub-spec"`, `SpecApproved=true` и `SpecSHA256`

#### Scenario: ctx agent phase spec и review не требуют утвержденной спецификации
- **GIVEN** герметичный git-worktree без активных изменений OpenSpec и с `SpecApproved=false`
- **WHEN** последовательно выполняются `ctx agent phase review --dir <worktree>` и `ctx agent phase spec --dir <worktree>`
- **THEN** обе команды завершаются с кодом `0` и корректно обновляют фазу в `.ctx/session.json`

### Requirement: Устранение тихих ошибок синхронизации задач с CTX Hub в StartFeature

Функция `StartFeature` (`internal/ctxclient/workflow.go`, команды `ctx agent start` и `ctx start`) MUST NOT молча отбрасывать ошибки вызовов CTX Hub при создании или обновлении серверной задачи:
- При явном указании `opts.Ticket != ""` (`--ticket`) отсутствие настроенного `client` с непустым `BaseURL`, а также любая ошибка или пустой идентификатор от `ResolveProjectTask`, `GetTask` или `PatchTask` MUST приводить к fail-fast отказу: `StartFeature` MUST выполнить откат созданного worktree и локальной ветки `feat/<slug>` через `rollbackStart()` и вернуть диагностическую ошибку с указанием неудавшейся операции (`ResolveProjectTask`, `GetTask` или `PatchTask`).
- В ветке без `opts.Ticket` (`ticket == ""`), если `ListTasksByChangeSlug` завершился успешно и активная незакрытая задача с совпадающим `ChangeSlug` не найдена, любая ошибка вызова `CreateTask` или пустой идентификатор созданной задачи MUST приводить к fail-fast отказу: `StartFeature` MUST выполнить откат worktree и локальной ветки `feat/<slug>` через `rollbackStart()` и вернуть диагностическую ошибку с указанием операции `CreateTask`.
- В ветке без `opts.Ticket`, если `client != nil && BaseURL != ""` и запрос `ListTasksByChangeSlug` завершился ошибкой (офлайн-режим или недоступность CTX Hub), `StartFeature` SHOULD сохранить локальное создание worktree и каркаса OpenSpec, но MUST записать санитизированное описание ошибки в `StartFeatureResult.SyncError` (`json:"sync_error,omitempty"`). Команды `AgentStartCmd.Run` (`cmd/ctx/agent_cmd.go`) и `StartCmd.Run` (`cmd/ctx/core_cmd.go`) MUST выводить предупреждение в `cli.stderr()` при непустом `res.SyncError`.
- Диагностические ошибки и `SyncError` MUST NOT содержать сырые PII, учетные данные или bearer-токены.

#### Scenario: StartFeature откатывает worktree и ветку при ошибке CreateTask
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, на котором `GET /api/v1/tasks` (`ListTasksByChangeSlug`) возвращает пустой список с HTTP `200`, а `POST /api/v1/tasks` (`CreateTask`) возвращает ошибку HTTP `500` (или `403`)
- **WHEN** вызывается `StartFeature` (или `ctx agent start fail-create --why "Проверка CreateTask" --repo <repo>`)
- **THEN** вызов завершается с ошибкой, содержащей `CreateTask` и причину отказа, созданный каталог worktree удален с диска, а локальная ветка `feat/fail-create` отсутствует в `git branch --list`

#### Scenario: StartFeature с --ticket откатывает worktree и ветку при ошибке PatchTask
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, на котором `ResolveProjectTask` и `GET /api/v1/tasks/{id}` завершаются успешно для задачи со статусом `todo` (требующей обновления через `PatchTask`), а `PATCH /api/v1/tasks/{id}` возвращает HTTP `409` (или `500`)
- **WHEN** вызывается `StartFeature` с `Ticket: "SDD-77"` (или `ctx agent start fail-patch --ticket SDD-77 --why "Проверка PatchTask" --repo <repo>`)
- **THEN** вызов завершается с ошибкой, содержащей `PatchTask` и идентификатор задачи, созданный worktree удален с диска, а локальная ветка `feat/fail-patch` отсутствует в `git branch --list`

#### Scenario: StartFeature с --ticket откатывает worktree и ветку при ошибке ResolveProjectTask, GetTask или отсутствии URL CTX Hub
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub, возвращающий HTTP `500` на `ResolveProjectTask` или `GetTask` (либо вызов `StartFeature` с `client == nil` и `Ticket: "SDD-88"`)
- **WHEN** вызывается `StartFeature` с `Ticket: "SDD-88"`
- **THEN** вызов завершается с явной ошибкой привязки тикета, worktree удален с диска, а ветка `feat/<slug>` отсутствует в `git branch --list`

#### Scenario: StartFeature успешно создает или обновляет задачу в CTX Hub без ошибок синхронизации
- **GIVEN** герметичный git-репозиторий и тестовый HTTP-сервер CTX Hub с рабочими обработчиками `ListTasksByChangeSlug`, `CreateTask`, `ResolveProjectTask`, `GetTask` и `PatchTask`
- **WHEN** вызывается `ctx agent start ok-feat --why "Успешный старт" --repo <repo>` (и отдельно вариант с `--ticket`)
- **THEN** команда завершается с кодом `0`, возвращает непустой `TaskID`, оставляет `StartFeatureResult.SyncError == ""`, сохраняет `TaskID` в `.ctx/session.json` и `.task-id` и не выводит предупреждений синхронизации в `stderr`

#### Scenario: StartFeature без --ticket сохраняет офлайн-старт и сообщает о недоступности CTX Hub в SyncError и stderr
- **GIVEN** герметичный git-репозиторий и настроенный клиент с недоступным URL CTX Hub (ошибка соединения или HTTP `503`/`404` на `ListTasksByChangeSlug`), без флага `--ticket`
- **WHEN** выполняется `ctx agent start offline-warn --why "Проверка офлайн-предупреждения" --repo <repo>` (или прямой вызов `StartFeature`)
- **THEN** worktree и валидный каркас OpenSpec успешно создаются (`TaskID == ""`), поле `StartFeatureResult.SyncError` содержит диагностику сбоя синхронизации, а `cli.stderr()` содержит строку предупреждения `ПРЕДУПРЕЖДЕНИЕ:` без раскрытия токенов или PII
