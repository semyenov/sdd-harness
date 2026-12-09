# Design: Публикация action_page.created в SSE и команда ctx notify test

## Architecture & Decisions

1. **Контракт события (`internal/contracts/contracts.go`):**
   - Константа `EventActionPageCreated EventKind = "action_page.created"`.
2. **Публикация в SSE (`internal/api/action_pages.go`):**
   - В хэндлере `create-action-page` (`POST /api/v1/pages`) при `isNew == true` вызывается `deps.Repo.AppendEvent(ctx, contracts.Event{...})` с:
     - `Kind: contracts.EventActionPageCreated`
     - `EntityID: created.ID`
     - `Summary`: безопасный заголовок `created.Title` (ограниченный по длине, без сырого тела)
     - `Payload`: `audience`, `created_by`, `recipient_actor_id`, `task_id`, `gate_level`, `page_path`, а при `created.Audience == store.AudienceRestricted` — `visible_actors` через `collectRestrictedAudienceActors(ctx, deps.Repo, created.CreatedBy, created.RecipientActorID, created.TaskID)`.
3. **Фильтрация получателя в демоне (`internal/harness/recovery_cursor.go`):**
   - В `ProcessSSEStreamFrame` после `ApplyEventEffectsDurably` при отправке уведомлений через `d.notifier` для `contracts.EventActionPageCreated` и `contracts.EventTaskMessagePosted` (при наличии `action_page_id`): если `recipient_actor_id` в `ev.Payload` непустой и `d.currentActorID()` непустой и они не совпадают — баннер пропускается.
4. **Команда `ctx notify test` (`cmd/ctx/notify_cmd.go`, `cmd/ctx/main.go`):**
   - Вызывает `harness.SendTestNotification(ctx)` (использует ту же безопасную `sendNativeOSNotification` без shell-интерполяции).
   - Выводит понятный результат и напоминание проверить разрешения macOS (`Script Editor` / Режим фокусирования), если баннер не появился.

## Verification Strategy

- Unit-тест в `internal/api/action_page_notify_event_test.go`: проверяет, что `POST /api/v1/pages` публикует `EventActionPageCreated` в `ListEventsSince` с корректным `EntityID`, `page_path` и `visible_actors` для `restricted`, и не дублирует событие при идемпотентном повторе.
- Unit-тест в `internal/harness/notify_test.go` на фильтрацию `recipient_actor_id` в `ProcessSSEStreamFrame`.
- `go test ./internal/api/... ./internal/harness/... ./cmd/ctx/...`, `go vet ./...`, `./bin/ctx agent arch check`.

## Review Triage Log

### Pass 1 (Blind Hunter + Edge Case Hunter)
- `patch=4`:
  1. `Medium` (`internal/harness/recovery_cursor.go`): `shouldDesktopNotify` переведен на `isPlaceholderActorID(cur)`, чтобы дефолтный `ActorID: "agent-host"` до резолва `/api/v1/me` не подавлял адресные уведомления.
  2. `Medium` (`internal/harness/notify.go`): `sanitizeNotifyText` переведен на обрезку по рунам (`[]rune`), чтобы не разрывать многобайтовые UTF-8 символы в кириллических заголовках.
  3. `Medium` (`internal/harness/notify.go`, `cmd/ctx/notify_cmd.go`): `SendTestNotification` проверяет наличие `osascript`/`notify-send` и поддерживаемой ОС с возвратом явной ошибки; `ctx notify test` предупреждает, если уведомления отключены в окружении (`DesktopNotifyEnabledFromEnv`).
  4. `Low` (`openspec/changes/fix-action-page-created-notify/proposal.md`, `design.md`): добавлен `cmd/ctx/notify_cmd_test.go` в `owned_paths` и зафиксирован журнал триажа ревью.
