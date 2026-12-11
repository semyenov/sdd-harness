# Capability: tasks-and-agent-mail

Реестр командных задач, сессий агентов, владений worktree и асинхронной почты координирует совместную работу людей и нескольких автономных агентов в CTX Hub. Спецификация описывает автогенерацию ключей тикетов, синхронизацию описаний, эксклюзивные и presence-leases, обнаружение файловых конфликтов, меж-агентную почту с квотами в PostgreSQL и отказоустойчивое ожидание ответов.

## Requirements

### Requirement: Командный реестр задач, автогенерация `ticket_key` (`SDD-N`) и оптимистичная конкурентность
`control-plane` SHALL предоставлять REST API (`GET/POST /api/v1/tasks`, `GET/PATCH /api/v1/tasks/{id}`) и SSR-страницы `/tasks` и `/tasks/{id}` поверх таблицы `tasks` с поддержкой статусов (`todo`, `in_progress`, `in_review`, `done`, `archived`), SDD-фаз (`spec`, `implement`, `review`), `change_slug`, `spec_id`, `pinned_uris` (строго в префиксе `viking://resources/`) и оптимистичной конкурентности по `expected_revision` (`409 Conflict` при несовпадении). При вызове `CreateTask` система MUST определять `ticket_key` по строгому приоритету: (1) явно переданный `ticket_key`, (2) префикс тикета `^[A-Za-z]{2,10}-[0-9]+(?:-|$)` из `change_slug` в верхнем регистре, (3) следующий свободный последовательный ключ `SDD-<N>` (`task_ticket_seq` в PostgreSQL или монотонный счетчик в `MemoryStore` с пропуском уже занятых ключей). Создание и обновление задачи SHALL публиковать события `task.created` и `task.updated` в шину `events`.

#### Scenario: Авторазрешение приоритета `ticket_key` и пропуск занятых `SDD-N`
- **GIVEN** в хранилище уже существует задача с `ticket_key = "SDD-1"`
- **WHEN** создаются три задачи: с явным `ticket_key = "CUSTOM-7"`, с пустым `ticket_key` и `change_slug = "riskint-169-oauth"`, и с пустым `ticket_key` и `change_slug = "fix-ui-bug"`
- **THEN** задачи получают ключи `"CUSTOM-7"`, `"RISKINT-169"` и `"SDD-2"` соответственно

#### Scenario: Отклонение устаревшего `expected_revision` и запрещенного `pinned_uri`
- **GIVEN** задача с `revision = 2` и аутентифицированный участник `member`
- **WHEN** участник отправляет `PATCH /api/v1/tasks/{id}` с `expected_revision = 1` либо `POST /api/v1/tasks` с `pinned_uris = ["viking://user/admin/private.md"]`
- **THEN** устаревшая ревизия отклоняется с `409 Conflict` (с указанием текущей ревизии `2`), а URI вне `viking://resources/` отклоняется с `422 Unprocessable Entity`

### Requirement: Автосинхронизация описания задачи из `proposal.md` и очистка при завершении задачи
При публикации чекпоинта (`PublishCheckpoint`) для изменения с привязанным `TaskID` клиент `internal/ctxclient` MUST best-effort извлекать человекочитаемый заголовок и описание (`## Why` и `## What Changes` без YAML frontmatter) из `openspec/changes/<change>/proposal.md` и обновлять задачу через `PATCH /api/v1/tasks/{id}`, если `description` пусто или `title` совпадает со slug изменения; уже заполненное вручную описание задачи MUST NOT перезаписываться. При переводе задачи в статус `done` или `archived` через `UpdateTask` система MUST автоматически переводить все связанные активные `agent_leases` в состояние `released` (с очисткой `waiting_page_id`), автоматически закрывать открытые `action_pages` этой задачи с записью аудита и события `action_page.closed`, а страница `/tasks` MUST NOT показывать live-бейдж агента для завершенных и архивных задач.

#### Scenario: Пустое описание заполняется из `proposal.md`, а ручное описание сохраняется
- **GIVEN** две привязанные к задачам ветки с `proposal.md` (содержащим YAML frontmatter, `## Why` и `## What Changes`): у задачи `T1` пустое описание и `title == slug`, а у задачи `T2` заданы ручные `title` и `description`
- **WHEN** вызывается `PublishCheckpoint` для обеих задач
- **THEN** `T1` обновляется очищенным заголовком и описанием без YAML frontmatter через `PATCH /api/v1/tasks/{id}`, а для `T2` запрос `PATCH` не выполняется

#### Scenario: Завершение задачи освобождает активные leases и закрывает открытые ActionPage
- **GIVEN** задача `T` имеет активный `agent_lease` (`state=waiting_human`, `waiting_page_id=P1`) и открытую страницу действия `P1`
- **WHEN** выполняется `PATCH /api/v1/tasks/{T}` со `status = done`
- **THEN** связанный `agent_lease` переходит в `state = released` с пустым `waiting_page_id`, страница `P1` переходит в `status = closed`, а карточка `T` на `GET /tasks` больше не отображает live-бейдж агента

### Requirement: Первоклассный реестр `agent_sessions` и ссылочная целостность `FOREIGN KEY`
Хранилище (`PGStore` и `MemoryStore` с полным паритетом) SHALL поддерживать таблицу `agent_sessions` (`id`, `actor_id`, `agent_kind`, `repo_name`, `worktree_key`, `status` в `active|idle|ended`, `started_at`, `last_seen_at`, `ended_at`) с операциями `UpsertAgentSession`, `GetAgentSession`, `ListAgentSessions` и `EndAgentSession`. Захват или heartbeat lease (`AcquireOrHeartbeatAgentLease`) SHALL автоматически переводить соответствующую запись `agent_sessions` в `active`, а освобождение lease (`ReleaseAgentLease`) -- в `idle`. В PostgreSQL опциональные ссылки на акторов (`recipient_actor_id`, `closed_by` в `action_pages` и `task_messages`) MUST храниться как `NULL` при отсутствии значения и проверяться реальными `FOREIGN KEY REFERENCES actors(id) ON DELETE SET NULL`, а `materials.current_version_id` и `publication_intents` MUST обеспечивать целостность `FOREIGN KEY` на `material_versions(id)` и `blobs(sha256)`.

