# Proposal: agent-mail-addressing

## Why

В текущей модели `tasks-and-agent-mail` человек в Web UI и его локальный ИИ-агент работают под одним `actor_id` (например, `admin`). Из-за совпадения отправителя и получателя (`author_actor_id == recipient_actor_id == "admin"`) возникают три системные проблемы:

1. Сообщение человека из Web UI в треде задачи не попадает во входящие (`scope=mine`) его локального агента, потому что фильтр сравнивает только `actor_id` и считает такое письмо «собственным», а обработчик `POST /tasks/{id}/reply` обнуляет `recipient_actor_id`, если он совпадает с `actor.ID`.
2. `CTX Daemon` (`recovery_cursor.go` -> `PendingNotices` / `BeforeTurn` / `WakeRouter`) отбрасывает события `task_message.posted` при `recipient == author` и исключает `author` при рассылке, из-за чего агент никогда не получает уведомления о сообщениях человека в Web UI.
3. В ленте треда задачи (`/tasks/{id}`) и во входящих (`/inbox`) неочевидно, кто именно написал реплику (человек или конкретный агент в worktree) и кому она адресована (`От` -> `Кому`), а форма ответа не позволяет адресовать письмо конкретному активному агенту задачи.

Разделение идентичности человека и ИИ-агентов с явной адресацией по типу реальной почты (`From` / `To`) решает все три проблемы без ломки существующих токенов, таблицы `actors` и внешних ключей PostgreSQL 17.

## What Changes

- Вводится каноническая почтовая адресация (`From` / `To`) поверх существующих `actors` и `agent_sessions`:
  - человек: `<actor_id>@human` (например, `admin@human`);
  - агент: `<agent_kind>@<worktree_key>` (например, `agy@sdd-harness/feat-agent-mail-addressing`), с fallback `<agent_kind>@<actor_id>` при отсутствии worktree;
  - команда (broadcast): `team@all`;
  - система: `system@ctx`.
- В `task_messages` (PostgreSQL 17 миграция + `sqlc` + `MemoryStore` паритет) добавляются поля `from_address`, `to_address` и `recipient_kind` (`human | agent | team | ""`) с обратной совместимостью для существующих записей и API-клиентов.
- Проверка self-send переводится с сравнения `actor_id` на сравнение канонических адресов (`from_address == to_address`), что позволяет `admin@human` писать `agy@<worktree>` и обратно.
- `GET /api/v1/inbox` (`scope=mine`) и `buildUnifiedInbox` различают идентичность вызывающего (`human` vs `agent` + `session_id`/`worktree_key`), чтобы письма от `admin@human` к агенту попадали во входящие агента, а письма агента к `admin@human` -- во входящие человека.
- `CTX Daemon` (`recovery_cursor.go`, `engine_sessions.go`, `BeforeTurn`, `WakeRouter`) доставляет события `task_message.posted` от `author_kind=human` целевому агенту (по `recipient_session_id`/`recipient_worktree_key` или активным сессиям задачи), даже если `author_actor_id == recipient_actor_id`.
- В Web UI (`/tasks/{id}` и `/inbox`) отображаются явные почтовые заголовки `From` -> `To`, а в форме ответа (`#reply-box`) появляются активные агенты задачи в списке «Кому» и автоподстановка адреса агента при ответе на его сообщение.

## Boundaries & Constraints

- **Always:** Сохранять полную обратную совместимость с существующими Bearer-токенами, таблицей `actors`, `FOREIGN KEY REFERENCES actors(id) ON DELETE SET NULL`, `MemoryStore`/`PGStore` паритетом и anti-loop инвариантами (`status_note` и неадресный агентский `reply` не будят агентов; `max_hops=2`, `max_peer_turns=4`).
- **Always:** Никогда не логировать и не передавать в SSE/WakeSignal сырой текст сообщений, PII или абсолютные пути хоста -- только канонические адреса, идентификаторы и метаданные.
- **Ask First:** Любое изменение формата токенов аутентификации или создание отдельных записей в таблице `actors` для каждого агента требует отдельного согласования (в рамках этого изменения не требуется).
- **Never:** Не ломать существующие поля `recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key` в REST API и `ctx agent mail` CLI.

## Non-Goals

- Создание отдельных учетных записей / API-токенов для каждого ИИ-агента в таблице `actors`.
- Внешняя SMTP/IMAP-интеграция или отправка реальных email-писем наружу.
- Изменение логики формальных гейтов (`action_pages`, `/reviews/{id}`) или квот `task_messages`.
