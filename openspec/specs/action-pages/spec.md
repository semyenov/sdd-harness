# Capability: action-pages

## Requirements

### Requirement: Публикация неизменяемой страницы действия в control-plane
When an authenticated non-viewer participant or agent calls `POST /api/v1/pages`, `control-plane` SHALL validate the payload through `Scanner.SanitizeForIngestion` in fail-closed mode, verify any referenced `sources` against active `confirmed` or `team` materials by exact `material_id` and `blob_sha256`, compute a canonical `content_sha256`, and persist an immutable `ActionPage` record supporting idempotent retries by `(created_by, idempotency_key)`.

#### Scenario: Успешная публикация и чтение страницы с проверенными источниками
- **GIVEN** аутентифицированный участник с ролью `member` или `admin` и активный материал в зоне `confirmed` с известным `material_id` и `blob_sha256`
- **WHEN** участник отправляет `POST /api/v1/pages` с заголовком, Markdown-описанием, режимом `single`, вариантами выбора, `idempotency_key` и ссылкой на этот источник
- **THEN** `control-plane` возвращает созданную страницу со статусом `open`, каноническим `content_sha256` и путем `/p/<id>`, повторный запрос с тем же `idempotency_key` и тем же содержимым возвращает ту же запись, а `GET /api/v1/pages/{id}` и `GET /api/v1/pages` возвращают ее метаданные и статус.

#### Scenario: Fail-closed блокировка секретов, PII и подмены источника
- **GIVEN** запрос `POST /api/v1/pages` содержит секрет или несанитизированные PII либо ссылается на `source` с несовпадающим `blob_sha256`
- **WHEN** `control-plane` обрабатывает публикацию страницы
- **THEN** при секретах или PII возвращается `422 Unprocessable Entity` без сохранения записи, при несовпадении SHA источника возвращается `409 Conflict`, а для роли `viewer` возвращается `403 Forbidden`.

### Requirement: Рендер самодостаточной страницы в стиле telegra.ph на чистом Go
When a browser requests `GET /p/{id}`, `control-plane` SHALL render a standalone editorial page directly via Go `html/template` without requiring the Web SPA bundle, escaping raw HTML in Markdown, displaying verified `sources` and `content_sha256`, and presenting an inline `sdd_session` login form when unauthenticated without storing tokens in `localStorage` or `sessionStorage`.

#### Scenario: Безопасный рендер Markdown и источников без Web SPA
- **GIVEN** опубликованная страница `ActionPage`, в Markdown которой присутствует тег `<script>alert(1)</script>`, и `control-plane` запущен без `ui/web/dist`
- **WHEN** авторизованный по `sdd_session` cookie пользователь открывает `GET /p/{id}`
- **THEN** сервер отвечает `200 OK` с `text/html`, экранирует сырой `<script>`, отображает редакционный контент, список `sources` с SHA и статусом и форму выбора без навигационного сайдбара дашборда.

#### Scenario: Запрос страницы без браузерной сессии
- **GIVEN** опубликованная страница `ActionPage` и неавторизованный браузер без cookie `sdd_session`
- **WHEN** пользователь открывает `GET /p/{id}`
- **THEN** сервер рендерит минимальную форму входа через `POST /api/v1/auth/session` и не раскрывает содержимое страницы до аутентификации.

### Requirement: Защищенная фиксация выбора человека на странице действия
When a user submits a choice to `POST /p/{id}/respond`, `control-plane` SHALL require a cookie-backed `sdd_session` with a valid CSRF token and a non-viewer role, verify `page_sha256` against the stored `content_sha256`, validate selected option IDs for the page mode (`single`, `multi`, `confirm`), scan any comment fail-closed, and atomically record a single immutable human response.

#### Scenario: Успешная фиксация выбора человеком и чтение ответа агентом
- **GIVEN** открытая страница `ActionPage` в режиме `single` и пользователь с валидной cookie-сессией `sdd_session` и CSRF-токеном
- **WHEN** пользователь отправляет `POST /p/{id}/respond` с точным `page_sha256`, выбранным `option_id` и безопасным комментарием
- **THEN** страница переходит в статус `answered`, повторный `GET /p/{id}` показывает квитанцию ответа без формы выбора, а агент получает `response` (`actor_id`, `selected_ids`, `comment`, `page_sha256`, `responded_at`) через `GET /api/v1/pages/{id}`.

#### Scenario: Блокировка подделки агентом, неверного CSRF и повторного ответа
- **GIVEN** открытая или уже отвеченная страница `ActionPage`
- **WHEN** выполняется `POST /p/{id}/respond` по Bearer-токену без cookie-сессии, либо с отсутствующим/неверным CSRF-токеном, либо с устаревшим `page_sha256`, либо повторно после перехода в `answered`
- **THEN** Bearer-only и неверный CSRF отклоняются с `403 Forbidden`, а несовпадение `page_sha256` или повторный ответ отклоняются с `409 Conflict` без изменения записанного ответа.

### Requirement: Рендер подтверждения командного решения team-task на чистом Go
When a reviewer opens `GET /review/{id}?snapshot=<sha256>`, `control-plane` SHALL render the pending or closed `team-task` decision directly via the shared Go `telegra.ph`-style template without requiring the Web SPA bundle, preserving browser-scoped `Ed25519` key storage (`sdd-reviewer-keys`) and confirmation through `POST /api/v1/tasks/{id}/workflow/decision/confirm`.

#### Scenario: Открытие ссылки review_url без собранного Web SPA
- **GIVEN** командная задача с ожидающим решением (`workflow.Pending`) и `control-plane`, запущенный без `ui/web/dist`
- **WHEN** принимающий открывает `GET /review/{id}?snapshot=<sha256>` в браузере с `sdd_session`
- **THEN** сервер рендерит чистую страницу согласования с данными версии, требованиями/сдачей, `snapshot` SHA и встроенным WebCrypto `Ed25519`-скриптом, совместимым с `POST /api/v1/tasks/{id}/workflow/decision/confirm`.

### Requirement: Публикация безопасных SSE-событий при ответе на странице действия и подтверждении решения
When a human response is recorded via `POST /p/{id}/respond` or a workflow decision is recorded via `POST /api/v1/tasks/{id}/workflow/decision/confirm` or `POST /api/v1/tasks/{id}/workflow/decision`, `control-plane` SHALL append a metadata-only event (`action_page.responded` or `workflow.decision_recorded`) to the `recovery.v1` SSE stream without including raw user comments, secrets, or PII.

#### Scenario: Ответ на странице действия публикует событие action_page.responded в SSE
- **GIVEN** открытая страница `ActionPage` и клиент, подписанный на `GET /api/v1/events` с заголовком `Recovery-Version: recovery.v1`
- **WHEN** человек отправляет валидный ответ на `POST /p/{id}/respond` с выбранным вариантом и комментарием
- **THEN** в потоке SSE немедленно приходит событие `action_page.responded` с `entity_id == id`, `actor_id`, `selected_ids` и `page_sha256`, и его `summary`/`payload` не содержат сырого текста комментария.

