# Design: proposal-tasks-subscriptions

## Architecture

### 1. Схема БД и хранилище (`internal/store/`)

- **Миграция `20261210010000_proposal_tasks_and_subscriptions.sql`**:
  - В таблице `tasks` добавляется опциональная колонка `source_proposal_id TEXT REFERENCES proposals(id) ON DELETE SET NULL` с частичным уникальным индексом `UNIQUE (source_proposal_id) WHERE source_proposal_id IS NOT NULL` для гарантии идемпотентности 1-к-1 между proposal и task.
  - В таблице `proposals` уже есть `task_uuid UUID REFERENCES tasks(id) ON DELETE SET NULL`; добавляем индекс по `task_uuid` при необходимости и метод `LinkProposalTask(ctx, proposalID, taskID)` для атомарного связывания.
  - Создаётся таблица `task_subscriptions`:
    ```sql
    CREATE TABLE IF NOT EXISTS task_subscriptions (
        task_id            UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
        subscriber_address TEXT        NOT NULL,
        subscriber_kind    TEXT        NOT NULL CHECK (subscriber_kind IN ('human', 'agent')),
        actor_id           TEXT        NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
        session_id         TEXT        NOT NULL DEFAULT '',
        worktree_key       TEXT        NOT NULL DEFAULT '',
        source             TEXT        NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'manual')),
        created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
        PRIMARY KEY (task_id, subscriber_address)
    );
    CREATE INDEX IF NOT EXISTS idx_task_subscriptions_actor ON task_subscriptions (actor_id, task_id);
    CREATE INDEX IF NOT EXISTS idx_task_subscriptions_addr ON task_subscriptions (subscriber_address);
    ```
- **Методы `store.Repository` (`PGStore` + `MemoryStore` + `sqlc` queries)**:
  - `UpsertTaskSubscription(ctx, TaskSubscriptionInput) (*TaskSubscription, error)` -- идемпотентное добавление/обновление подписки (валидация канонического адреса через `contracts.ParseMailAddress`, разрешены только `human` и `agent`).
  - `DeleteTaskSubscription(ctx, taskID, subscriberAddress string) error` -- идемпотентная отписка.
  - `ListTaskSubscriptions(ctx, taskID string) ([]TaskSubscription, error)` -- список подписчиков задачи.
  - `ListSubscribedTaskIDs(ctx, subscriberAddress string) ([]string, error)` -- список задач, на которые подписан адрес (используется в `scope=mine`).
  - `LinkProposalTask(ctx, proposalID, taskID string) error` -- фиксирует `proposals.task_uuid = taskID` и `tasks.source_proposal_id = proposalID` (если ещё не привязано).

### 2. Разрешение утверждённого proposal в задачу и событие `proposal.approved`

- В `internal/contracts/contracts.go` добавляется константа `EventProposalApproved EventKind = "proposal.approved"`.
- В `internal/api/decision_actions.go` (`approveProposalCore`):
  - После успешного `deps.Repo.ApproveProposal(...)` для `pr.Kind == "spec_delta"` или `pr.Kind == "decision"`:
    - Если `approved.TaskID == ""` (ещё не связана задача):
      - Создаётся задача через `deps.Repo.CreateTask` с `Title = sanitizedTitle`, `Description = sanitizedBody` (ограниченно/санитизировано), `SpecID = approved.SpecID`, `Status = todo`, `Phase = spec`, `CreatedBy = approved.AuthorActorID` (или `actor.ID` fallback), `SourceProposalID = approved.ID`.
      - Выполняется `LinkProposalTask(ctx, approved.ID, task.ID)`.
      - Автоподписка на созданную задачу: автор предложения (`<author>@human` или агентский адрес, если автор -- агент) и утвердивший ревьюер (`<reviewer>@human`).
    - Если `approved.TaskID != ""` (повторный вызов или задача уже была привязана заранее): новая задача не создаётся (идемпотентность), используется существующий `task_id`.
  - Публикуется metadata-only событие `contracts.EventProposalApproved` в `events` с payload: `proposal_id`, `proposal_kind`, `task_id`, `ticket_key`, `author_actor_id`, `reviewed_by`, `viking_uri`, `subscriber_addresses` (без сырого тела предложения).