#### Scenario: Синхронизация `agent_sessions` по жизненному циклу lease и проверка `FOREIGN KEY`
- **GIVEN** в PostgreSQL зарегистрирован актор `alice` и применены все миграции
- **WHEN** для `alice` выполняются `AcquireOrHeartbeatAgentLease` (`session_id="sess-1"`), `ReleaseAgentLease`, `EndAgentSession("sess-1")`, а также создается `action_page` с пустым `recipient_actor_id` и предпринимается попытка записи с несуществующим `recipient_actor_id="ghost"`
- **THEN** `agent_sessions` последовательно принимает статусы `active`, `idle` и `ended` (с `ended_at`), пустой `recipient_actor_id` сохраняется как `NULL` и читается в Go как `""`, а ссылка на `"ghost"` отклоняется PostgreSQL с ошибкой внешнего ключа (`23503`)

### Requirement: Эксклюзивные worktree leases, presence-leases на общих ветках и защищенный takeover/release
`control-plane` SHALL хранить владения в `agent_leases` по логическому ключу `worktree_key` (никогда не сохраняя сырые файловые пути хоста) с TTL в диапазоне `[15s..600s]` (по умолчанию `120s`), предоставляя `POST /api/v1/leases/heartbeat`, `POST /api/v1/leases/takeover`, `POST /api/v1/leases/release` и `GET /api/v1/leases` с fail-closed сканированием текстовых полей (`activity_summary`, `conflict_summary`, `task_progress`) и ACL-редактированием `waiting_page_id`. Для параллельных IDE-сессий на общих ветках (`main`/`master`) локальный демон SHALL публиковать неэксклюзивные presence-leases с ключом `<repo>/<branch>@<agent_kind>`, позволяя нескольким агентам одновременно присутствовать на `main` и быть адресуемыми через `ctx agent lease list` и `peer-consult`. Попытка другой активной сессии захватить занятый эксклюзивный `worktree_key` через `heartbeat` MUST возвращать `409 Conflict` с текущим держателем, а `POST /api/v1/leases/takeover` (`ctx agent lease takeover`) и `POST /api/v1/leases/release` MUST разрешаться только владельцу (`actor_id`) или `RoleAdmin` (`403 Forbidden` для остальных), фиксируя событие `agent_lease.updated` в SSE и `audit_events`.

#### Scenario: Конфликт эксклюзивного lease, запрет чужого takeover и успешный перехват владельцем
- **GIVEN** активный неистекший lease `dev-1` (`agent_kind=agy`, `session_id=sess-1`) на `worktree_key=sdd-harness/feat-w2`
- **WHEN** `dev-1` (`sess-2`) вызывает `POST /api/v1/leases/heartbeat`, затем посторонний `dev-2` (`member`) вызывает `POST /api/v1/leases/takeover`, а затем `dev-1` (`sess-2`) вызывает `POST /api/v1/leases/takeover`
- **THEN** `heartbeat` от `sess-2` возвращает `409 Conflict` с данными `sess-1`, `takeover` от `dev-2` отклоняется с `403 Forbidden`, а `takeover` от `dev-1` (`sess-2`) атомарно переводит lease на `sess-2`, пишет `audit_events` и публикует metadata-only SSE `agent_lease.updated`

#### Scenario: Параллельные presence-leases разных агентов на `main` не конфликтуют
- **GIVEN** две живые IDE-сессии `agy` и `codex` работают на общей ветке `main` репозитория `sdd-harness`
- **WHEN** локальный демон синхронизирует presence-leases через `POST /api/v1/leases/heartbeat`
- **THEN** в `agent_leases` одновременно активны независимые записи `sdd-harness/main@agy` и `sdd-harness/main@codex`, обе видны в `GET /api/v1/leases?active_only=true` и доступны для адресации `peer-consult`

### Requirement: Обнаружение конфликтов владения файлами между параллельными worktree
Система SHALL предотвращать конфликты одновременного редактирования одних и тех же файлов в разных worktree одного репозитория на двух уровнях: при старте параллельных волн по пересечению `owned_paths` из YAML frontmatter `proposal.md` (fail-closed отказ до создания или активации конфликтующей волны) и в рантайме через in-memory проверку `CheckFileOverlapConflict` (`<0.1ms`, без обращения к диску и сети, с исключением служебных путей `openspec/changes/`, `.ctx/`, `.git/`). При обнаружении пересечения в рантайме хук MUST блокировать параллельную правку с подсказкой координации через peer-mail без утечки абсолютных путей хоста и передавать санитизированный `conflict_summary` в `agent_leases` для отображения в `/agents`, `/tasks/{id}` и `ctx agent lease list`.

#### Scenario: Блокировка параллельной правки пересекающегося файла и отказ при пересечении `owned_paths`
- **GIVEN** активный worktree `wt-1` уже изменил `internal/api/tasks.go` (либо объявил его в `owned_paths` своего `proposal.md`)
- **WHEN** параллельный worktree `wt-2` того же репозитория пытается отредактировать `internal/api/tasks.go` либо стартовать волну с пересекающимся `owned_paths`
- **THEN** рантаймовая проверка блокирует правку с подсказкой peer-mail без абсолютного пути хоста, а старт волны отклоняется fail-closed с указанием конфликтующих путей и веток

### Requirement: Асинхронная почта задачи (`task_messages`), передача владения (`task_handoffs`) и меж-агентный `consult` / `draft_answer`
`control-plane` SHALL хранить неизменяемые сообщения `task_messages` видов `question`, `reply`, `handoff`, `decision_note`, `status_note`, `consult` и `draft_answer` с fail-closed сканированием секретов/PII, идемпотентностью по `(author_actor_id, idempotency_key)`, привязкой `requirement_ref`/`version_ref` и единым ACL (`team` vs `restricted`). Заметки L0 (`status_note`) и обычные `reply` без адресного `recipient_session_id` MUST NOT публиковать пробуждающее SSE-событие. Меж-агентный `consult` (адресуемый по `recipient_actor_id`, `recipient_session_id` или `recipient_worktree_key`) MUST обеспечивать `max_hops=2`, отклонять циклы и self-consult (`422 Unprocessable Entity`), ограничивать цепочку `max_peer_turns=4` последовательными ходами агентов без ответа человека (`409 Conflict`) и не изменять владельца задачи; `draft_answer` MUST автоматически создавать связанную `L2` `signoff` ActionPage для найденного через `MAINTAINERS` или явно указанного подписанта-человека. Записи `task_handoffs` SHALL обеспечивать переходы `open -> accepted -> completed` и `open -> declined`, атомарно обновляя `tasks.assignee_actor_id` (с инкрементом `revision`) и передавая или освобождая lease прежнего владельца при `transfer_lease=true`.

