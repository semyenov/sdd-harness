# Specification: fix-action-page-created-notify

## ADDED Requirements

### Requirement: Публикация события action_page.created в SSE-шину
При создании новой страницы действия (`POST /api/v1/pages`, `isNew == true`) сервер MUST публиковать событие `EventActionPageCreated` (`"action_page.created"`) в шину событий (`AppendEvent`) с безопасными метаданными (`page_path`, `audience`, `gate_level`, `recipient_actor_id`, `task_id` и `visible_actors` для `restricted`) без сырого тела документа. При идемпотентном повторе (`isNew == false`) повторное событие MUST NOT публиковаться.

#### Scenario: Новая страница действия публикует событие action_page.created в SSE
- WHEN клиент создает новую страницу действия через `POST /api/v1/pages`
- THEN в журнале событий (`ListEventsSince`) появляется запись с `Kind == "action_page.created"`, `EntityID == created.ID` и `Payload["page_path"] == "/p/" + created.ID`
- AND повторный идемпотентный запрос с тем же ключом не создает дублирующее событие

### Requirement: Фильтрация системных уведомлений по recipient_actor_id в демоне
При обработке SSE-событий `EventActionPageCreated` и `EventTaskMessagePosted` (с `action_page_id`) в `ProcessSSEStreamFrame` локальный демон MUST проверять `recipient_actor_id` относительно `d.currentActorID()` и MUST NOT отправлять системное уведомление, если `recipient_actor_id` явно задан и не совпадает с текущим актором демона.

#### Scenario: Чужой recipient_actor_id не вызывает системное уведомление
- WHEN демон с известным `currentActorID()` получает SSE-кадр `action_page.created`, где `recipient_actor_id` указывает на другого актора
- THEN `DesktopNotifier.NotifyActionPage` не вызывается
- AND при совпадении `recipient_actor_id` с `currentActorID()` или при пустом `recipient_actor_id` уведомление отправляется

### Requirement: Команда проверки системных уведомлений ctx notify test
CLI `ctx` MUST предоставлять команду `ctx notify test`, отправляющую тестовое системное уведомление через `DesktopNotifier` без shell-интерполяции и печатающую диагностическую подсказку.

#### Scenario: Запуск ctx notify test
- WHEN пользователь выполняет `ctx notify test`
- THEN команда завершается успешно (код 0) и выводит сообщение о том, что тестовое уведомление отправлено