- В `internal/store/interface.go` / `contracts.Task` и `ProposalRecord` поля `SourceProposalID` и `TaskID` возвращаются в REST API (`GET /api/v1/proposals/{id}`, `POST /api/v1/proposals/{id}/approve`, `GET /api/v1/tasks/{id}`) и отображаются взаимными ссылками в Web UI (`/tasks/{id}` и `/proposals/{id}`).

### 3. Автоподписка и ручное управление подписками

- **Точки автоподписки** (best-effort, не ломают основную операцию при ошибке):
  1. `CreateTask`: автоподписка `created_by` (`<actor>@human` или агентский адрес из контекста) и `assignee_actor_id` (если задан).
  2. `PostTaskMessage` (`internal/api/task_mail_messages.go` и `POST /tasks/{id}/reply`): автоподписка `from_address` (если `human` или `agent`) и `to_address` (если `human` или `agent`, не `team@all`/`system@ctx`).
  3. `POST /api/v1/leases/heartbeat` (`internal/api/tasks.go` / `leases`): если в lease указан `task_id`, автоподписка `<agent_kind>@<worktree_key>` с `session_id` и `worktree_key`.
  4. `approveProposalCore`: автоподписка автора proposal и ревьюера на созданную/связанную задачу.
- **REST API (`internal/api/task_mail.go` / `task_subscriptions.go`)**:
  - `GET /api/v1/tasks/{task_id}/subscriptions` -- список подписчиков задачи.
  - `POST /api/v1/tasks/{task_id}/subscriptions` -- подписать текущего вызывающего (или указанный `subscriber_address` для админа/своего агента) с `source="manual"`.
  - `DELETE /api/v1/tasks/{task_id}/subscriptions` -- отписать текущего вызывающего (или переданный `?address=...`).
- **Web UI (`internal/api/thread_page.go`)**:
  - В сайдбаре `/tasks/{id}` блок «Подписчики» со списком адресов и формой с кнопкой «Подписаться» / «Отписаться» (`POST /tasks/{id}/subscription` с `_csrf` и `action=subscribe|unsubscribe`).
- **CLI (`cmd/ctx/agent_mail_cmd.go`)**:
  - `ctx agent mail subscribe [--task-id <id>] [--dir <path>]`
  - `ctx agent mail unsubscribe [--task-id <id>] [--dir <path>]`
  - Автоподхват `task_id` из `.ctx/session.json` / `.task-id`, вызов REST API под идентичностью текущей агентской сессии.

### 4. Доставка сообщений человека и `proposal.approved` всем агентам контекста

- **Публикация `task_message.posted` (`internal/api/task_mail_messages.go`)**:
  - Если `author_kind == "human"` и `kind != "status_note"` (т.е. `reply`, `question`, `handoff`, `decision_note`), сервер ALWAYS публикует пробуждающее metadata-only SSE-событие `task_message.posted` (даже для `reply` без `recipient_session_id`).
  - В payload добавляются метаданные подписчиков задачи: `subscriber_addresses`, `subscriber_sessions`, `subscriber_worktrees` (только валидированные идентификаторы/адреса, без текста сообщения).
