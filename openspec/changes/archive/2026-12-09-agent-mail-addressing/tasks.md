# Tasks: agent-mail-addressing

## Phase 1: Модель адресов и слой хранения (PostgreSQL 17 + MemoryStore)

- [x] **1.1 Реализовать `MailAddress` в `internal/contracts`**
  - Добавить `internal/contracts/mail_address.go` с форматированием (`<actor>@human`, `<agent>@<worktree>`, `<agent>@<actor>`, `team@all`, `system@ctx`), парсингом и fail-closed валидацией.
  - Покрыть unit-тестами (`internal/contracts/mail_address_test.go`).
- [x] **1.2 Добавить миграцию БД и обновить `sqlc` / `store`**
  - Создать миграцию `internal/store/migrations/<ts>_task_message_mail_addressing.sql` (`from_address`, `to_address`, `recipient_kind` в `task_messages` + индекс).
  - Обновить `internal/store/queries/task_mail.sql`, перегенерировать `internal/store/dbgen`.
  - Обновить `TaskMessage`, `PGStore` и `MemoryStore` с паритетом и fallback-деривацией для старых строк.
  - Проверить тесты на одноразовом PostgreSQL 17 (`SDD_TEST_POSTGRES_DSN=... make test-postgres`).

## Phase 2: REST API, Inbox и маршрутизация ответов

- [x] **2.1 Обновить `POST /api/v1/tasks/{id}/messages` и `EventTaskMessagePosted`**
  - Добавить опциональное поле `to_address` в `PostTaskMessageBody`, серверное вычисление `from_address` и резолв `to_address` в `recipient_kind` / `recipient_actor_id` / `recipient_session_id` / `recipient_worktree_key`.
  - Включить `from_address`, `to_address`, `recipient_kind` в metadata-only payload `EventTaskMessagePosted`; публиковать событие для адресных `reply` от человека к агенту.
- [x] **2.2 Обновить `buildUnifiedInbox` (`scope=mine`)**
  - Ввести `InboxViewer` (`human` vs `agent` + `session_id`/`worktree_key`) в `internal/api/task_mail_inbox.go`.
  - Обеспечить попадание писем `admin@human -> agy@<worktree>` в `scope=mine` агента и `agy@<worktree> -> admin@human` в `scope=mine` человека.

## Phase 3: Доставка в `CTX Daemon` (`PendingNotices` / `BeforeTurn` / `WakeRouter`)

- [x] **3.1 Обновить обработку `EventTaskMessagePosted` в `internal/harness/recovery_cursor.go`**
  - Не отбрасывать события от `author_kind=human` при совпадении `author_actor_id == recipient_actor_id`.
  - Доставлять адресные письма (`recipient_session_id`/`recipient_worktree_key`) и task-scoped письма человека в `PendingNotices` (для `BeforeTurn`) и `WakeRouter` (для idle-сессий), сохраняя anti-loop для агентских сессий.
  - Обновить `formatTaskMessageNotice` для отображения `From` -> `To` без тела сообщения.

## Phase 4: Web UI (`/tasks/{id}` и `/inbox`)

- [x] **4.1 Обновить `thread_page.go`, `thread.html` и клиентский JS**
  - Отображать `From` (`from_address` + роль) и `To` (`to_address`) в карточках сообщений.
  - Добавить активных агентов задачи в список «Кому» (`#reply-box`) и автоподстановку адреса агента при клике «Ответить» на его реплику.
  - Убрать сброс `recipient` при `recipient == res.Actor.ID` в `POST /tasks/{id}/reply`, если адресат -- агент (`to_address != from_address`).

## Phase 5: Тесты и финальная верификация

- [x] **5.1 Добавить автотесты на все OpenSpec `Scenario:`**
  - Покрыть `internal/contracts`, `internal/store` (PG17 + Memory), `internal/api` (REST, Inbox, Web UI), `internal/harness` (`PendingNotices`, `BeforeTurn`, `WakeRouter`).
- [x] **5.2 Прогнать полную верификацию**
  - Выполнить `make check`, `ctx agent arch check --dir .` и `SDD_TEST_POSTGRES_DSN=... make test-postgres`.