#### Scenario: Ограничения меж-агентного `consult`, создание `L2 signoff` для `draft_answer` и тихая L0-заметка `status_note`
- **GIVEN** назначен мейнтейнер `dev-2` для capability `action-pages` и активна цепочка из двух `consult` (`hop_count=2`)
- **WHEN** агент пытается отправить третий `consult` (или вернуть `consult` обратно автору), затем отправляет `kind=draft_answer` с `capability=action-pages` и `kind=status_note`
- **THEN** третий или циклический `consult` отклоняется с `422 Unprocessable Entity`, `draft_answer` создает `L2` ActionPage (`kind=signoff`, `recipient_actor_id=dev-2`) со ссылкой в `task_messages.action_page_id`, а `status_note` сохраняется без публикации пробуждающего SSE-события

#### Scenario: Принятие `handoff` атомарно переводит исполнителя и lease, а отклонение сохраняет прежнего владельца
- **GIVEN** задача назначена на `dev-1` с активным lease на `wt-1` и двумя открытыми `task_handoffs` (`H1`, `H2`) на `dev-2` с `transfer_lease=true`
- **WHEN** `dev-2` отклоняет `H1` (`POST /api/v1/handoffs/{H1}/decline`), затем принимает `H2` (`POST /api/v1/handoffs/{H2}/accept`) и повторяет `accept` для `H2`
- **THEN** отклонение `H1` не меняет `assignee_actor_id` и lease, принятие `H2` атомарно назначает `dev-2` с увеличением `revision` и передает/освобождает lease `dev-1`, а повторный `accept` возвращает `409 Conflict`

### Requirement: UTF-8 безопасные квоты на advisory lock в PostgreSQL и отказоустойчивый `ctx agent mail wait`
`PGStore.PostTaskMessage` MUST сериализовать проверку почасовых квот агента (`20/час` для почты, `10/час` для `consult`, возвращая `429 Too Many Requests` при превышении) и лимита ходов `max_peer_turns` через `pg_advisory_xact_lock(hashtextextended($1, 0))` с UTF-8 безопасным ключом без NUL-байтов (`0x00`) и явным префиксированием длин полей (`task_mail_quota:<len>:<author>:<len>:<recipient>`). Команда `ctx agent mail wait` (с автоподхватом `task_id` из `.ctx/session.json` или `.task-id`) SHALL сначала проверять текущее состояние треда в БД (немедленно возвращая уже записанный ответ на `--message-id` или последний `reply`/`decision_note` после крайнего `question`/`handoff`, игнорируя `status_note`), а затем совмещать поток `recovery.v1` SSE с экспоненциальным переподключением и фоновым опросом БД каждую `1s`, гарантируя доставку ответа даже при обрывах SSE и для тихих `reply`.

#### Scenario: UTF-8 безопасный ключ advisory lock исключает коллизии и NUL-байты в PostgreSQL 17
- **GIVEN** пары `(authorActorID, recipientActorID)`: `("a:b", "c")`, `("a", "b:c")` и строка с встроенным NUL-байтом `"\x00"`
- **WHEN** `PGStore.PostTaskMessage` формирует ключ блокировки через `taskMailQuotaLockKey` и выполняет `pg_advisory_xact_lock(hashtextextended($1, 0))`
- **THEN** формируются валидные UTF-8 строки без байта `0x00`, пары `("a:b", "c")` и `("a", "b:c")` дают разные ключи, а квота корректно применяется на PostgreSQL 17 без ошибки кодировки

#### Scenario: `ctx agent mail wait` доставляет ответ при обрыве SSE и для тихого `reply`
- **GIVEN** в треде задачи опубликован `question`, после чего человек отправляет обычный `reply` (не публикующий пробуждающее SSE-событие), а SSE-соединение агента временно обрывается
- **WHEN** агент запускает `ctx agent mail wait --dir <worktree>` (как до, так и после записи ответа)
- **THEN** команда автоматически определяет `task_id` из worktree, находит ответ через первичную проверку БД или `1s` fallback-опрос / переподключение SSE и возвращает JSON-конверт с `reply` и `thread_url`

### Requirement: Кумулятивный порог уровней гейтов (L1+/L2+/L3) во Входящих

Фильтр `gate` в единой ленте Входящих (`/inbox` и `GET /api/v1/inbox`) и в счётчиках вкладок SHALL работать как кумулятивный порог важности: пустой `gate` возвращает все уровни `L0`-`L3`, `gate=L1` возвращает `L1`, `L2` и `L3`, `gate=L2` возвращает `L2` и `L3`, а `gate=L3` возвращает только `L3`.

#### Scenario: Пустой фильтр gate возвращает все уровни L0-L3
- **WHEN** пользователь открывает `/inbox?scope=all` без параметра `gate` при наличии записей уровней `L0`, `L1`, `L2` и `L3`
- **THEN** в выдаче присутствуют записи всех уровней `L0`, `L1`, `L2` и `L3`

#### Scenario: Фильтр gate=L1 возвращает L1, L2 и L3 без L0
- **WHEN** пользователь открывает `/inbox?scope=all&gate=L1`
- **THEN** в выдаче присутствуют записи уровней `L1`, `L2` и `L3`, а записи уровня `L0` исключены

#### Scenario: Фильтр gate=L2 возвращает L2 и L3 без L0 и L1
- **WHEN** пользователь открывает `/inbox?scope=all&gate=L2`
- **THEN** в выдаче присутствуют записи уровней `L2` и `L3`, а записи уровней `L0` и `L1` исключены

#### Scenario: Фильтр gate=L3 возвращает только L3
- **WHEN** пользователь открывает `/inbox?scope=all&gate=L3`
- **THEN** в выдаче присутствуют только записи уровня `L3`, а записи уровней `L0`, `L1` и `L2` исключены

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