#### Scenario: Подтверждение решения team-task публикует событие workflow.decision_recorded
- **GIVEN** задача с ожидающим решением `workflow.Pending`
- **WHEN** принимающий подтверждает решение через `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- **THEN** в потоке SSE публикуется событие `workflow.decision_recorded` с `entity_id == task_id`, новой ревизией и `digest`.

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
When a human submits a valid response to `POST /p/{id}/respond`, `control-plane` SHALL atomically commit inside a single PostgreSQL transaction the `action_pages` state transition to `answered` and the metadata-only `action_page.responded` event in `events` without duplicating the response as a synthetic `reply` row in `task_messages` and without leaking raw comment text into SSE, logs, or audit.

#### Scenario: Единая транзакция ответа и события SSE без эхо-дубля в task_messages
- **GIVEN** открытая страница действия `/p/{id}`, привязанная к задаче `task_id` и адресату `recipient_actor_id`
- **WHEN** адресат отправляет валидный ответ через `POST /p/{id}/respond` с cookie `sdd_session`, CSRF-токеном и точным `page_sha256`
- **THEN** ответ на `/p/{id}` и метаданные события `action_page.responded` фиксируются атомарно в одной транзакции, в `task_messages` НЕ создается дублирующая запись ответа, а `/t/{task_id}` отображает карточку страницы и ее ответ напрямую из `action_pages`.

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

### Requirement: Единая Go SSR точка входа и обзор всех задач, архива страниц и спецификаций
When an authenticated user navigates to `GET /`, `GET /inbox?scope=all`, `GET /tasks`, `GET /specs`, or `GET /s/{slug}`, `control-plane` SHALL redirect `GET /` to `/inbox`, include both `open` and `answered` ACL-visible `ActionPage` records in `/inbox?scope=all` (while keeping `scope=mine` and `scope=waiting` restricted to `open` pages), render pure-Go editorial overview pages for all team tasks (`/tasks`) and OpenSpec specifications (`/specs`, `/s/{slug}`) with unified top navigation across all SSR pages, enforce authentication before database lookups, and escape raw HTML in rendered Markdown.

#### Scenario: Корневой маршрут `/` и архив отвеченных страниц в `/inbox?scope=all`
- **GIVEN** в `control-plane` есть открытая и уже отвеченная страница `ActionPage` (включая `restricted`-страницу, недоступную `dev-2`)
- **WHEN** авторизованный участник открывает `GET /`, `GET /inbox?scope=mine` и `GET /inbox?scope=all` (и `GET /api/v1/inbox?scope=all`)
- **THEN** `GET /` перенаправляет (`302 Found`) на `/inbox`, `scope=mine` показывает только открытые страницы, `scope=all` показывает и открытые, и отвеченные страницы с бейджем статуса ответа, а `dev-2` не видит чужую `restricted`-страницу ни в одном из разделов.

#### Scenario: Обзор всех задач `/tasks` и чтение спецификаций `/specs`, `/s/{slug}` с защитой до чтения БД
- **GIVEN** в `control-plane` зарегистрированы командная задача (даже без открытых сообщений) и спецификация OpenSpec с тегом `<script>alert(1)</script>` в теле
- **WHEN** неавторизованный браузер запрашивает `GET /tasks`, `GET /specs` или `GET /s/{slug}`, а затем авторизованный по `sdd_session` пользователь открывает те же маршруты
- **THEN** до входа сервер отдает минимальную форму входа без раскрытия задач и спецификаций, а после входа `/tasks` отображает список задач со ссылками на `/t/{task_id}`, `/inbox?scope=all&task_id=...` и `/review/{id}?snapshot=...`, `/specs` отображает список спецификаций, `/s/{slug}` безопасно рендерит Markdown с экранированным `<script>`, и все страницы содержат единую верхнюю навигацию.

### Requirement: Контекстная страница задачи `/t/{task_id}` с описанием задачи, карточками писем/отчетов и прозрачной адресной отправкой
When an authenticated user opens `GET /t/{task_id}` or submits a message via `POST /t/{task_id}/reply`, `control-plane` SHALL render the task cover letter (safe Markdown description, status, creator/assignee names), display all ACL-visible `open` and `answered` `ActionPage` documents for the task inline with expandable safe Markdown bodies and human-readable selected option labels (without duplicating bare auto-reply stubs that have no child replies), use localized Russian role/kind labels, and allow human browser users to select a recipient and choose between a silent thread reply (`kind=reply`) and an addressed notification (`kind=question` or `handoff`) that emits a metadata-only `task_message.posted` SSE event without leaking raw body text.

#### Scenario: Страница задачи `/t/{task_id}` показывает Cover Letter, карточки отчетов с раскрытием и человеческий итог ответа с соблюдением ACL
- **GIVEN** командная задача с описанием (содержащим `<script>alert(1)</script>`), опубликованная и уже отвеченная командная страница `ActionPage` (с опцией `A: "Принять и слить в main"`) и `restricted`-страница, недоступная `dev-2`
- **WHEN** `admin-1` и `dev-2` открывают `GET /t/{task_id}` с валидной cookie-сессией
- **THEN** страница рендерит описание задачи с экранированным `<script>`, показывает карточку командной страницы с раскрываемым Markdown и человеческим итогом «Принять и слить в main» (без сырого `выбран(ы) A` и без дублирования голой авто-реплики), использует русские подписи вместо `human`/`reply`, а `dev-2` не видит чужую `restricted`-страницу.

#### Scenario: Человек отправляет адресный вопрос из веб-формы `/t/{task_id}/reply` с metadata-only SSE-уведомлением
- **GIVEN** авторизованный по `sdd_session` cookie участник `admin-1` открыл `GET /t/{task_id}`
- **WHEN** `admin-1` выбирает адресата `dev-1`, режим `kind=question` и отправляет валидную форму `POST /t/{task_id}/reply` с CSRF-токеном (а также отдельно отправляет `kind=reply`)
- **THEN** форма с `kind=question` сохраняет сообщение и публикует metadata-only событие `task_message.posted` в SSE для `dev-1` без сырого текста сообщения, форма с `kind=reply` сохраняет сообщение без пробуждающего SSE-события, а статус `workflow` задачи не изменяется.

### Requirement: Закрытие неактуальной открытой страницы действия без подделки ответа человека
When the page creator or an `admin` calls `POST /api/v1/pages/{id}/close`, `control-plane` SHALL enforce audience ACL before revealing existence, verify creator or `admin` authorization (denying `viewer` and unrelated `member` actors with `403 Forbidden`), scan `reason` fail-closed for secrets and PII, atomically transition an `open` page to `closed` (idempotently returning an already `closed` page and rejecting an already `answered` page with `409 Conflict`), remove `closed` pages from `/inbox?scope=mine` and `/inbox?scope=waiting`, render a read-only closed banner on `/p/{id}` without choice controls, and display the closed status in `/inbox?scope=all` and `/t/{task_id}`.

#### Scenario: Создатель закрывает устаревшую страницу после ответа в чате, а отвеченную страницу закрыть нельзя
- **GIVEN** открытая страница `ActionPage` `P1` (создана `dev-1`) и уже отвеченная страница `P2`
- **WHEN** `dev-1` вызывает `POST /api/v1/pages/{P1}/close` с безопасной причиной, а затем пытается закрыть `P2` и отправить ответ на `POST /p/{P1}/respond`
- **THEN** `P1` переходит в `status=closed` (повторный close идемпотентен), исчезает из `/inbox?scope=mine`, отображается с бейджем `Закрыт` в `/inbox?scope=all` и `/t/{task_id}` и без формы выбора на `/p/{P1}`, `POST /p/{P1}/respond` отклоняется с `409 Conflict`, а закрытие уже отвеченной `P2` отклоняется с `409 Conflict`.

#### Scenario: Контроль прав, fail-closed скан и отсутствие existence oracle при закрытии страницы
- **GIVEN** открытая `restricted`-страница `P_restr` (создана `dev-1` для `admin-1`) и командная страница `P_team` (создана `dev-1`)
- **WHEN** чужой `dev-2` пытается закрыть `P_restr` или `P_team`, `viewer` пытается закрыть `P_team`, или `dev-1` передает секрет/PII в `reason`
- **THEN** `dev-2` получает `404 Not Found` на `P_restr` и `403 Forbidden` на `P_team`, `viewer` получает `403 Forbidden`, а `reason` с PII/секретом отклоняется с `422 Unprocessable Entity` без изменения страницы.

### Requirement: Единый Decision Request для согласования proposals и specs через Go SSR `/p/{id}` и `/proposals`
`control-plane` SHALL support `kind` (`checkpoint`, `question`, `proposal_approve`, `spec_approve`, `signoff`), `target_id`, `target_sha256`, and `target_revision` on `action_pages` with open-page deduplication by `(kind, target_id)`, SHALL render pure-Go SSR `/proposals` and decision-page creation endpoints for pending proposals and draft specs, and SHALL enforce `RoleAdmin`, exact SHA/revision verification, and fail-closed OpenViking publication BEFORE marking `proposal_approve` or `spec_approve` pages as `answered`.

#### Scenario: Администратор утверждает team proposal через единую страницу /p/{id}
- **GIVEN** pending proposal в `control-plane` и открытая Decision Page `/p/{id}` с `kind=proposal_approve`, `target_id=<proposal_id>` и `target_sha256=<blob_sha256>`
- **WHEN** `member` пытается отправить `approve` на `POST /p/{id}/respond`, а затем `admin` отправляет `approve` с cookie `sdd_session`, CSRF и точным `page_sha256`
- **THEN** запрос `member` отклоняется с `403 Forbidden`, запрос `admin` публикует материал в OpenViking и `CommitSourceVersion`, переводит proposal в `approved` и страницу в `answered`; при ошибке OpenViking возвращается `502` и страница остается `open`.

#### Scenario: Администратор утверждает draft spec через /p/{id} и /proposals рендерится на embed.FS
- **GIVEN** draft spec с известными `current_sha256` и `revision`, и `control-plane`, запущенный без Web SPA
- **WHEN** администратор открывает `/proposals` и создает/подтверждает Decision Page `kind=spec_approve` с точным `target_sha256` и `target_revision`
- **THEN** HTML рендерится из встроенных `embed.FS` шаблонов со строгим заголовком `Content-Security-Policy`, а спецификация переходит в `approved` при фиксации ответа.

### Requirement: SQL-уровень фильтрации ACL и пакетная загрузка workflows в `/inbox` и списках
`control-plane` SHALL enforce audience ACL (`team` vs `restricted`) inside the store query layer (`ListActionPages` and `ListTaskMessages`) BEFORE applying `LIMIT`, and SHALL batch-load `task_workflows` via `ListWorkflows` without N+1 queries in `/inbox`, `/api/v1/pages`, `/api/v1/tasks/{id}/messages`, and `/tasks`.

#### Scenario: Обилие чужих restricted-страниц не вытесняет видимые элементы во входящих
- **GIVEN** в хранилище создано более 200 открытых `restricted` страниц действия, недоступных `dev-1`, и 1 более старая страница, адресованная `dev-1`
- **WHEN** `dev-1` запрашивает `GET /api/v1/inbox?scope=mine` или `GET /api/v1/pages`
- **THEN** фильтр ACL выполняется до `LIMIT` и страница, адресованная `dev-1`, присутствует в выдаче.

### Requirement: Рабочий экран входящих
При открытии почты система SHALL показывать один пункт почты в основной навигации, заголовок "Входящие" и вкладки "Для меня", "Жду ответа", "Вся почта". Строка SHALL начинаться с темы, различать личное и командное обращение, согласование и комментарий, сохранять видимость и предупреждение о версии. На узком экране метаданные SHALL переноситься под тему.

#### Scenario: Вкладка ведет к сообщению, объясняющему попадание треда в выборку
- **GIVEN** старый видимый личный вопрос без ответа и более поздняя посторонняя реплика в том же треде
- **WHEN** адресат открывает "Для меня", автор открывает "Жду ответа", а затем каждый открывает "Вся почта"
- **THEN** первые две строки показывают фрагмент вопроса и ведут к его якорю; в полной почте якорь соответствует последней видимой активности. Для нескольких подходящих сообщений выбирается самое свежее видимое.

#### Scenario: Участник различает адресацию и контекст пустой выборки
- **GIVEN** личное обращение, вопрос команде, согласование и адресованный комментарий
- **WHEN** участник просматривает строки, затем переключает вкладку при активном фильтре задачи с пустой выдачей
- **THEN** строки различают причину появления; фильтр сохраняется, пустое состояние называет выбранную задачу и предлагает снять фильтр. Без фильтра текст соответствует выбранной вкладке и не заявляет об отсутствии всей переписки.

### Requirement: Канонический короткий адрес согласования задачи
При формировании ссылки на согласование задачи система SHALL использовать /r/{id} и сохранять параметр snapshot. Ранее выданные /review/{id} SHALL открывать то же решение с теми же проверками доступа, снимка и подписи.

#### Scenario: Старое приглашение и новая ссылка открывают один снимок
- **GIVEN** ожидающее согласование и ранее выданный URL /review/{id}?snapshot=...
- **WHEN** участник открывает этот URL или новую ссылку /r/{id}?snapshot=... из почты
- **THEN** оба пути применяют одинаковую проверку снимка и поддерживают штатное подписание; устаревший снимок не позволяет подтвердить новое решение.

### Requirement: Поиск в почте
При открытии /inbox с параметром q система SHALL искать буквальную подстроку без учета регистра в теме, ключе и названии задачи и тексте видимых реплик. Поиск SHALL учитывать scope, task_id и ACL до ограничения числа результатов. Пустая после удаления крайних пробелов строка SHALL показывать обычную вкладку. Переключение вкладок SHALL сохранять q и task_id; очистка q SHALL сохранять вкладку и задачу.

#### Scenario: Поиск по старой реплике
- **GIVEN** доступный тред выбранной вкладки содержит старую реплику с искомым словом за пределами первой страницы и более позднее сообщение без этого слова
- **WHEN** участник ищет слово в другом регистре
- **THEN** строка показывает фрагмент найденной реплики и ведет к ее якорю; при нескольких совпадениях выбирается самая свежая видимая совпавшая реплика.

#### Scenario: Ограничение поиска и выход из пустого результата
- **GIVEN** выбран фильтр задачи и искомая строка есть только в чужой restricted-реплике или в другой задаче
- **WHEN** участник отправляет поиск, а затем очищает строку
- **THEN** появляется "Ничего не найдено" с действием "Очистить поиск", скрытые совпадения не раскрываются; после очистки восстанавливается та же вкладка с тем же фильтром задачи.

### Requirement: Название спецификации при чтении
При рендеринге /s/{slug} система SHALL показывать название один раз, если первый содержательный блок Markdown является H1 с тем же видимым текстом. Исходная спецификация SHALL сохраняться без изменений.

#### Scenario: Документ начинается с собственного названия
- **GIVEN** название документа "Capability: action-pages" и совпадающий начальный H1
- **WHEN** пользователь открывает страницу спецификации
- **THEN** название показывается один раз; раздел Requirements и последующее содержание сохраняются. При отличающемся или отсутствующем начальном H1 содержание отображается полностью.

### Requirement: Двойная идентичность Principal и Executor в action_pages, task_messages и Go SSR UI
When an authenticated principal or agent creates an `ActionPage` via `POST /api/v1/pages`, posts a message via `POST /api/v1/tasks/{id}/messages`, or views `/inbox`, `/t/{id}`, `/p/{id}`, or `/proposals`, `control-plane` SHALL persist the resolved `ExecutorIdentity` (`created_by_kind`, `created_by_agent`, `created_by_session` on `action_pages`; `author_kind`, `author_agent`, `author_session` on `task_messages`), record real `agent_kind` and `session_id` in `audit_events`, and render resolved actor display names with explicit Russian executor badges (`Участник`, `Агент · <agent>`, `Система`) across `/inbox`, `/t/{id}`, `/p/{id}`, and `/proposals` while escaping all untrusted header values.

#### Scenario: Страница действия и сообщение от агента отображают бейдж агента в UI и реальный аудит
- **GIVEN** аутентифицированный участник `dev-1` с именем `Developer 1` отправляет `POST /api/v1/pages` и `POST /api/v1/tasks/{id}/messages` с заголовками `X-Executor-Kind: agent`, `X-Agent-Kind: agy` и `X-Agent-Session: sess-wave-1`
- **WHEN** участник открывает `/inbox`, `/t/{id}` и `/p/{id}` в браузере и запрашивает `GET /api/v1/audit`
- **THEN** сохраненные записи содержат `created_by_kind=agent`/`author_kind=agent`, `agent=agy` и `session=sess-wave-1`, все три HTML-страницы отображают имя `Developer 1` с бейджем `Агент · agy`, а в `audit_events` записаны `agent_kind=agy` и `session_id=sess-wave-1` вместо заглушки `api`.

#### Scenario: Cookie-сессия всегда фиксируется как человек независимо от заголовков агента
- **GIVEN** браузерный пользователь с валидной cookie `sdd_session` и CSRF-токеном отправляет `POST /t/{id}/reply` или `POST /p/{id}/respond` с подставленными заголовками `X-Executor-Kind: agent` и `X-Agent-Kind: codex`
- **WHEN** `control-plane` обрабатывает запрос
- **THEN** middleware игнорирует агентские заголовки для cookie-сессии, фиксирует `executor.Kind = human`, `agent_kind = web` и `session_id = web_session.id`, и рендерит бейдж `Участник`.

### Requirement: Живая панель активных агентов в Go SSR `/inbox` и `/tasks` с соблюдением ACL
When an authenticated user opens `GET /inbox` or `GET /tasks` while active unexpired `agent_leases` exist, `control-plane` SHALL render a compact pure-Go SSR `"Активные агенты"` panel showing each agent's resolved actor name, executor badge, logical `worktree_key`/branch, SDD phase, state (`working`, `waiting_human`, `idle`), conflict summary, and a direct link to an open `/p/{id}` page ONLY when the viewer passes audience ACL for that page, and SHALL provide a CSRF-protected `POST /leases/release` control for the owner's own leases or `RoleAdmin`.

#### Scenario: Панель активных агентов показывает статус ожидания с ACL-проверенной ссылкой на /p/{id}
- **GIVEN** активный lease `dev-1` (`agy`, `state=waiting_human`) привязан к открытой `restricted` странице `P1` (видимой `dev-1` и `admin-1`, но скрытой от `dev-2`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** оба видят панель `"Активные агенты"` с именем `dev-1`, бейджем `Агент · agy` и статусом ожидания, `dev-1` видит прямую ссылку на `/p/P1` и кнопку `"Освободить"`, а `dev-2` не получает ссылку на скрытую `restricted` страницу и не может освободить чужой lease.

### Requirement: Мягкая editorial/Notion дизайн-система, адаптивный 2-колоночный макет и ACL-счетчики шапки на чистом CSS
When an authenticated user opens any Go SSR page (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`), `control-plane` SHALL render a pure-CSS editorial/Notion design system embedded via `embed.FS` without external CDN assets or Node.js build runtimes, preserving the exact `Content-Security-Policy` (`img-src 'none'`, `default-src 'none'`, `frame-ancestors 'none'`) and `Cache-Control: no-store`, providing light/dark theming with an explicit theme toggle, sticky top navigation with ACL-filtered pending counters (`data-count`) while preserving exact section links, and a responsive 2-column reading layout (`.tg-split` with sticky `.tg-aside`) on detail pages (`/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`).

