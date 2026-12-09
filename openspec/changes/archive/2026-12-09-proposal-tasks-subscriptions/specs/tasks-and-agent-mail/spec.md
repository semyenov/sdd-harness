# Delta Specification: tasks-and-agent-mail

## ADDED Requirements

### Requirement: Автоматическое разрешение утверждённого proposal в командную задачу и событие `proposal.approved`
При утверждении предложения вида `spec_delta` или `decision` (`POST /api/v1/proposals/{id}/approve`) `control-plane` SHALL идемпотентно создавать связанную командную задачу в таблице `tasks` (если `proposal.task_uuid` ещё не заполнен) с заголовком и санитизированным описанием из тела предложения, фиксировать двустороннюю связь (`proposals.task_uuid` <-> `tasks.source_proposal_id`) и автоматически подписывать автора предложения и утвердившего ревьюера на тред этой задачи. Повторный вызов `approve` для уже утверждённого предложения MUST NOT создавать дубликат задачи. После утверждения система MUST публиковать metadata-only событие `proposal.approved` (без сырого тела предложения) в шину `events`, а `CTX Daemon` MUST доставлять L0-уведомление об утверждении и ссылке на задачу `/tasks/{id}` локальным сессиям автора и подписчиков через `PendingNotices` (`BeforeTurn`) и `WakeRouter.Dispatch`.

#### Scenario: Утверждение `spec_delta` создаёт связанную задачу и доставляет `proposal.approved`
- **GIVEN** в хранилище есть ожидающее предложение `P1` вида `spec_delta` от автора `dev-1` без привязанного `task_uuid`
- **WHEN** администратор `admin` утверждает `P1` через `POST /api/v1/proposals/{P1}/approve` и затем повторно вызывает `approve` с тем же `expected_sha256`
- **THEN** создаётся ровно одна задача `T1` с описанием из тела `P1`, `P1.task_id == T1.id`, `T1.source_proposal_id == P1.id`, `dev-1@human` и `admin@human` подписаны на `T1`, а в шину `events` публикуется metadata-only событие `proposal.approved`, доставляемое `CTX Daemon`

#### Scenario: Предложение вида `context_note` не создаёт задачу автоматически
- **GIVEN** ожидающее предложение `P2` вида `context_note` без `task_uuid`
- **WHEN** администратор утверждает `P2` через `POST /api/v1/proposals/{P2}/approve`
- **THEN** предложение переходит в `approved` и публикуется в OpenViking, но новая запись в `tasks` не создаётся

### Requirement: Подписки на треды задач (`task_subscriptions`) для людей и агентов
Хранилище (`PGStore` и `MemoryStore` с полным паритетом) SHALL поддерживать таблицу `task_subscriptions` с первичным ключом `(task_id, subscriber_address)`, где `subscriber_address` -- валидированный канонический почтовый адрес (`<actor_id>@human` или `<agent_kind>@<worktree_key>` из `internal/contracts/mail_address.go`). Система MUST автоматически подписывать участников при: (1) создании задачи или разрешении proposal в задачу (автор и назначенный исполнитель), (2) отправке сообщения в тред (отправитель и явный адресат `human`/`agent`), (3) привязке worktree/сессии агента к задаче (`heartbeat` lease с `task_id`). Для ручного управления система SHALL предоставлять REST API (`GET/POST/DELETE /api/v1/tasks/{task_id}/subscriptions`), кнопку «Подписаться / Отписаться» с CSRF-защитой в сайдбаре `/tasks/{id}` и CLI-команды `ctx agent mail subscribe` / `ctx agent mail unsubscribe` (с автоподхватом `--task-id` из worktree).

#### Scenario: Автоподписка при создании задачи, отправке сообщения и lease heartbeat
- **GIVEN** задача `T` создана человеком `admin`, затем агент `agy@sdd-harness/feat-sub` привязывает lease к `T`, а человек `alice` отправляет сообщение в тред `T`
- **WHEN** выполняется `GET /api/v1/tasks/{T}/subscriptions`
- **THEN** список подписчиков содержит канонические адреса `admin@human`, `agy@sdd-harness/feat-sub` и `alice@human` без дубликатов