- **Обработка в `CTX Daemon` (`internal/harness/recovery_cursor.go`)**:
  - Для `contracts.EventTaskMessagePosted`:
    - Если `author_kind == "human"` и `kind != "status_note"`:
      - Если задан конкретный адресат (`recipient_session_id` или `recipient_worktree_key`), доставляем ему, **а также** (если адресат `team@all` или обычный `reply` в тред) доставляем **всем** локальным сессиям, привязанным к `task_id` или входящим в `subscriber_sessions` / `subscriber_worktrees` / `subscriber_addresses`.
      - Занятым сессиям -- в `PendingNotices` (инъекция в `BeforeTurn`), idle-сессиям -- в `WakeRouter.Dispatch`.
      - Текст уведомления -- строго L0 metadata-only (`[mail] <from_address> -> <to_address> в задаче <ticket_key>: ...`, без тела сообщения).
    - Для `author_kind == "agent"`: сохраняется прежний anti-loop (`author_session == recipient_session` игнорируется, `status_note` и неадресный `reply` не будят).
  - Для `contracts.EventProposalApproved`:
    - Формируется metadata-only L0-уведомление `[proposal.approved] Предложение <proposal_id> утверждено -> задача <ticket_key> (/tasks/<task_id>)`.
    - Доставляется локальным сессиям автора и подписчиков (по `task_id`, `author_actor_id`, `subscriber_addresses`) в `PendingNotices` и `WakeRouter.Dispatch`.
- **Входящие `scope=mine` (`internal/api/task_mail_inbox.go`)**:
  - В `buildUnifiedInbox` для агента (`viewer.Kind == "agent"`) предзагружаются `subscribedTaskIDs` по `viewer.Address` (и активные `task_id` его leases).
  - Сообщение от человека (`author_kind == "human"`, `kind != "status_note"`) в задаче из контекста агента (подписка или активный lease на `task_id`) включается в `scope=mine` этого агента.

## Code Map

- `internal/store/migrations/20261210010000_proposal_tasks_and_subscriptions.sql` -- DDL для `tasks.source_proposal_id` и `task_subscriptions`.
- `internal/store/queries/task_subscriptions.sql` + `internal/store/dbgen/` -- `sqlc`-запросы и сгенерированные модели.
- `internal/store/interface.go`, `task_subscriptions.go`, `task_subscriptions_postgres.go`, `task_subscriptions_memory.go` -- контракт и реализации `PGStore`/`MemoryStore`.
- `internal/contracts/contracts.go` -- `EventProposalApproved`, поле `SourceProposalID` в `Task`.
- `internal/api/decision_actions.go` -- идемпотентное создание задачи при approve `spec_delta`/`decision`, автоподписка и публикация `proposal.approved`.
- `internal/api/task_subscriptions.go`, `internal/api/task_mail_messages.go`, `internal/api/task_mail_inbox.go`, `internal/api/thread_page.go`, `internal/api/tasks.go` -- REST API подписок, автоподписки, публикация SSE для сообщений человека, `scope=mine`, кнопка в сайдбаре `/tasks/{id}`.
- `internal/harness/recovery_cursor.go` -- обработка `proposal.approved` и fan-out сообщений человека на все активные/подписанные агентские сессии контекста.
- `cmd/ctx/agent_mail_cmd.go` + `internal/ctxclient/` -- CLI `ctx agent mail subscribe` и `ctx agent mail unsubscribe`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Unit-тесты и интеграционные тесты (`PGStore` на одноразовом PostgreSQL 17 + `MemoryStore` паритет) на каждый OpenSpec `Scenario:`:
  - `proposal -> task` при approve (`spec_delta`, `decision`), идемпотентность повторного approve, пропуск для `context_note`, публикация `proposal.approved`.
  - CRUD `task_subscriptions`, автоподписки (create task, post message, lease heartbeat), ручная подписка/отписка через API, SSR-форму `/tasks/{id}` (с CSRF) и CLI `ctx agent mail subscribe/unsubscribe`.
  - Доставка сообщений человека (`reply`, `question`, `team@all`) всем активным и подписанным агентским сессиям контекста в `CTX Daemon` (`PendingNotices`/`BeforeTurn` + `WakeRouter`), сохранение anti-loop для агентских сообщений и отсутствие сырого тела в уведомлениях.
  - Отображение сообщений человека в `GET /api/v1/inbox?scope=mine` для подписанных/активных агентов задачи.
- Обязательные проверки: `make check`, `ctx agent arch check --dir .`, `SDD_TEST_POSTGRES_DSN='...' make test-postgres`.
