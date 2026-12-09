# Delta Spec: tasks-and-agent-mail (agent-mail-addressing)

## ADDED Requirements

### Requirement: Разделение идентичности человека и ИИ-агентов через каноническую почтовую адресацию (`From` / `To`)
Система SHALL разделять почтовую идентичность человека и ИИ-агентов поверх существующих `actors` и `agent_sessions` с помощью канонических адресов `from_address` и `to_address` (и поля `recipient_kind` в `human|agent|team`), хранимых в `task_messages` (PostgreSQL 17 и `MemoryStore` с полным паритетом и обратной совместимостью для исторических записей):
- человек (cookie-сессия Web UI или `ExplicitHuman`): `<actor_id>@human`;
- ИИ-агент в worktree: `<agent_kind>@<worktree_key>` (или `<agent_kind>@<actor_id>` при отсутствии `worktree_key`);
- командная рассылка (broadcast): `team@all`;
- системное сообщение: `system@ctx`.

Сервер MUST вычислять `from_address` исключительно из контекста аутентификации и никогда не доверять значению от клиента. Проверка self-send MUST сравнивать канонические адреса (`from_address == to_address`), а не только `author_actor_id == recipient_actor_id`, позволяя человеку `<actor>@human` адресовать сообщения своему агенту `<agent>@<worktree>` (и обратно) при одинаковом `actor_id`.

#### Scenario: Человек `admin@human` адресует сообщение своему агенту `agy@<worktree>` без сброса адресата
- **GIVEN** задача `T` имеет активный `agent_lease` актора `admin` (`agent_kind=agy`, `session_id=sess-1`, `worktree_key=sdd-harness/feat-mail`)
- **WHEN** человек `admin` отправляет сообщение через `POST /tasks/{T}/reply` или `POST /api/v1/tasks/{T}/messages` с `to_address="agy@sdd-harness/feat-mail"`
- **THEN** сообщение сохраняется с `from_address="admin@human"`, `to_address="agy@sdd-harness/feat-mail"`, `recipient_kind="agent"`, `recipient_actor_id="admin"`, `recipient_session_id="sess-1"`, `recipient_worktree_key="sdd-harness/feat-mail"`, и адресат не сбрасывается

#### Scenario: Исторические сообщения без заполненных `from_address`/`to_address` читаются с детерминированными адресами
- **GIVEN** в `task_messages` существует историческая запись с пустыми `from_address` и `to_address`, `author_kind="agent"`, `author_actor_id="admin"`, `author_agent="codex"`, `recipient_actor_id="alice"`
- **WHEN** сообщение читается через `GetTaskMessage` или `ListTaskMessages`
- **THEN** система детерминированно возвращает `from_address="codex@admin"` и `to_address="alice@human"` без нарушения внешних ключей PostgreSQL

### Requirement: Разделение входящих (`scope=mine`) для человека и агента под одним `actor_id`
`GET /api/v1/inbox` и `buildUnifiedInbox` SHALL определять почтовую идентичность вызывающего (`human` по cookie/`ExplicitHuman` либо `agent` по `session_id`/`worktree_key`) при фильтрации `scope=mine`. Сообщения от `<actor>@human`, адресованные `<agent>@<worktree>` (или неотвеченные `question`/`handoff` с `to_address="team@all"` от человека), MUST попадать в `scope=mine` соответствующего агента даже при совпадении `actor_id`. Сообщения от `<agent>@<worktree>`, адресованные `<actor>@human`, MUST попадать в `scope=mine` человека в Web UI.

#### Scenario: Сообщение человека попадает в `scope=mine` агента, а ответ агента -- в `scope=mine` человека
- **GIVEN** человек `admin@human` и агент `agy@sdd-harness/feat-mail` (`session_id=sess-1`) работают под общим `actor_id="admin"`
- **WHEN** человек отправляет `question` на `agy@sdd-harness/feat-mail`, а затем агент отправляет `question` на `admin@human`
- **THEN** запрос `GET /api/v1/inbox?scope=mine` от имени агента (`sess-1`) включает сообщение человека, а запрос `GET /api/v1/inbox?scope=mine` от имени человека (cookie-сессия `admin`) включает сообщение агента

### Requirement: Доставка сообщений человека в `CTX Daemon` (`PendingNotices`, `BeforeTurn`, `WakeRouter`)
При получении события `task_message.posted` с `author_kind="human"` `CTX Daemon` (`recovery_cursor.go`) MUST NOT отбрасывать уведомление из-за совпадения `author_actor_id == recipient_actor_id`. Если заданы `recipient_session_id` или `recipient_worktree_key`, демон MUST доставлять L0-подсказку с `from_address` и `to_address` (без тела сообщения) целевой агентской сессии в `PendingNotices` (для инъекции в `BeforeTurn` занятой сессии) и в `WakeRouter.Dispatch` (для idle-сессии). Если человек отправил `question`/`handoff` на `team@all` в задаче `task_id`, демон MUST доставить уведомление активным локальным агентским сессиям этой задачи. Anti-loop инвариант MUST сохраняться: агентская сессия не будит саму себя (`author_session == recipient_session`), а `status_note` не вызывает пробуждение.

#### Scenario: Сообщение человека `admin@human` в Web UI доставляется локальному агенту `admin` в `BeforeTurn` и `WakeRouter`
- **GIVEN** в `CTX Daemon` зарегистрированы две локальные сессии актора `admin`: занятая (`IsBusy=true`, `session_id=sess-busy`) и ожидающая (`IsBusy=false`, `session_id=sess-idle`)
- **WHEN** приходит SSE-событие `task_message.posted` с `author_kind="human"`, `author_actor_id="admin"`, `from_address="admin@human"`, `recipient_actor_id="admin"`, `recipient_session_id="sess-busy"` (а затем аналогичное событие для `sess-idle`)
- **THEN** для `sess-busy` уведомление с `admin@human` попадает в `PendingNotices` и выдается в ближайшем `BeforeTurn`, а для `sess-idle` вызывается `WakeRouter.Dispatch`

### Requirement: Отображение почтовых заголовков `From` -> `To` и выбор агента-получателя в Web UI
Страница треда задачи (`/tasks/{id}`) SHALL отображать для каждого сообщения явные почтовые заголовки `From` (`from_address` с различимым бейджем человека или агента) и `To` (`to_address` или `Всей команде`). Выпадающий список «Кому» в форме ответа (`#reply-box`) SHALL включать активных агентов задачи (`<agent_kind>@<worktree_key>`) наряду с участниками-людьми (`<actor_id>@human`) и `Всей команде (team@all)`. Нажатие «Ответить» на реплику агента SHALL подставлять адрес этого агента в форму ответа.

#### Scenario: В треде задачи отображаются `From`/`To` и активный агент доступен в списке «Кому»
- **GIVEN** в задаче `T` есть активный агент `agy@sdd-harness/feat-mail` и сообщение от него к `admin@human`
- **WHEN** человек `admin` открывает `GET /tasks/{T}`
- **THEN** карточка сообщения отображает `agy@sdd-harness/feat-mail` и `admin@human`, а выпадающий список «Кому» содержит опцию `agy@sdd-harness/feat-mail`
