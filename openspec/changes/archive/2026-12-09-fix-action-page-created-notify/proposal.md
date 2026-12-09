---
wave: 1
depends_on: []
owned_paths:
  - internal/contracts/contracts.go
  - internal/api/action_pages.go
  - internal/api/action_page_notify_event_test.go
  - internal/harness/recovery_cursor.go
  - internal/harness/notify.go
  - internal/harness/notify_test.go
  - cmd/ctx/notify_cmd.go
  - cmd/ctx/notify_cmd_test.go
  - cmd/ctx/main.go
---
# Proposal: Публикация action_page.created в SSE и команда ctx notify test (fix-action-page-created-notify)

## Why

Сейчас при создании чекпоинта или вопроса (`POST /api/v1/pages`, OperationID `create-action-page`) сервер записывает `"action_page.created"` только в `audit_events`, но не публикует его в SSE-шину (`AppendEvent`). Из-за этого локальный демон `ctx daemon` (`DesktopNotifier`) никогда не получает событие создания чекпоинта и не показывает системное уведомление macOS/Linux. Кроме того, у пользователя нет простой команды для проверки системных уведомлений и диагностики разрешений ОС.

## What Changes

1. Добавить `EventActionPageCreated EventKind = "action_page.created"` в `internal/contracts/contracts.go`.
2. В `POST /api/v1/pages` (`internal/api/action_pages.go`) при `isNew == true` публиковать безопасное метаданные-событие `EventActionPageCreated` через `deps.Repo.AppendEvent` (с учетом `audience` и `visible_actors` для `restricted`, без сырого текста/секретов).
3. В `internal/harness/recovery_cursor.go` (`ProcessSSEStreamFrame`) использовать `contracts.EventActionPageCreated` и фильтровать `recipient_actor_id` по `d.currentActorID()` (не слать баннер, если адресат явно указан и не совпадает с текущим актором демона).
4. Добавить `ctx notify test` (`cmd/ctx/notify_cmd.go`, `cmd/ctx/main.go`) для мгновенной проверки системных уведомлений и подсказки по настройкам macOS/Linux.

## Impact

- Уведомления macOS/Linux начинают приходить сразу при создании чекпоинта (`ctx agent checkpoint create`) и вопроса агента.
- В SSE попадают только безопасные метаданные с сохранением SQL/ACL-фильтрации (`visible_actors`).