#### Scenario: Единая editorial-шапка показывает ACL-безопасные счетчики без раскрытия чужих restricted-страниц
- **GIVEN** в `control-plane` есть 1 открытая командная страница для `dev-1`, 1 открытая `restricted`-страница для `admin-1` (скрытая от `dev-2`) и 1 ожидающее предложение `pending`
- **WHEN** `admin-1` и `dev-2` открывают `GET /inbox` и `GET /s/{slug}` по cookie `sdd_session`
- **THEN** оба ответа возвращают строгий `Content-Security-Policy` и `Cache-Control: no-store`, содержат `.tg-topnav` с точными ссылками `>Входящие</a>`, `>Задачи</a>`, `>Предложения</a>`, `>Спецификации</a>`, при этом счетчик `data-count` на ссылке `/inbox` у `dev-2` не учитывает скрытую `restricted`-страницу `admin-1`, а в HTML и CSS отсутствуют внешние ссылки на шрифты, скрипты или изображения.

#### Scenario: Адаптивный 2-колоночный макет на страницах чтения и сохранение безопасности формы входа
- **GIVEN** опубликованная спецификация `/s/{slug}`, страница действия `/p/{id}` и задача `/t/{id}`
- **WHEN** неавторизованный пользователь запрашивает `/s/{slug}`, а затем авторизованный пользователь открывает `/s/{slug}`, `/p/{id}` и `/t/{id}`
- **THEN** неавторизованный запрос рендерит только форму входа `id="login-form"` без счетчиков и без метаданных потока событий, а авторизованные страницы рендерят 2-колоночную структуру `.tg-split` с боковой панелью `.tg-aside`, статус-точками и встроенным переключателем темы без использования `<img>` или `data:image/`.