### Requirement: Отображение почтовых заголовков `From` -> `To` и выбор агента-получателя в Web UI
Страница треда задачи (`/tasks/{id}`) SHALL отображать для каждого сообщения явные почтовые заголовки `From` (`from_address` с различимым бейджем человека или агента) и `To` (`to_address` или `Всей команде`). Выпадающий список "Кому" в форме ответа (`#reply-box`) SHALL включать активных агентов задачи (`<agent_kind>@<worktree_key>`) наряду с участниками-людьми (`<actor_id>@human`) и `Всей команде (team@all)`. Нажатие "Ответить" на реплику агента SHALL подставлять адрес этого агента в форму ответа.

#### Scenario: В треде задачи отображаются `From`/`To` и активный агент доступен в списке "Кому"
- **GIVEN** в задаче `T` есть активный агент `agy@sdd-harness/feat-mail` и сообщение от него к `admin@human`
- **WHEN** человек `admin` открывает `GET /tasks/{T}`
- **THEN** карточка сообщения отображает `agy@sdd-harness/feat-mail` и `admin@human`, а выпадающий список "Кому" содержит опцию `agy@sdd-harness/feat-mail`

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
Хранилище (`PGStore` и `MemoryStore` с полным паритетом) SHALL поддерживать таблицу `task_subscriptions` с первичным ключом `(task_id, subscriber_address)`, где `subscriber_address` -- валидированный канонический почтовый адрес (`<actor_id>@human` или `<agent_kind>@<worktree_key>` из `internal/contracts/mail_address.go`). Система MUST автоматически подписывать участников при: (1) создании задачи или разрешении proposal в задачу (автор и назначенный исполнитель), (2) отправке сообщения в тред (отправитель и явный адресат `human`/`agent`), (3) привязке worktree/сессии агента к задаче (`heartbeat` lease с `task_id`). Для ручного управления система SHALL предоставлять REST API (`GET/POST/DELETE /api/v1/tasks/{task_id}/subscriptions`), кнопку "Подписаться / Отписаться" с CSRF-защитой в сайдбаре `/tasks/{id}` и CLI-команды `ctx agent mail subscribe` / `ctx agent mail unsubscribe` (с автоподхватом `--task-id` из worktree).

#### Scenario: Автоподписка при создании задачи, отправке сообщения и lease heartbeat
- **GIVEN** задача `T` создана человеком `admin`, затем агент `agy@sdd-harness/feat-sub` привязывает lease к `T`, а человек `alice` отправляет сообщение в тред `T`
- **WHEN** выполняется `GET /api/v1/tasks/{T}/subscriptions`
- **THEN** список подписчиков содержит канонические адреса `admin@human`, `agy@sdd-harness/feat-sub` и `alice@human` без дубликатов

#### Scenario: Ручная подписка и отписка через Web UI и CLI
- **GIVEN** задача `T` и аутентифицированный человек `bob` (Web UI) и агент `codex@sdd-harness/feat-cli` (CLI)
- **WHEN** `bob` нажимает "Подписаться" и затем "Отписаться" в сайдбаре `/tasks/{T}`, а агент выполняет `ctx agent mail subscribe --task-id <T>` и затем `ctx agent mail unsubscribe --task-id <T>`
- **THEN** подписки `bob@human` и `codex@sdd-harness/feat-cli` идемпотентно добавляются и удаляются из `task_subscriptions`

### Requirement: Модульный сервис единых Входящих

Агрегация единых Входящих SHALL располагаться в пакете `internal/service` за узким интерфейсом `InboxStore`, а `internal/api` MUST делегировать сборку Входящих в `internal/service` без изменения семантики HTTP-ответов.

#### Scenario: Неактивный или `nil`-актор возвращает пустые Входящие без ошибки
- **GIVEN** `nil` или неактивный `store.Actor`
- **WHEN** вызывается `InboxService.BuildUnifiedInbox`
- **THEN** возвращается пустой срез и ошибка `nil` без запросов к задачам и предложениям.

#### Scenario: Фильтр приоритета гейта ограничивает элементы единых Входящих
- **GIVEN** элементы Входящих на уровнях гейтов `L0`, `L1`, `L2` и `L3`
- **WHEN** вызывается `InboxService.BuildUnifiedInbox` с `gateFilter="L2"`
- **THEN** возвращаются только элементы с рангом приоритета гейта `>= L2` с сохранением детерминированного порядка и ограничения лимита (`1..200`).

### Requirement: Модульный сервис загрузки связки треда задачи

Загрузка связки данных треда задачи SHALL быть инкапсулирована в `internal/service` за узким интерфейсом `ThreadStore`, а `internal/api` MUST делегировать загрузку данных треда в `internal/service` без изменения поведения рендеринга треда.

#### Scenario: Отсутствующая задача возвращает `ErrNotFound`
- **GIVEN** `ThreadStore`, в котором `GetTask` возвращает `store.ErrNotFound`
- **WHEN** вызывается `ThreadService.LoadThreadBundle`
- **THEN** возвращается `store.ErrNotFound` без запросов к зависимым таблицам треда.

### Requirement: Модульная валидация `PostTaskMessage` и разрешение родительского сообщения

Файл `internal/api/task_mail_messages.go` SHALL разделять валидацию входных данных и безопасности (`validatePostTaskMessageInput`) и разрешение ACL/наследования родительского сообщения (`resolveParentTaskMessageContext`), сохраняя идентичную fail-closed семантику и коды HTTP-ответов.

#### Scenario: Существующие тесты `TaskMail` проходят без изменений
- **GIVEN** декомпозированные хелперы в `internal/api/task_mail_messages.go`
- **WHEN** выполняется `go test -race ./internal/api -run TaskMail`
- **THEN** все тесты почты задач, ACL, сканирования секретов и ответов на родительские сообщения проходят без регрессий.

