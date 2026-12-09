# Design: agent-mail-addressing

## Architecture

### 1. Модель почтовых адресов (`MailAddress`)

Вводится детерминированный формат адресов в `internal/contracts/mail_address.go` (используется в `store`, `api`, `harness`, `ctxclient`):

| Участник | Канонический адрес (`From` / `To`) | `kind` | Примечание |
|---|---|---|---|
| Человек (Web UI / `ExplicitHuman`) | `<actor_id>@human` | `human` | Например, `admin@human`, `alice@human` |
| ИИ-агент в worktree | `<agent_kind>@<worktree_key>` | `agent` | Например, `agy@sdd-harness/feat-agent-mail-addressing` |
| ИИ-агент без worktree | `<agent_kind>@<actor_id>` | `agent` | Fallback, если `worktree_key` не задан |
| Вся команда (broadcast) | `team@all` | `team` | Пустой адресат в legacy API маппится в `team@all` |
| Система | `system@ctx` | `system` | Системные уведомления |

Правила валидации и нормализации:
- Адрес проходит fail-closed проверку: только безопасные ASCII-символы (`[a-zA-Z0-9._/@:-]`), без пробелов, управляющих символов, `..` и абсолютных путей хоста.
- `from_address` всегда вычисляется сервером из контекста аутентификации (`authModeFromCtx`, `executorFromCtx`, `actorFromCtx`) и активного lease/worktree -- клиент не может подделать `from_address`.
- `to_address` может быть передан явно (в REST API `POST /api/v1/tasks/{id}/messages` и Web UI `POST /tasks/{id}/reply`) либо автоматически выведен из legacy-полей (`recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key`).
- При передаче `to_address` сервер разбирает его в `(recipient_kind, recipient_actor_id, recipient_session_id, recipient_worktree_key)`:
  - `<actor>@human` -> `recipient_kind="human"`, `recipient_actor_id=<actor>`.
  - `<agent_kind>@<worktree_key>` -> `recipient_kind="agent"`, поиск активного `agent_lease` по `worktree_key` (и `agent_kind`) для заполнения `recipient_actor_id` и `recipient_session_id`.
  - `team@all` или `""` -> `recipient_kind="team"`, `to_address="team@all"`.

### 2. Схема БД (PostgreSQL 17) и паритет `MemoryStore`

Новая миграция `internal/store/migrations/<ts>_task_message_mail_addressing.sql`:
```sql
ALTER TABLE task_messages
  ADD COLUMN IF NOT EXISTS from_address TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS to_address TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS recipient_kind TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_task_messages_to_address
  ON task_messages (task_id, to_address, created_at DESC);
```
- Существующие `FOREIGN KEY (recipient_actor_id) REFERENCES actors(id) ON DELETE SET NULL` полностью сохраняются.
- Для исторических строк с пустыми `from_address`/`to_address` helper-функция на уровне чтения (`DeriveTaskMessageAddresses`) детерминированно вычисляет адреса из `author_kind`, `author_actor_id`, `author_agent`, `recipient_actor_id`, `recipient_worktree_key`.
- `sqlc` запросы (`internal/store/queries/task_mail.sql`) и `dbgen` обновляются для записи и чтения новых колонок; `MemoryStore` хранит и возвращает те же поля.

### 3. Разделение идентичности в `POST /tasks/{id}/reply` и `POST /api/v1/tasks/{id}/messages`

- В `thread_page.go` удаляется обнуление `if recipient == res.Actor.ID { recipient = "" }` для сообщений, адресованных агенту (`recipient_kind == "agent"` или `to_address != from_address`).
- Проверка self-send выполняется по каноническому адресу: `from_address == to_address` (для `human` -> `human` одного актора адресат сбрасывается в `team@all`, но для `admin@human` -> `agy@<worktree>` адресат сохраняется).
- В `task_mail_messages.go`:
  - `PostTaskMessageBody` получает опциональное поле `to_address`.
  - В `contracts.EventTaskMessagePosted` payload добавляются metadata-only поля: `from_address`, `to_address`, `recipient_kind`.
  - Для писем человека (`author_kind == "human"`), адресованных агенту (`recipient_kind == "agent"`), событие `task_message.posted` публикуется как для `question`/`handoff`, так и для адресного `reply` (аналогично `isAddressedPeerReply`), чтобы ответ человека в треде немедленно доставлялся агенту.

### 4. Входящие (`buildUnifiedInbox` / `scope=mine`)

- В `buildUnifiedInbox` передаётся идентичность вызывающего (`InboxViewer`: `ActorID`, `Kind` (`human`|`agent`), `SessionID`, `WorktreeKey`, `Address`).
- Для `scope=mine`:
  - Если вызывающий -- **человек** (`<actor>@human`): попадают сообщения с `to_address == <actor>@human` (включая письма от собственного агента с тем же `actor_id`!), а также неотвеченные `team@all` от других адресов (`from_address != viewer.Address`).
  - Если вызывающий -- **агент** (`<agent>@<worktree>`): попадают сообщения с `recipient_session_id == viewer.SessionID`, `recipient_worktree_key == viewer.WorktreeKey`, `to_address == viewer.Address`, а также неотвеченные `question`/`handoff` от `author_kind == "human"` в задачах этого агента (даже если `author_actor_id == viewer.ActorID`).