### Requirement: Серверная подсветка кода на чистом Go и автоматическое оглавление `h2`/`h3` в Markdown
When `control-plane` renders Markdown content on `/s/{slug}`, `/p/{id}`, or `/t/{id}`, it SHALL highlight fenced code blocks with known languages server-side in pure Go using CSS classes (`.chroma`) and a copy-code control, fall back safely to HTML-escaped code for unknown languages, escape all raw HTML in Markdown and code blocks fail-closed, wrap tables in a scrollable container (`.tg-table-wrap`), and extract deterministic anchor IDs and a table of contents (`.tg-toc`) exclusively from `<h2>` and `<h3>` headings without altering or duplicating `<h1>` headings.

#### Scenario: Подсветка Go-кода, безопасное экранирование XSS и оглавление по h2/h3 без порчи H1
- **GIVEN** спецификация `/s/{slug}` с названием `"API Guide"`, отличающимся заголовком `# Overview`, разделами `## Architecture`, `### Auth Flow`, блоком ````go` с кодом и raw-тегом `<script>alert(1)</script>` внутри текста и внутри блока кода
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`
- **THEN** блок Go-кода рендерится с классами `.chroma` и кнопкой копирования, сырой `<script>alert(1)</script>` экранирован и не появляется в HTML, `<h1>Overview</h1>` сохраняется без изменений, а оглавление `.tg-toc` в `.tg-aside` содержит якорные ссылки только на `Architecture` и `Auth Flow`.