### Requirement: Многосторонние связи задач со спецификациями (`task_spec_links`) и привязка `admissions.task_id`
Хранилище (`PGStore` на PostgreSQL 17 и `MemoryStore` с полным паритетом) SHALL поддерживать таблицу `task_spec_links` (`id UUID PK`, `task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE`, `spec_id TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE`, `spec_revision INT NOT NULL DEFAULT 0`, `spec_sha256 TEXT NOT NULL DEFAULT ''`, `requirement_refs JSONB NOT NULL DEFAULT '[]'::jsonb`, `scenario_ids JSONB NOT NULL DEFAULT '[]'::jsonb`, `link_role TEXT NOT NULL DEFAULT 'implements'` в `implements|verifies|documents|refines`, `created_at`, `updated_at`, `UNIQUE (task_id, spec_id)` и индексы по `task_id` и `spec_id`) и опциональную колонку `admissions.task_id UUID REFERENCES tasks(id) ON DELETE SET NULL` с частичным индексом `idx_admissions_task_id`. Интерфейс `Repository` MUST предоставлять операции `UpsertTaskSpecLink`, `DeleteTaskSpecLink`, `ListTaskSpecLinks`, `ListSpecTaskLinks` и `ListTaskAdmissions`, а `contracts.Admission` MUST включать опциональное поле `task_id`. Файл каталога `internal/store/schema/schema.sql` MUST быть синхронизирован с примененными миграциями (`tasks.source_proposal_id`, `sources`/`materials`/`specs.(project_id, repo_id, trust_level)`, `adrs.(valid_from, valid_until, superseded_by)`, `task_spec_links`, `admissions.task_id`).

#### Scenario: Идемпотентный upsert `task_spec_links`, каскадное удаление и выборка `ListTaskAdmissions` в PostgreSQL 17
- **GIVEN** в изолированной схеме PostgreSQL 17 применены все миграции, созданы задачи `T1`, `T2` и спецификации `S1`, `S2`
- **WHEN** `T1` связывается с `S1` и `S2` через `UpsertTaskSpecLink` (с повторным обновлением пары `(T1, S1)`), `T2` связывается с `S1`, и записываются два `Admission`: `A1` с `task_id = T1` и `A2` с `task_id = T2`
- **THEN** `ListTaskSpecLinks(T1)` возвращает ровно две связи (`S1`, `S2`) без дублей, `ListSpecTaskLinks(S1)` возвращает `T1` и `T2`, а `ListTaskAdmissions(T1)` возвращает только `A1`
- **AND** попытка создать связь с несуществующим `spec_id` отклоняется с `store.ErrNotFound`, а удаление `T1` каскадно удаляет его строки в `task_spec_links` и обнуляет `admissions.task_id` в `A1`

### Requirement: Инвариант обязательной связи новой задачи со спецификацией или идемпотентным черновиком
При создании командной задачи через `POST /api/v1/tasks` (включая CLI и подзадачи) либо при автоматическом разрешении утвержденного предложения вида `spec_delta` или `decision` (`approveProposalCore`) система MUST гарантировать наличие как минимум одной явной записи в `task_spec_links` с момента создания задачи. Если передан `spec_id` (или пара `(repo_name, spec_slug)`), система MUST проверить существование спецификации (fail-closed `404 Not Found` при отсутствии) и зафиксировать ее текущие `(spec_revision, spec_sha256)`, `requirement_refs` и `scenario_ids`. Если спецификация не указана, `TaskTraceabilityService` MUST атомарно и идемпотентно создать содержательный черновик спецификации (`status = draft`) с разделами цели (`## Goal`) и ожидаемого результата (`## Expected Outcome`) после fail-closed проверки на секреты и маскирования PII, привязать его к `tasks.spec_id` и записать связь в `task_spec_links`. Повторное утверждение того же исходного предложения (или повторный запрос создания с тем же `idempotency_key`) MUST возвращать ту же пару `(task, draft spec)` без создания дубликатов задач, черновиков или связей.

#### Scenario: Создание задачи без `spec_id` атомарно создает содержательный черновик спецификации
- **GIVEN** аутентифицированный участник `member` и активный сканер секретов
- **WHEN** участник отправляет `POST /api/v1/tasks` с заголовком, целью и ожидаемым результатом без указания `spec_id`
- **THEN** сервер отвечает `200 OK`, созданная задача имеет непустые `spec_id` и `spec_slug` с `revision = 1`, в реестре спецификаций существует черновик (`status = draft`) с целью и ожидаемым результатом, а `GET /api/v1/tasks/{id}/spec-links` возвращает ровно одну связь с `missing_spec_link = false`

#### Scenario: Повторное утверждение предложения не дублирует задачу и черновик спецификации
- **GIVEN** ожидающее предложение `P1` вида `decision` без заранее указанного `spec_id` и `task_uuid`
- **WHEN** администратор утверждает `P1` через `POST /api/v1/proposals/{P1}/approve` с `expected_sha256`, а затем повторно отправляет тот же запрос утверждения
- **THEN** оба вызова завершаются с `200 OK` и возвращают один и тот же `task_uuid`
- **AND** в хранилище существует ровно одна задача с `source_proposal_id = P1`, ровно один связанный черновик спецификации `draft` и ровно одна запись в `task_spec_links`

#### Scenario: Отказ fail-closed при обнаружении секрета в данных черновика спецификации
- **GIVEN** аутентифицированный участник `member` и запрос создания задачи без `spec_id`, содержащий фрагмент секрета, детектируемый сканером `security.Scanner`
- **WHEN** участник отправляет `POST /api/v1/tasks`
- **THEN** сервер отклоняет запрос с `422 Unprocessable Entity`, не создает черновик спецификации и задачу и записывает отредактированное событие аудита без сырого секрета

### Requirement: Явный пробел и неавтоматические подсказки для legacy-задач без связи со спецификацией
Для уже существующих (legacy) задач, не имеющих ни одной достоверной записи в `task_spec_links` (и без валидного `spec_id`), эндпоинты `GET /api/v1/tasks/{id}/spec-links` и `GET /api/v1/tasks/{id}/traceability` MUST явно возвращать признак пробела `missing_spec_link: true` и список кандидатов `suggestions` по совпадению заголовка или `slug` спецификаций с `match_reason: "title_suggestion"`. Система MUST NEVER автоматически сохранять или привязывать `suggestions` к задаче. Ручная привязка legacy-задачи MUST выполняться только явным вызовом `POST /api/v1/tasks/{id}/spec-links` от имени роли `member` или `admin`, после чего `missing_spec_link` становится `false`.