#### Scenario: Ручная подписка и отписка через Web UI и CLI
- **GIVEN** задача `T` и аутентифицированный человек `bob` (Web UI) и агент `codex@sdd-harness/feat-cli` (CLI)
- **WHEN** `bob` нажимает «Подписаться» и затем «Отписаться» в сайдбаре `/tasks/{T}`, а агент выполняет `ctx agent mail subscribe --task-id <T>` и затем `ctx agent mail unsubscribe --task-id <T>`
- **THEN** подписки `bob@human` и `codex@sdd-harness/feat-cli` идемпотентно добавляются и удаляются из `task_subscriptions`

## MODIFIED Requirements

### Requirement: Разделение входящих (`scope=mine`) для человека и агента под одним `actor_id`
`GET /api/v1/inbox` и `buildUnifiedInbox` SHALL определять почтовую идентичность вызывающего (`human` по cookie/`ExplicitHuman` либо `agent` по `session_id`/`worktree_key`) при фильтрации `scope=mine`. Сообщения от `<actor>@human`, адресованные `<agent>@<worktree>`, а также любые не-`status_note` сообщения от человека (`author_kind="human"`) в треде задачи, на который агент подписан в `task_subscriptions` или к которому привязан его активный lease, MUST попадать в `scope=mine` соответствующего агента даже при совпадении `actor_id`. Сообщения от `<agent>@<worktree>`, адресованные `<actor>@human`, MUST попадать в `scope=mine` человека в Web UI.

#### Scenario: Сообщение человека в тред задачи попадает в `scope=mine` всех подписанных агентов контекста
- **GIVEN** к задаче `T` подписаны два агента: `agy@sdd-harness/feat-a` (`session_id=sess-a`) и `codex@sdd-harness/feat-b` (`session_id=sess-b`)
- **WHEN** человек `admin@human` отправляет обычный `reply` в тред `T` (с `to_address="team@all"`)
- **THEN** запросы `GET /api/v1/inbox?scope=mine` от имени `sess-a` и от имени `sess-b` оба включают это сообщение человека

### Requirement: Доставка сообщений человека в `CTX Daemon` (`PendingNotices`, `BeforeTurn`, `WakeRouter`)
При получении события `task_message.posted` с `author_kind="human"` и `kind != "status_note"` `CTX Daemon` (`recovery_cursor.go`) MUST NOT отбрасывать уведомление из-за совпадения `author_actor_id == recipient_actor_id` или из-за вида `reply`. Демон MUST доставлять metadata-only L0-подсказку с `from_address` и `to_address` (без сырого тела сообщения) **всем** локальным активным и подписанным агентским сессиям данного контекста (`task_id`, `recipient_session_id`, `recipient_worktree_key` и подписчикам из `task_subscriptions`): занятым сессиям -- в `PendingNotices` (для инъекции в `BeforeTurn`), idle-сессиям -- в `WakeRouter.Dispatch`. Anti-loop инвариант MUST сохраняться: агентская сессия не будит саму себя (`author_session == recipient_session`), а `status_note` и неадресный агентский `reply` не вызывают пробуждение.

#### Scenario: Сообщение человека в тред задачи доставляется всем активным и подписанным агентам контекста без утечки тела
- **GIVEN** в `CTX Daemon` зарегистрированы две локальные сессии в контексте задачи `T`: занятая `sess-busy` (`IsBusy=true`) и ожидающая `sess-idle` (`IsBusy=false`)
- **WHEN** человек `admin@human` отправляет `reply` с конфиденциальным текстом в тред `T` (без явного `recipient_session_id`)
- **THEN** `sess-busy` получает L0-уведомление в `PendingNotices` (доступное в `BeforeTurn`), `sess-idle` пробуждается через `WakeRouter.Dispatch`, и ни одно уведомление не содержит сырого текста сообщения