### Requirement: Progressive Enhancement -- live SSE-баннер, клавиатурная навигация и палитра команд `<dialog>`
When an authenticated user opens a Go SSR page, `control-plane` SHALL embed a progressive-enhancement script within the existing CSP that connects to `GET /api/v1/events` using same-origin `sdd_session` cookies and `Recovery-Version: recovery.v1` starting from the SSR-provided `data-stream-epoch` and `data-stream-cursor` attributes to display a non-intrusive refresh banner on new ACL-visible events without storing auth tokens in browser storage, and SHALL provide keyboard navigation (`j`/`k`, `Enter`, `/`, `g+i/t/p/s`, `Cmd/Ctrl+Enter`) and a native `<dialog id="tg-cmdk">` command palette (`Cmd/Ctrl+K`) while keeping all core reading, search, and form workflows fully functional when JavaScript is disabled.

#### Scenario: Авторизованные SSR-страницы передают курсор SSE, палитру команд и сохраняют работоспособность без JS
- **GIVEN** авторизованный участник с валидной cookie `sdd_session` открывает `/inbox` и `/p/{id}`
- **WHEN** сервер рендерит HTML этих страниц
- **THEN** элемент `<main>` содержит валидные атрибуты `data-stream-epoch` и `data-stream-cursor` для подписки на `/api/v1/events` по `recovery.v1`, разметка содержит нативный `<dialog id="tg-cmdk">` и встроенный progressive-enhancement скрипт без сохранения токенов в `localStorage`/`sessionStorage`, а формы поиска `/inbox` и ответа `/p/{id}/respond` остаются стандартными HTML-формами, работающими без JavaScript.

