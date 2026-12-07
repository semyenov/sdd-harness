# Capability: action-pages

## ADDED Requirements

### Requirement: Асинхронная переписка задачи `task_messages` с привязкой к версии требования и деревом ответов
When an authenticated non-viewer participant or agent posts a message via `POST /api/v1/tasks/{id}/messages` or answers an addressed action page, `control-plane` SHALL scan text fields fail-closed for secrets and PII, persist an immutable `task_messages` record linked to `task_id`, optional `parent_id`, `recipient_actor_id`, `requirement_ref`, `version_ref`, and `idempotency_key`, and preserve the exact link to the referenced version even after newer task versions appear.

#### Scenario: Вопрос по требованию R3/v1 переживает выход v2 и отключение SSE
- **GIVEN** командная задача с версией `v1` (требование `R3`), аутентифицированный агент и человек-адресат
- **WHEN** агент публикует вопрос `kind=question` с `requirement_ref=R3`, `version_ref=v1` и `idempotency_key`, затем появляется версия `v2`, человек отправляет ответ (с сетевым повтором того же ключа идемпотентности), а новая сессия агента читает `GET /api/v1/inbox` и `GET /api/v1/tasks/{id}/messages` без активного SSE
- **THEN** повтор с тем же `idempotency_key` возвращает прежнюю запись без дубля, тред хранит исходный вопрос и ответ с `parent_id` и привязкой `R3/v1`, а клиент и HTML-страница явно показывают, что обсуждение велось по `v1`, тогда как актуальна `v2`.

#### Scenario: Анти-спам дедупликация открытых запросов и квота агента
- **GIVEN** открытая страница действия `/p/{id}` для сочетания `(task_id, recipient_actor_id, version_ref, requirement_ref, mode)`
- **WHEN** агент повторно создает запрос с тем же сочетанием `(task_id, recipient_actor_id, version_ref, requirement_ref, mode)` либо превышает почасовую квоту сообщений к адресату
- **THEN** при наличии открытого запроса возвращается ссылка на уже существующий открытый запрос без создания дубля, а при превышении квоты сервер отвечает `429 Too Many Requests`.

### Requirement: Транзакционная фиксация ответа на странице действия, записи в тред и события SSE
When a human submits a valid response to `POST /p/{id}/respond`, `control-plane` SHALL atomically commit inside a single PostgreSQL transaction the `action_pages` state transition to `answered`, the linked `task_messages` reply entry (when `task_id` is present), and the metadata-only `action_page.responded` event in `events` without leaking raw comment text into SSE, logs, or audit.

#### Scenario: Единая транзакция ответа, треда и события SSE
- **GIVEN** открытая страница действия `/p/{id}`, привязанная к задаче `task_id` и адресату `recipient_actor_id`
- **WHEN** адресат отправляет валидный ответ через `POST /p/{id}/respond` с cookie `sdd_session`, CSRF-токеном и точным `page_sha256`
- **THEN** ответ на `/p/{id}`, связанная реплика в `task_messages` и событие `action_page.responded` фиксируются атомарно в одной транзакции, а при отказе транзакции ни одно из трех состояний не сохраняется частично.

### Requirement: Единая проверка аудитории и защита от подмены формальных решений
`control-plane` SHALL enforce the same audience access control (`team` vs `restricted`) across HTML pages (`/inbox`, `/p/{id}`, `/t/{task_id}`), REST API endpoints, and SSE event delivery, SHALL honestly label team-visible vs restricted items in the UI, and SHALL treat free-text trailers such as `Acked-by:` inside message bodies strictly as plain text while keeping formal workflow approvals exclusively inside `/review/{id}`.

#### Scenario: Чужой участник не получает доступ к restricted-переписке и странице
- **GIVEN** страница `/p/{id}` и сообщение в `task_messages` с `audience=restricted`, адресованные `dev-1` по задаче, в которой `dev-2` не участвует и не имеет роли `admin`
- **WHEN** `dev-2` запрашивает `GET /p/{id}`, `GET /api/v1/pages/{id}`, `GET /t/{task_id}`, `GET /api/v1/inbox` или подписан на `GET /api/v1/events`
- **THEN** `dev-2` не видит ни содержимого страницы/треда, ни записи во входящих, ни SSE-уведомления по этому событию.

#### Scenario: Текстовый Acked-by в сообщении не подменяет формальное решение `/review/{id}`
- **GIVEN** командная задача с ожидающим решением `workflow.Pending`
- **WHEN** участник или агент публикует в `task_messages` реплику с текстом `Acked-by: admin`
- **THEN** статус `workflow` не меняется и решение остается ожидающим до штатного подтверждения через `/review/{id}`, а после подтверждения через `/review/{id}` сервер автоматически добавляет системную запись `decision_note` со ссылкой на решение в тред задачи.

### Requirement: Единый чистый Go SSR `/inbox`, страница треда `/t/{task_id}` и маршрутизация по `capability`
When an authenticated user opens `GET /inbox` or `GET /t/{task_id}`, `control-plane` SHALL render standalone pure-Go `html/template` pages without Web SPA, aggregating open `/p/{id}` requests, pending `/review/{id}` decisions, and `task_messages` threads with version-staleness badges, visibility labels, safe escaped Markdown, inline quote replies, and `MAINTAINERS`-style recipient resolution via `GET /api/v1/maintainers/resolve`.

#### Scenario: Единый `/inbox` объединяет вопросы, ревью и треды с автоподстановкой адресата
- **GIVEN** для capability `tui-cli` зарегистрирован ревьюер в `capability_maintainers`, а у пользователя есть открытый вопрос `/p/{id}`, ожидающее решение `/review/{task_id}` и активный тред `task_messages`
- **WHEN** агент запрашивает `GET /api/v1/maintainers/resolve?capability=tui-cli` и пользователь открывает `GET /inbox` и `GET /t/{task_id}` в браузере с `sdd_session`
- **THEN** резолвер возвращает зарегистрированного адресата для `tui-cli`, `/inbox` показывает все три вида входящих в едином списке с бейджами видимости и версии, а `/t/{task_id}` отображает дерево ответов `parent_id`, экранирует сырой HTML и позволяет ответить с цитатой через cookie + CSRF.