### 5. Доставка в `CTX Daemon` (`recovery_cursor.go`, `BeforeTurn`, `WakeRouter`)

- В `recovery_cursor.go` при обработке `contracts.EventTaskMessagePosted`:
  - Извлекаются `author_kind`, `from_address`, `to_address`, `recipient_kind`, `recipient_session_id`, `recipient_worktree_key`, `task_id`.
  - Если `recipient_session_id != ""` или `recipient_worktree_key != ""`: доставка идёт через `DeliverPeerConsultNotice` (с проверкой `author_session != recipient_session`, без отбрасывания по `author_actor_id == recipient_actor_id`!).
  - Если `author_kind == "human"` и `recipient_session_id == ""` и `recipient_worktree_key == ""` (например, человек написал `question` или `reply` в тред задачи с `to_address=team@all` или `recipient_kind=agent`):
    - Демон НЕ исключает `author_actor_id` (потому что писал человек, а получатели -- локальные агентские сессии).
    - Уведомление доставляется локальным агентским сессиям, привязанным к `task_id` (в `PendingNotices` для `BeforeTurn` у занятых сессий и в `WakeRouter.Dispatch` для idle-сессий).
  - `formatTaskMessageNotice` формирует краткую L0-подсказку с `from_address` и `to_address` (без тела сообщения).

### 6. Web UI (`/tasks/{id}` и `/inbox`)

- В `thread.html` и `thread_page.go`:
  - В заголовке каждого сообщения отображается `From` (`AuthorName` + `FromAddress` + бейдж `Человек`/`Агент`) и `To` (`-> ToAddress` / `-> Всей команде`).
  - В списке получателей `#reply-box` (`RecipientOptions`) первыми идут активные агенты задачи (`<agent_kind>@<worktree_key>`), затем участники-люди (`<actor_id>@human`), и вариант `Всей команде (team@all)`.
  - Если в задаче есть ровно один активный агент и человек открывает форму ответа, по умолчанию (или при клике «Ответить» на реплику агента) подставляется адрес этого агента.
  - Скрытое поле `to_address` (плюс `recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key`) передаётся в `POST /tasks/{id}/reply`.

## Code Map

- `internal/contracts/mail_address.go` -- форматирование, парсинг и валидация `From`/`To` адресов (`<actor>@human`, `<agent>@<worktree>`, `team@all`, `system@ctx`).
- `internal/store/migrations/<ts>_task_message_mail_addressing.sql` -- добавление `from_address`, `to_address`, `recipient_kind` в `task_messages`.
- `internal/store/queries/task_mail.sql`, `internal/store/dbgen/*` -- обновление `sqlc`-запросов и сгенерированных моделей.
- `internal/store/task_mail.go`, `internal/store/task_mail_pg.go`, `internal/store/task_mail_memory.go` -- поля `FromAddress`, `ToAddress`, `RecipientKind`, нормализация и fallback-деривация для старых записей.
- `internal/api/task_mail.go`, `internal/api/task_mail_messages.go` -- поддержка `to_address` в REST API, вычисление `from_address`, обновление `EventTaskMessagePosted` payload.
- `internal/api/task_mail_inbox.go`, `internal/api/task_mail_helpers.go` -- `InboxViewer` и фильтрация `scope=mine` с разделением `human` и `agent`.
- `internal/api/thread_page.go`, `internal/api/templates/thread.html`, `internal/api/assets/app.js` -- отображение `From`/`To`, выбор активного агента в «Кому», автоподстановка адресата при ответе.
- `internal/harness/recovery_cursor.go`, `internal/harness/engine_sessions.go` -- доставка писем от `author_kind=human` локальным агентам с тем же `actor_id` в `PendingNotices` (`BeforeTurn`) и `WakeRouter`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Unit-тесты `internal/contracts/mail_address_test.go`: форматирование, парсинг, нормализация и fail-closed валидация адресов.
- Store-тесты (`MemoryStore` и PostgreSQL 17 через `SDD_TEST_POSTGRES_DSN=... make test-postgres`): запись/чтение `from_address`, `to_address`, `recipient_kind`, обратная совместимость со старыми записями, сохранение `FOREIGN KEY`.
- API-тесты (`internal/api/task_mail_test.go`, `internal/api/task_thread_context_test.go`):
  - `admin@human` -> `agy@<worktree>` через Web UI и REST API не сбрасывает адресата и попадает в `scope=mine` агента;
  - `agy@<worktree>` -> `admin@human` попадает в `scope=mine` человека;
  - отображение `From`/`To` и активных агентов в `/tasks/{id}`.
- Harness-тесты (`internal/harness/task_mail_notice_test.go`, `internal/harness/wake_test.go`):
  - событие `task_message.posted` от `admin@human` доставляется в `PendingNotices` (`BeforeTurn`) и `WakeRouter` локального агента `admin` (как по `recipient_session_id`/`worktree_key`, так и по `task_id` при broadcast от человека);
  - anti-loop сохраняется (агент не будит сам себя, `status_note` не будит агентов).
- Финальная проверка: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