#### Scenario: Legacy-задача показывает `missing_spec_link: true` и `suggestions` без автопривязки, затем связывается вручную
- **GIVEN** в хранилище существует legacy-задача `T_legacy` с заголовком `"OAuth token refresh"`, пустым `spec_id` и без записей в `task_spec_links`, а также спецификация `S_oauth` с заголовком `"OAuth Token Refresh Contract"`
- **WHEN** пользователь вызывает `GET /api/v1/tasks/{T_legacy}/traceability`
- **THEN** ответ содержит `missing_spec_link: true`, пустой `spec_links: []` и `S_oauth` в массиве `suggestions` с `match_reason: "title_suggestion"`, а таблица `task_spec_links` остается пустой
- **WHEN** участник `member` явно вызывает `POST /api/v1/tasks/{T_legacy}/spec-links` с `spec_id = S_oauth.id` и `scenario_ids = ["auth/refresh-rotation"]`
- **THEN** повторный `GET /api/v1/tasks/{T_legacy}/traceability` возвращает `missing_spec_link: false`, зафиксированные `spec_revision` и `spec_sha256` и пустой список `suggestions`

### Requirement: REST API двусторонней трассируемости задач и спецификаций с изоляцией одинаковых `slug` по репозиториям
`control-plane` SHALL предоставлять через Huma v2 (зарегистрированные внутри `registerTaskRoutes` в `internal/api/tasks.go`) эндпоинты `GET/POST /api/v1/tasks/{id}/spec-links`, `DELETE /api/v1/tasks/{id}/spec-links/{spec_id}`, `GET /api/v1/tasks/{id}/traceability` и `GET /api/v1/specs/{slug}/traceability` (с опциональным query-параметром `repo`). Из задачи (`GET /api/v1/tasks/{id}/traceability`) MUST быть видны все связанные спецификации с репозиторием, зафиксированной и текущей ревизией (`revision_drifted`), требованиями, статусом каждого сценария на текущей ревизии, историческими проверками прошлых ревизий и связанными коммитами/`admissions`. Из спецификации (`GET /api/v1/specs/{slug}/traceability?repo=<repo>`) MUST быть видны все связанные задачи, статус каждого сценария на текущей ревизии, пробелы без подтверждения (`unverified_scenarios`), исторические проверки прошлых ревизий и коммиты/`admissions`. При совпадении `slug` в двух разных репозиториях запрос с `?repo=<repo>` MUST возвращать трассируемость строго указанного репозитория, а запрос без `repo` при неоднозначном совпадении MUST возвращать `409 Conflict`. Операции записи (`POST`/`DELETE`) MUST быть запрещены для роли `viewer` (`403 Forbidden`).

#### Scenario: Двусторонняя навигация для двух репозиториев с одинаковым `slug` (`a96229cf`)
- **GIVEN** два репозитория `org/repo-alpha` и `org/repo-beta` содержат спецификации с одинаковым `slug = "cross-project-links"` (`S_alpha` rev 1 и `S_beta` rev 1), задача `T1` связана с `S_alpha` (сценарий `"links/same-slug-isolation"`, требование `"REQ-LINKS-1"`), задача `T2` также связана с `S_alpha`, и для `T1` записаны проверка сценария и `Admission` с `commit_sha = "c0ffee123456"`
- **WHEN** клиент запрашивает `GET /api/v1/tasks/{T1}/traceability`, затем `GET /api/v1/specs/cross-project-links/traceability?repo=org/repo-alpha` и `GET /api/v1/specs/cross-project-links/traceability` (без `repo`)
- **THEN** из `T1` видны точная ревизия и `spec_sha256` спецификации `S_alpha` (репозиторий `org/repo-alpha`), подтвержденный сценарий `"links/same-slug-isolation"` и коммит `"c0ffee123456"`
- **AND** обратный запрос с `?repo=org/repo-alpha` возвращает обе задачи `T1` и `T2`, статус сценария `"links/same-slug-isolation"` как `passing` и коммит `"c0ffee123456"`, не смешивая данные `org/repo-beta`, а неоднозначный запрос без `repo` возвращает `409 Conflict`

#### Scenario: Роль `viewer` может читать трассируемость, но получает `403 Forbidden` на изменение связей
- **GIVEN** существующая задача `T1` и аутентифицированный участник с ролью `viewer`
- **WHEN** `viewer` вызывает `GET /api/v1/tasks/{T1}/traceability` и затем `POST /api/v1/tasks/{T1}/spec-links`
- **THEN** `GET` возвращает `200 OK`, а `POST` отклоняется с `403 Forbidden`

### Requirement: Совместимость миграций и контрактов Волны 2 с `sdd-101-unified-urls-wave1` и Волнами 1/3
Миграция Волны 2 `task_spec_links` и `admissions.task_id` MUST иметь уникальный префикс версии Goose `20261211130000_task_spec_links_and_admission_task_id.sql`, не пересекающийся с `20261211120000_sdd_101_unified_urls_wave1.sql`. Интерфейс `store.Repository` MUST объединять `TaskSpecLinkStore` и `URLAuditStore` (с compile-time проверками для `*PGStore` и `*MemoryStore`), `POST /api/v1/tasks` MUST передавать в `store.CreateTaskInput` одновременно `ID` (идемпотентность Волны 2), `ProjectKey` и `PrimaryRepoID` (`sdd-101-unified-urls-wave1`), а `internal/store/schema/schema.sql`, `api/openapi.json` и `internal/hubclient/client_gen.go` MUST содержать согласованное объединение всех таблиц и эндпоинтов `main` и Волны 2.

#### Scenario: Совместное применение миграций `sdd-101` и Волны 2 на PostgreSQL 17 без коллизий версий Goose
- **GIVEN** чистая изолированная схема PostgreSQL 17 с полным каталогом миграций `internal/store/migrations/`
- **WHEN** выполняется `store.RunMigrations` и прогоняются тесты `TestTaskSpecLinksAndAdmissionsPostgres`, `TestSchemaSQLMatchesMigrationsCatalog` и `TestSDD101`
- **THEN** миграции `20261211120000_sdd_101_unified_urls_wave1.sql` и `20261211130000_task_spec_links_and_admission_task_id.sql` применяются последовательно без ошибки дублирующейся версии Goose, `schema.sql` совпадает с живой схемой, а все тесты проходят