### Requirement: Отдельная чистая Go SSR-страница ленты событий `/events` с фильтрацией по ACL
When a user requests `GET /events`, `control-plane` SHALL enforce authentication before reading any events from storage (rendering `login.html` when unauthenticated), filter all loaded `events` through `canActorSeeEvent` so restricted events are never revealed to unauthorized viewers, render a pure-Go SSR editorial feed ordered newest-first with category tabs (`all`, `mail`, `tasks`, `specs`, `system`), literal metadata search (`q`), deep links to the related SSR pages (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`, `/tasks`), and a `"События"` link in `.tg-topnav`, preserving exact `Content-Security-Policy` and `Cache-Control: no-store`.

#### Scenario: Страница `/events` защищена до чтения БД и скрывает чужие restricted-события
- **GIVEN** в журнале событий есть командное событие `spec.updated` и приватное `restricted`-событие `action_page.responded` для `admin-1` (недоступное `dev-2`)
- **WHEN** неавторизованный клиент, затем `admin-1` и `dev-2` открывают `GET /events`
- **THEN** неавторизованный запрос получает только форму входа `id="login-form"` без событий, `admin-1` видит оба события с прямыми ссылками и заголовками `actionPageCSP`/`no-store`, а `dev-2` видит только `spec.updated` и не видит приватное событие `admin-1`.

### Requirement: Уровни гейтов L0-L3, приоритизация /inbox и быстрый ответ L1
Система MUST поддерживать классификацию обращений по уровням гейтов (`L0` для `task_messages.kind=status_note`, `L1|L2|L3` для `action_pages.gate_level` со значением по умолчанию `L2`), приоритизировать открытые элементы в `/inbox` и `/api/v1/inbox` в порядке `L3 -> L2 -> L1 -> L0/прочее` (с сортировкой по `updated_at DESC` при равном уровне), поддерживать фильтрацию `?gate=L3|L2|L1|L0`, отображать русские бейджи уровней, обеспечивать быстрый 1-клик ответ для открытых `L1` страниц (`mode=single`) прямо из `/inbox` и требовать явного подтверждения для `L3` на `/p/{id}`.

#### Scenario: Приоритизация открытых элементов /inbox и фильтр по уровню гейта
- GIVEN в control-plane созданы открытые ActionPage уровней `L1`, `L2` и `L3` (причем `L1` создана позже `L3`) и сообщение `status_note` (`L0`)
- WHEN пользователь открывает `GET /inbox` или вызывает `GET /api/v1/inbox`
- THEN открытые элементы упорядочены строго `L3 -> L2 -> L1`, в HTML отображаются бейджи `L3 · Эскалация`, `L2 · Чекпоинт`, `L1 · Уточнение`, `status_note` не засоряет `scope=mine`, а фильтр `?gate=L3` возвращает только элементы уровня `L3`

#### Scenario: Быстрый 1-клик ответ L1 из /inbox и обязательное подтверждение L3
- GIVEN открыты ActionPage уровня `L1` (`mode=single`) и ActionPage уровня `L3`
- WHEN авторизованный участник в `/inbox` нажимает 1-клик кнопку варианта на `L1` странице (с валидным `_csrf`, `page_sha256` и `return_to=/inbox`)
- THEN `POST /p/{id}/respond` фиксирует ответ, перенаправляет на `/inbox` (`303 See Other`), а попытка ответить на `L3` страницу без явного подтверждения `confirm_l3` отклоняется с `422 Unprocessable Entity` (и фиксируется только при явном `confirm_l3=true`)

### Requirement: Структурированные замечания ревью annotations[] на /p/{id}, /r/{id} и /t/{id}
Система MUST принимать структурированные замечания `annotations[]` (`file_path`, `line_range`, `requirement_ref`, `comment`) при ответе на `/p/{id}` (JSON и HTML) и при фиксации решения на `/r/{id}` (`/api/v1/tasks/{id}/workflow/decision` и `/workflow/decision/confirm`), проверять их fail-closed сканером секретов/PII и санитизировать `file_path` (запрещая абсолютные пути хоста, `..` и `\`), а также отображать сохраненные замечания в `GET /api/v1/pages/{id}`, `/p/{id}`, `/r/{id}` и `/t/{id}`.

#### Scenario: Сохранение и отображение структурированных замечаний с защитой от утечек
- GIVEN открыта ActionPage `/p/{id}` и пользователь отправляет ответ с `annotations[]` (`file_path: "internal/api/action_pages.go"`, `line_range: "520-540"`, `requirement_ref: "R3"`, `comment: "Уточнить проверку L3"`)
- WHEN вызывается `POST /p/{id}/respond`
- THEN замечания сохраняются в `ActionPageResponse.Annotations`, возвращаются в `GET /api/v1/pages/{id}`, отображаются в HTML на `/p/{id}` и `/t/{id}`, а SSE `action_page.responded` содержит только метаданные (`gate_level`, `annotations_count`) без сырого текста

#### Scenario: Блокировка секретов и небезопасных путей в annotations[]
- GIVEN пользователь или клиент передает в `annotations[]` путь `file_path: "/Users/secret/.env"` или `../escape.go`, либо секретный токен в `comment`
- WHEN вызывается `POST /p/{id}/respond` или `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- THEN запрос отклоняется fail-closed со статусом `422 Unprocessable Entity`, и данные не записываются в хранилище

### Requirement: Копирование SHA и идентификаторов кликом по токену с пунктирной обводкой
When `control-plane` renders SHA-256 digests or copyable identifiers in Go SSR sidebars, footers, or overview cards (`/s/{slug}`, `/p/{id}`, `/r/{id}`, `/specs`, `/proposals`), it SHALL omit separate `"Копировать"` / `"Копировать SHA"` buttons next to the digest and SHALL render the token itself as an accessible `<button type="button" class="tg-copyable" data-copy-text="...">` styled with a dashed border (`border: 1px dashed`) that copies the full value on click while preserving the copy-code control (`data-copy-code`) on fenced code blocks.

#### Scenario: Токены SHA копируются по прямому клику без отдельной кнопки «Копировать»
- **GIVEN** опубликованная спецификация `/s/{slug}` и страница действия `/p/{id}` с известными SHA-256
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, `GET /p/{id}` и `GET /specs`
- **THEN** в HTML отсутствуют отдельные кнопки `"Копировать SHA"` и `>Копировать</button>` рядом с SHA, сами токены SHA отрендерены как `class="tg-copyable"` с атрибутом `data-copy-text` содержащим полный 64-символьный SHA-256, в `styles.css` для `.tg-copyable` задана пунктирная обводка `dashed`, а кнопки копирования блоков кода `data-copy-code` сохранены.

### Requirement: Заполнение превью и счетчиков карточек `/specs` из связанного материала при пустом `BodyText`
When `control-plane` renders `GET /specs` and a `SpecRecord` has an empty `BodyText` with a non-empty `SourceMaterialID`, it SHALL load the referenced material and, if it is `ExposureActive` in zone `confirmed` or `team`, extract the card excerpt, requirement count, and scenario count from the material body so PostgreSQL-backed `/specs` cards display informative summaries without leaking revoked or quarantined materials.

#### Scenario: Карточка `/specs` показывает отрывок и счетчики из активного материала, скрывая отозванный материал
- **GIVEN** в хранилище есть спецификация со ссылкой `SourceMaterialID` на активный `confirmed`-материал (с 2 `### Requirement:` и 3 `#### Scenario:`) и спецификация со ссылкой на отозванный (`revoked`) материал, при пустом `SpecRecord.BodyText`
- **WHEN** авторизованный пользователь открывает `GET /specs`
- **THEN** карточка первой спецификации отображает отрывок текста, `Требований: 2` и `Сценариев: 3`, а содержимое отозванного материала не раскрывается в превью второй карточки.

### Requirement: Управление MAINTAINERS в Go SSR UI на /specs
The system SHALL render the current capability maintainers table on `/specs` for all authenticated users, and SHALL render cookie+CSRF protected HTML forms (`POST /specs/maintainers` and `POST /specs/maintainers/delete`) exclusively for human administrators (`RoleAdmin`), rejecting non-admin or invalid-CSRF submissions with `403 Forbidden`.

#### Scenario: Администратор назначает и удаляет мейнтейнера через /specs, а обычный разработчик видит таблицу только для чтения
- **GIVEN** аутентифицированные браузерные сессии администратора `admin-1` и разработчика `dev-2`
- **WHEN** `admin-1` открывает `/specs` и отправляет форму `POST /specs/maintainers` с валидным `csrf_token`, а `dev-2` открывает `/specs` и пытается отправить `POST /specs/maintainers`
- **THEN** запрос `admin-1` сохраняет мейнтейнера и перенаправляет `303 See Other` на `/specs`, в таблице отображается новый мейнтейнер, `dev-2` видит таблицу без формы редактирования, а прямой `POST` от `dev-2` отклоняется со статусом `403 Forbidden`

### Requirement: Отображение и обработка handoff и черновиков draft_answer в /inbox и /t/{task_id}
The system SHALL display pending `handoff` requests addressed to the viewer in `/inbox` and full handoff lifecycle cards on `/t/{task_id}` with cookie+CSRF human action controls (`Принять`, `Завершить`, `Отклонить`) authorized by participant role, and SHALL display `draft_answer` signoff ActionPages in `/inbox` at gate level `L2` with a link back to the task thread.

#### Scenario: Человек принимает передачу задачи из /t/{task_id} и видит черновик ответа L2 в /inbox
- **GIVEN** на `dev-2` открыт `handoff` по задаче `T1` и создан `draft_answer` (связанный с `L2` ActionPage)
- **WHEN** `dev-2` открывает `/inbox` и `/t/{T1}`, а затем отправляет HTML-форму принятия передачи с валидным `csrf_token`
- **THEN** в `/inbox` отображаются открытый `handoff` и страница подписи `L2`, форма принятия на `/t/{T1}` переводит `handoff` в `accepted`, обновляет владельца задачи и перенаправляет `303 See Other` обратно на `/t/{T1}`

### Requirement: Копирование канонической ссылки на страницах `/p/{id}` и `/s/{slug}`
When an authenticated user views `GET /p/{id}` or `GET /s/{slug}`, `control-plane` SHALL render a "Скопировать ссылку" action button (`button.tg-aside-link`) in the sidebar `.tg-aside-actions` with `data-copy-url` pointing to the canonical page path (`/p/<id>` or `/s/<slug>`), alongside existing `.tg-copyable` SHA-256 copy controls, and the embedded `ui_enhance.js` SHALL resolve `data-copy-url` against `window.location.origin` and copy the resulting absolute URL using the existing clipboard helper with plain-HTTP fallback and temporary visual feedback (`is-copied`).

#### Scenario: Кнопка копирования канонической ссылки на `/p/{id}` и сохранение копирования SHA-256
- **GIVEN** опубликованная страница действия `ActionPage` с идентификатором `<id>` и авторизованный по `sdd_session` пользователь
- **WHEN** пользователь открывает `GET /p/<id>`
- **THEN** HTML-страница содержит в блоке `.tg-aside-actions` кнопку `button.tg-aside-link` с атрибутом `data-copy-url="/p/<id>"` и подписью `[data-copy-label]` «Скопировать ссылку», сохраняет существующие `.tg-copyable` кнопки с `data-copy-text` для полного SHA-256, а встроенный скрипт содержит обработчик `[data-copy-url]`.

#### Scenario: Кнопка копирования канонической ссылки на `/s/{slug}` доступна независимо от прав утверждения
- **GIVEN** спецификация OpenSpec со slug `<slug>` в `control-plane` и авторизованный пользователь (как с правом утверждения, так и без него)
- **WHEN** пользователь открывает `GET /s/<slug>`
- **THEN** HTML-страница всегда отображает блок `.tg-aside-actions` с кнопкой `button.tg-aside-link` (`data-copy-url="/s/<slug>"`, подпись «Скопировать ссылку»), сохраняет существующие `.tg-copyable` элементы для `slug` и `SHA-256` и не раскрывает страницу неавторизованному браузеру без `sdd_session`.

### Requirement: Разгрузка верхнего tg-kicker на детальных страницах без дублирования метаданных с tg-aside
When an authenticated user opens a detail page (`GET /p/{id}`, `GET /t/{id}`, `GET /r/{id}`, or `GET /s/{slug}`), `control-plane` SHALL render a concise `.tg-kicker` header containing only primary navigation back-link and essential status context (plus gate level badge on `/p/{id}` and task key on `/t/{id}`), SHALL NOT duplicate secondary metadata or action links that already appear in `.tg-aside`, and SHALL display all secondary metadata (including author with executor badge, recipient, creation time, audience, task version, revision, and reviewer) inside the `.tg-aside` summary card while preserving strict `Content-Security-Policy` and `Cache-Control: no-store`.

#### Scenario: Компактный tg-kicker на /p/{id} и /t/{id} с полными метаданными в tg-aside
- **GIVEN** командная задача `T1` с версией `v2` и открытая страница действия `/p/{id}` уровня `L2` от агента `dev-1` (`Агент · agy`) для `admin-1` с привязкой к `T1` и ссылкой на тред
- **WHEN** авторизованный участник открывает `GET /p/{id}` и `GET /t/{T1}`
- **THEN** на `/p/{id}` верхний `.tg-kicker` содержит ссылку возврата, статус и бейдж `L2`, но не дублирует `TaskLabel`, `RefLabel`, `AudienceLabel`, `Автор`, `Кому`, `CreatedAt` и ссылки `Тред задачи`/`Согласование /r`, а все эти поля (включая `Агент · agy`) отображаются в `.tg-aside`; на `/t/{T1}` верхний `.tg-kicker` содержит ссылку возврата, ключ задачи и статус, а версия `v2` и метка доступа отображаются в `.tg-aside`.

#### Scenario: Компактный tg-kicker на /r/{id} и /s/{slug} без дублирования ревизии и принимающего
- **GIVEN** ожидающее согласование `/r/{id}?snapshot=<sha>` с ревизией и принимающим, а также опубликованная спецификация `/s/{slug}` с ревизией
- **WHEN** авторизованный участник открывает `GET /r/{id}?snapshot=<sha>` и `GET /s/{slug}`
- **THEN** верхний `.tg-kicker` на `/r/{id}` содержит только ссылку возврата и статус без повторения ревизии и имени принимающего, а верхний `.tg-kicker` на `/s/{slug}` содержит только ссылку возврата и статус без повторения `rev`, при этом ревизия и принимающий сохранены в `.tg-aside`.

### Requirement: Единый мобильный сворачиваемый TOC и scrollspy на страницах /s/{slug}, /p/{id} и /t/{id}
When `control-plane` renders `/s/{slug}`, `/p/{id}`, or `/t/{id}` with a non-empty `TOC`, it SHALL render a unified collapsible mobile table of contents (`<details class="tg-toc-mobile">`, collapsed by default without requiring JavaScript, displaying section count in `<summary>`, visible below `1040px` and hidden on desktop) alongside the desktop `.tg-aside` navigation (`<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">` containing `<ul class="tg-toc">` with `h2`/`h3` headings only), and the embedded `ui_enhance.js` SHALL provide scrollspy highlighting (`.is-active` and `aria-current="location"`) across `/s/{slug}`, `/p/{id}`, and `/t/{id}` with clean re-initialization on `htmx:afterSwap`.

#### Scenario: Единый сворачиваемый мобильный TOC на /s/{slug}, /p/{id} и /t/{id} без зависимости от JS
- **GIVEN** спецификация `/s/{slug}`, страница действия `/p/{id}` и задача `/t/{id}`, содержащие заголовки `##` и `###` (а спецификация также содержит `# Overview`)
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, `GET /p/{id}` и `GET /t/{id}`
- **THEN** каждая из трех страниц содержит свернутый по умолчанию `<details class="tg-toc-mobile">` со счетчиком разделов и десктопный `<nav class="tg-aside-card tg-toc-desktop">` с `class="tg-toc"` (содержащий только `h2`/`h3` без `Overview`), а `styles.css` скрывает `.tg-toc-mobile` на десктопе и переключает видимость на `.tg-toc-mobile` при `@media (max-width: 1039px)`.

#### Scenario: Scrollspy в ui_enhance.js подсвечивает активный раздел и переинициализируется после hx-boost
- **GIVEN** встроенные ассеты `ui_enhance.js` и `styles.css` на детальных страницах с оглавлением
- **WHEN** пользователь прокручивает документ или переходит между страницами через `hx-boost` (`htmx:afterSwap`)
- **THEN** `ui_enhance.js` содержит логику scrollspy (отслеживание заголовков, выставление `.is-active` и `aria-current="location"`, отключение предыдущего наблюдателя на `htmx:afterSwap` и закрытие `.tg-toc-mobile` при клике по якорной ссылке), а `styles.css` задает стили для активного пункта оглавления.

### Requirement: Копируемый публичный Ed25519-ключ браузера и структурированный diff требований на /r/{id}
When an authenticated reviewer opens `GET /r/{id}?snapshot=<sha>` (or `GET /review/{id}?snapshot=<sha>`), `control-plane` SHALL render the browser public Ed25519 key using an accessible `<button type="button" class="tg-copyable" data-copy-text="...">` control both in the key-registration notice (`#key-reg-box` when the key is unbound or mismatched) and in the `.tg-aside` summary card (when a browser key is present) using safe DOM construction without `innerHTML` and without storing private keys in `localStorage`/`sessionStorage`, and SHALL render requirement changes with semantic status classes (`tg-req-added`, `tg-req-removed`, `tg-req-changed`, `tg-req-unchanged`) and a structured `.tg-req-diff` block (`.tg-req-diff-prev` "Было" and `.tg-req-diff-curr` "Стало") instead of a flat `Ранее:` line.

#### Scenario: Публичный Ed25519-ключ браузера копируется через tg-copyable без innerHTML
- **GIVEN** командная задача с ожидающим решением `workflow.Pending`, открытая администратором-принимающим по `GET /r/{id}?snapshot=<sha>` с cookie `sdd_session`
- **WHEN** сервер рендерит страницу согласования
- **THEN** HTML содержит скрытую строку `#browser-key-row` с кнопкой `#browser-key-copy` (`class="tg-copyable"`), скрипт привязки ключа создает кнопку `class="tg-copyable"` с `data-copy-text` внутри `#key-reg-box` через `createElement`/`textContent` без использования `innerHTML`, а приватный ключ остается неэкспортируемым в IndexedDB `sdd-reviewer-keys`.

#### Scenario: Структурированный визуальный diff требований на /r/{id} вместо плоского "Ранее:"
- **GIVEN** командная задача с утвержденной версией (`R1`, `R2`) и ожидающей утверждения новой версией, в которой `R1` изменено, `R2` удалено, а `R3` добавлено
- **WHEN** принимающий открывает `GET /r/{id}?snapshot=<sha>`
- **THEN** в HTML элементы списка требований имеют семантические классы `tg-req-changed`, `tg-req-removed` и `tg-req-added`, для измененного `R1` рендерится структурированный блок `class="tg-req-diff"` с подблоками `class="tg-req-diff-prev"` ("Было") и `class="tg-req-diff-curr"` ("Стало") вместо плоской строки `Ранее:`, а в `styles.css` определены стили этих блоков с использованием переменных темы.

### Requirement: Сохранение черновика ответа в sessionStorage и вынос логики композера /t/{id} в ui_enhance.js
When `control-plane` renders `GET /t/{id}` with reply permissions (`CanReply=true`), it SHALL omit any inline `<script>` inside `thread.html`, expose task and actor context via data attributes (`data-thread-composer`, `data-task-id`, `data-current-actor`) on the reply form, handle reply delivery hints, quote-reply actions, and parent clearing inside `ui_enhance.js` with `htmx:afterSwap` support, persist and restore the user's draft (`body_markdown`, `recipient_actor_id`, `kind`, `parent_id`, quote banner label) in `sessionStorage` keyed by task ID (`sdd_thread_draft_v1:<task_id>`) without ever storing auth tokens or CSRF tokens, and keep `POST /t/{id}/reply` fully functional without JavaScript.

#### Scenario: Композер /t/{id} без inline-скрипта с сохранением черновика в sessionStorage и поддержкой hx-boost
- **GIVEN** командная задача `T1` и авторизованный участник с правом ответа
- **WHEN** участник открывает `GET /t/{T1}`
- **THEN** секция `#reply-box` не содержит встроенного тега `<script>`, форма ответа содержит `data-thread-composer`, `data-task-id="<T1>"` и `data-current-actor`, а встроенный `ui_enhance.js` содержит обработчики цитирования `.tg-quote-btn[data-parent]`, подсказки `#reply-delivery-hint`, сохранения/восстановления/очистки черновика в `sessionStorage` по префиксу `sdd_thread_draft_v1:` и реинициализацию на `htmx:afterSwap`.

#### Scenario: Работоспособность формы /t/{id}/reply без JavaScript и отсутствие утечек токенов
- **GIVEN** командная задача `T1` и браузер с отключенным JavaScript
- **WHEN** авторизованный участник отправляет стандартную HTML-форму `POST /t/{T1}/reply` с `_csrf`, `body_markdown` и `kind=reply`
- **THEN** сообщение сохраняется в треде задачи с перенаправлением `303 See Other`, а логика черновиков в `ui_enhance.js` не сохраняет `_csrf`, `sdd_session` или токены авторизации в `sessionStorage`.

### Requirement: Множественные структурированные замечания annotations[] на /p/{id} и /r/{id} с graceful degradation
When `control-plane` renders an open commentable `/p/{id}` (`AllowComment=true`, modes `confirm`, `single`, `multi`) or a signable `/r/{id}` (`CanSign=true`), it SHALL render a repeatable annotations container (`.tg-ann-rows` with `data-ann-rows` and `data-ann-max="50"`) containing at least one ready `.tg-ann-row` input group (ensuring graceful degradation without JavaScript on `/p/{id}`) along with add (`[data-ann-add]`) and remove (`[data-ann-remove]`) controls handled via delegated listeners in `ui_enhance.js`, and `/r/{id}` confirmation signing SHALL collect all non-empty `.tg-ann-row` entries into `payload.annotations`, validate that each non-empty row has a comment, and sign `sdd-harness/chat-confirmation/v2` over `SHA-256(JSON.stringify(payload.annotations))`.

#### Scenario: Отправка нескольких структурированных замечаний на /p/{id} и работа базовой строки без JS
- **GIVEN** открытая страница действия `/p/{id}` с `AllowComment=true` и авторизованный участник с cookie `sdd_session` и CSRF-токеном
- **WHEN** участник открывает `GET /p/{id}`, а затем отправляет `POST /p/{id}/respond` с двумя наборами полей `annotation_file_path`, `annotation_line_range`, `annotation_requirement_ref`, `annotation_comment` (а также отдельно проверяется отправка одной базовой строки без JS)
- **THEN** HTML на `/p/{id}` содержит контейнер `data-ann-rows`, базовую строку `.tg-ann-row` и кнопки `data-ann-add`/`data-ann-remove`, `POST /p/{id}/respond` сохраняет оба замечания в `ActionPageResponse.Annotations` с fail-closed проверкой сканера и отображает оба замечания в квитанции на `/p/{id}` и `/t/{id}`.

#### Scenario: Подписание решения на /r/{id} с несколькими структурированными замечаниями
- **GIVEN** ожидающее согласование `/r/{id}?snapshot=<sha>` с `CanSign=true`
- **WHEN** принимающий открывает `GET /r/{id}?snapshot=<sha>`
- **THEN** блок `#ann-box` содержит контейнер `data-ann-rows`, базовую строку `.tg-ann-row` с полями `data-ann-field="file_path|line_range|requirement_ref|comment"` и кнопки `data-ann-add`/`data-ann-remove`, а скрипт подписания собирает все непустые `.tg-ann-row` в массив `payload.annotations`, отклоняет строку без текста комментария до отправки и вычисляет подпись `sdd-harness/chat-confirmation/v2` по полному массиву `payload.annotations`.
