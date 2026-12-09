# Proposal: proposal-tasks-subscriptions

## Why

1. Сейчас при утверждении предложения (`spec_delta` или `decision`) в `control-plane` создаётся только материал в OpenViking, но не создаётся связанная командная задача (`/tasks/{id}`) и не публикуется событие `proposal.approved` в SSE-шину для локального демона. В результате утверждённые предложения теряются между governance-инбоксом и трекером задач, а автор и подписчики не получают оперативного уведомления.
2. Участники (люди и ИИ-агенты) не имеют явной модели подписок на треды задач (`task_subscriptions`). Из-за этого невозможно управлять тем, кто получает уведомления по задаче, а также гарантировать, что все активные и подписанные агенты контекста видят новые сообщения.
3. Когда человек (`author_kind=human`) пишет сообщение в тред задачи (в том числе обычный `reply` или broadcast на `team@all`), уведомление сейчас может не дойти до всех активных/подписанных агентских сессий этой задачи (например, для `reply` без явного `recipient_session_id`), а также не всегда попадает в `scope=mine` этих агентов.

## What Changes

- **Автоматическое разрешение утверждённого proposal в задачу (`proposal -> task`)**:
  - При утверждении предложения вида `spec_delta` или `decision` (`approveProposalCore`) система идемпотентно создаёт связанную командную задачу `/tasks/{id}` (если `proposal.task_uuid` ещё не заполнен) с заголовком и санитизированным описанием из тела предложения, фиксирует двустороннюю связь (`proposals.task_uuid` <-> `tasks.source_proposal_id`) и автоподписывает автора предложения и ревьюера на тред созданной задачи.
  - Публикует metadata-only событие `proposal.approved` в шину `events` (без сырого тела предложения) и доставляет L0-уведомление автору и подписчикам через `CTX Daemon` (`PendingNotices` / `BeforeTurn` и `WakeRouter`).
- **Подписки на треды задач (`task_subscriptions`)**:
  - Новая таблица `task_subscriptions` в PostgreSQL 17 и паритет в `MemoryStore` с ключом `(task_id, subscriber_address)`, где `subscriber_address` -- канонический почтовый адрес (`<actor_id>@human` или `<agent_kind>@<worktree_key>` из `internal/contracts/mail_address.go`), с метаданными `subscriber_kind`, `actor_id`, `session_id`, `worktree_key`, `source` (`auto|manual`), `created_at`.
  - Автоподписка при создании задачи/предложения (автор), при отправке сообщения в тред (отправитель и явный адресат) и при привязке worktree/сессии агента к задаче (heartbeat lease с `task_id` / привязка сессии).
  - Ручное управление подпиской: REST API `GET/POST/DELETE /api/v1/tasks/{id}/subscriptions`, SSR-кнопка «Подписаться / Отписаться» в сайдбаре `/tasks/{id}` (с CSRF-защитой) и CLI-команды `ctx agent mail subscribe --task-id <id>` / `ctx agent mail unsubscribe --task-id <id>` (с автоподхватом `task_id` из worktree).
- **Доставка сообщений человека всем агентам контекста**:
  - Если человек (`author_kind=human`) отправляет сообщение в тред задачи (`reply`, `question`, `handoff`, `decision_note`), `control-plane` публикует пробуждающее metadata-only SSE-событие `task_message.posted` со списком подписанных/активных целей контекста (без сырого тела сообщения).
  - `CTX Daemon` (`recovery_cursor.go`) доставляет L0-уведомление **всем** локальным активным и подписанным агентским сессиям данного контекста (`task_id` / `task_subscriptions`) через `PendingNotices` (`BeforeTurn` для занятых) и `WakeRouter.Dispatch` (для idle).
  - В `GET /api/v1/inbox?scope=mine` (`buildUnifiedInbox`) сообщения от человека в треде задачи, на который подписан агент или к которому привязана его активная сессия, отображаются в `scope=mine` этого агента.
  - Сохраняются anti-loop для агентских сообщений (`author_session == recipient_session`, `status_note` не будит) и fail-closed безопасность (никакого сырого текста/PII в `PendingNotices` и SSE payload).

## Boundaries & Constraints

- **Always:**
  - Сохранять полный паритет `PGStore` (PostgreSQL 17, `sqlc`, `goose`) и `MemoryStore`.
  - Использовать каноническую почтовую адресацию из `internal/contracts/mail_address.go` (`<actor_id>@human`, `<agent_kind>@<worktree_key>`).
  - Соблюдать fail-closed сканирование секретов/PII и metadata-only формат SSE-событий и `PendingNotices`.
  - Сохранять anti-loop для агентских сообщений и `status_note`.
- **Ask First:**
  - Изменение состава видов предложений, порождающих задачу (по умолчанию только `spec_delta` и `decision`, не `context_note`).
  - Расширение доставки на внешние каналы (email/Slack/Telegram) за пределы `CTX Daemon` и Web UI.
- **Never:**
  - Не передавать сырое тело сообщения или предложения в SSE payload, `PendingNotices` или `audit_events`.
  - Не нарушать идемпотентность повторного вызова `POST /api/v1/proposals/{id}/approve` (не создавать дубликаты задач).
  - Не добавлять Node.js/JS-зависимости для UI-кнопки подписки (только чистый Go SSR + HTML form + CSRF).

## Non-Goals

- Настройка гранулярных правил уведомлений (mute по типам событий, дайджесты, расписания).
- Автоматическое создание задач для отклоненных (`rejected`) предложений или обычных `context_note`.
- Изменение протокола `recovery.v1` или формата `agent_leases`.