#### Scenario: Объединенный OpenAPI-экспорт и `POST /api/v1/tasks` сохраняют контракты `main` и Волны 2
- **GIVEN** ветка Волны 2 синхронизирована с `main` и выполнена перегенерация `make gen-hubclient`
- **WHEN** запускаются `TestExportOpenAPI30`, `TestTaskTraceabilityEndToEndWalkthroughAndRBAC` и тесты `sdd-101` в `./internal/api/...`
- **THEN** `api/openapi.json` совпадает с `ExportOpenAPI30`, а все эндпоинты Волны 2 и `sdd-101` проходят проверки без регрессий

### Requirement: Три проверяемых факта завершения задачи и идемпотентный повтор индексации (`0e838558`)

Система MUST вычислять и привязывать к результату задачи три независимых проверяемых факта завершения поверх существующих портов `store.Repository` (без изменения схемы БД), указывая для каждого явный статус, целевой репозиторий, идентификатор версии (`commit_sha`, ревизию и `sha256` спецификации), источник подтверждения и санитизированную ошибку при ее наличии:
1. `git_commit` (`confirmed` | `missing`) -- факт наличия итогового коммита в целевой ветке (из структурированного отчета `ExecutionReport`, записи `admissions` или заметки треда);
2. `hub_spec_publication` (`confirmed` | `pending` | `failed` | `missing`) -- факт публикации конкретной ревизии и `sha256` спецификации задачи в CTX Hub (`specs`, `spec_revisions`, активный материал);
3. `search_index` (`confirmed` | `queued` | `pending` | `failed` | `not_applicable`) -- факт подтверждения индексации именно этой версии спецификации в OpenViking (`uri_ownership` и `publication_intents`).

Статус принятия работы (`acceptance_status`) MUST храниться и отображаться отдельно от доступности в поиске (`search_availability`). Переход `search_index` в статус `confirmed` MUST происходить исключительно при подтверждении точного `sha256` целевой версии спецификации в целевом репозитории (`URIOwnership.PublicationStatus == confirmed` и `ConfirmedSHA256 == target_sha256`); прием задания в очередь MUST отображаться как `queued` (не как `confirmed`), а запоздалое подтверждение предыдущей версии и успешная синхронизация другого репозитория MUST NOT закрывать ожидание.

Эндпоинт `POST /api/v1/tasks/{id}/sync-index` (доступный ролям `member` и `admin`, отклоняющий `viewer` с `403 Forbidden` и неавторизованных с `401 Unauthorized`) MUST использовать существующую синхронизацию источника (`deps.Enqueue` / `jobs.RunSourceSyncByName` или публикацию целевого материала через fail-closed сканер секретов), быть строго идемпотентным при повторных вызовах из новых сессий и MUST NOT создавать дублирующие коммиты, изменять статус/ревизию задачи или добавлять повторные отчеты о закрытии. Все три факта завершения MUST отображаться в `GET /api/v1/tasks/{id}/continuity`, в карточке задачи `/tasks/{id}` и в CLI (`ctx agent close`, `ctx agent finish`, `ctx agent team-task`).

#### Scenario: Завершение задачи при успешных Git и Hub и недоступном индексе, затем два идемпотентных повтора из новой сессии
- **GIVEN** задача `SDD-42` в репозитории `acme/payments` связана со спецификацией `payments-api` (`revision = 3`, `current_sha256 = "sha-v3"`), закрыта с коммитом `commit-aaa111` и одним отчетом `ExecutionReport`, а OpenViking временно недоступен (`URIOwnership` отсутствует или имеет `publication_status = degraded`)
- **WHEN** участник читает `GET /api/v1/tasks/{id}/continuity` (или открывает задачу в CLI `ctx agent close` / `ctx agent finish` / `ctx agent team-task`), а затем из новой сессии дважды вызывает `POST /api/v1/tasks/{id}/sync-index`
- **THEN** изначально возвращаются `acceptance_status = "accepted"`, `git_commit.status = "confirmed"` (`commit-aaa111`), `hub_spec_publication.status = "confirmed"` (`revision = 3`, `sha256 = "sha-v3"`) и `search_index.status` в `pending|failed` (`search_availability != "ready"`)
- **AND** оба повторных вызова `POST /api/v1/tasks/{id}/sync-index` сохраняют ровно один итоговый коммит `commit-aaa111` и ровно один отчет о закрытии в `task_messages`
- **AND** если индексатор принял задачу только в очередь, `search_index.status` равен `"queued"`, а не `"confirmed"`.

#### Scenario: Запоздалое подтверждение старой версии и синхронизация другого репозитория не закрывают ожидание индексации
- **GIVEN** задача `SDD-42` в репозитории `acme/payments` ожидает индексацию версии `sha-v3` спецификации `payments-api` (`search_index.status = "pending"`)
- **WHEN** в хранилище поступает подтверждение `URIOwnership` для предыдущей версии `confirmed_sha256 = "sha-v2"` той же спецификации, а также успешное подтверждение синхронизации другого репозитория `acme/billing` (`payments-api` с `confirmed_sha256 = "sha-v3"`)
- **THEN** `GET /api/v1/tasks/{id}/continuity` по-прежнему НЕ переводит `search_index.status` в `"confirmed"` (оставляя `pending` или `queued` с указанием устаревшего `indexed_sha256 = "sha-v2"`)
- **WHEN** подтверждается `URIOwnership` именно для URI спецификации `acme/payments/payments-api` с `confirmed_sha256 = "sha-v3"` и `publication_status = "confirmed"`
- **THEN** `search_index.status` переходит в `"confirmed"`, а `search_availability` становится `"ready"`.

### Requirement: Вычисляемая при чтении сводка продолжения задачи и актуального решения (`adea3ba4`)

Сервис `TaskContinuityService` (`internal/service/task_continuity_service.go`) и эндпоинт `GET /api/v1/tasks/{id}/continuity` MUST вычислять при чтении из существующих записей (`tasks`, `action_pages`/чекпоинты, `workflows`, `specs`/`spec_revisions`, `admissions`, `task_messages`, `task_handoffs`, `agent_leases`, `actors`) с соблюдением ACL единую сводку продолжения работы, одинаково отображаемую в `/tasks/{id}` и CLI (`ctx agent team-task`, `ctx agent close`, `ctx agent finish`), без изменения назначения исполнителя:
- определять текущий снимок (`current_snapshot`) и результат проверки (`verification`);
- определять, какое решение действует (`active_decision`) и какое стало историческим (`historical_decision`), со ссылкой на соответствующую страницу решения (`/pages/{id}` или `/reviews/{id}`);
- если после одобрения снимка `A` появился новый снимок `B`, объявлять `B` текущим снимком, показывать решение по `A` как историческое и указывать, что для `B` требуется ревью; при наличии открытой страницы для `B` ссылка следующего шага MUST вести именно на страницу для `B`;
- явно называть допустимый следующий шаг (`next_step`) и кто может его выполнить (`eligible_actors`);
- после завершения задачи (`status == done` или `archived`) заменять сводку ожидания на ссылку на итоговый коммит (`final_commit`);
- для старых задач без данных о снимке или подтверждений явно перечислять в `missing_confirmations[]`, какое именно подтверждение отсутствует, не подменяя его вымышленным статусом.

#### Scenario: После одобрения снимка A появился снимок B с открытой страницей ревью
- **GIVEN** по задаче `SDD-77` страница чекпоинта `P-A` получила одобрение для снимка `snap-A`, после чего появился новый снимок `snap-B` и открыта новая страница ревью `P-B` (`status = open`, `target_sha256 = "snap-B"`, получатель `reviewer-1`)
- **WHEN** исполнитель в новом сеансе открывает задачу по ключу через `GET /api/v1/tasks/{id}/continuity` и через CLI `ctx agent team-task open`
- **THEN** сводка называет `snap-B` текущим снимком (`current_snapshot`), помечает решение по `P-A` (`snap-A`) как историческое (`historical_decision`), не объявляет его действующим (`active_decision == nil`), указывает что для `snap-B` требуется ревью, включает `reviewer-1` в `eligible_actors`, и ссылка `next_step.action_url` ведет непосредственно на `/pages/{P-B}`.

#### Scenario: Завершение задачи переключает сводку на итоговый коммит, а старая задача без снимка сообщает об отсутствии подтверждения
- **GIVEN** завершенная задача `T-done` (`status = done`) с отчетом `ExecutionReport` (`commit_sha = "commit-bbb222"`) и историческая задача `T-legacy` (`status = in_review`) без записей `workflow`, `admissions`, `spec_id` и `target_sha256` на страницах действий
- **WHEN** авторизованный участник запрашивает `GET /api/v1/tasks/{T-done}/continuity` и `GET /api/v1/tasks/{T-legacy}/continuity`
- **THEN** для `T-done` сводка имеет `state = "completed"` и содержит ссылку и SHA итогового коммита `commit-bbb222` в `final_commit`
- **AND** для `T-legacy` сводка не фабрикует действующее решение и явно перечисляет отсутствующие подтверждения (`snapshot_ref`, `review_decision`, `verification_admission`) в `missing_confirmations`.

### Requirement: Handoff Session Ownership Enforcement and Full Task Reload Parity
`MemoryStore.AcceptTaskHandoff` SHALL invoke `m.upsertAgentSessionLocked` when transferring a lease to a target session (`SessionID != ""` and `ActingActorID == h.ToActorID`) before mutating handoff, task, subscription, or lease state. If the target `SessionID` is already owned by a different actor, `MemoryStore.AcceptTaskHandoff` MUST return `ErrConflict` without modifying the handoff status, task assignee, task revision, subscriptions, or lease, matching `PGStore.AcceptTaskHandoff`. `PGStore.AcceptTaskHandoff` SHALL reload the updated `contracts.Task` inside its transaction using `taskSelectBase` so the returned `AcceptTaskHandoffResult.Task` preserves `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount`, and `ProposalsCount`.

#### Scenario: AcceptTaskHandoff rejects cross-actor session hijack atomically and returns full task metadata
- **GIVEN** a task `T1` with `ProjectKey = "alpha"`, linked `SpecID` (`SpecSlug`), linked proposal, and a pinned confirmed material, an active lease on `wt-1` held by `dev-1`, an existing `agent_session` `"sess-dev1"` owned by `dev-1`, and an open handoff `H1` from `dev-1` to `dev-2` with `TransferLease = true`
- **WHEN** `dev-2` calls `AcceptTaskHandoff` with `SessionID = "sess-dev1"` on `MemoryStore`, and then `dev-2` calls `AcceptTaskHandoff` with `SessionID = "sess-dev2"` on `PGStore`
- **THEN** `MemoryStore` returns `ErrConflict` while leaving `H1` in status `open`, `T1.AssigneeActorID == "dev-1"`, and the lease unchanged; and `PGStore.AcceptTaskHandoff` with `"sess-dev2"` succeeds and returns `res.Task` with non-empty `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount == 1`, and `ProposalsCount == 1`

### Requirement: Deterministic Injectable Clock Usage in Handoffs and Task Mail
`PGStore` handoff operations (`CreateTaskHandoff`, `AcceptTaskHandoff`, `CompleteTaskHandoff`, `DeclineTaskHandoff` in `handoffs_postgres.go`) and task mail operations (`PostTaskMessage` timestamps and hourly quota cutoffs, `UpsertCapabilityMaintainer` in `task_mail_postgres.go`) SHALL read the current time exclusively via `s.nowUTC()` rather than calling `time.Now().UTC()` directly, ensuring full parity with `MemoryStore.nowUTC()` when a custom clock is installed via `SetClock`.

#### Scenario: Handoffs and task mail honor injected PGStore clock
- **GIVEN** a `PGStore` configured with `SetClock` returning a fixed timestamp `T0 = 2026-06-01T12:00:00Z`
- **WHEN** `CreateTaskHandoff`, `AcceptTaskHandoff`, `CompleteTaskHandoff`, `UpsertCapabilityMaintainer`, and `PostTaskMessage` (including 10 consult messages at `T0`, then advancing the injected clock to `T0 + 61m` and posting an 11th consult message) are executed
- **THEN** all persisted timestamps equal the injected clock values and the 11th consult message succeeds once the injected clock advances past the 1-hour quota window
