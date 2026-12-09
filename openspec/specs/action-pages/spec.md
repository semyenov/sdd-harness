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
When an authenticated user opens `GET /inbox` or `GET /tasks`, `control-plane` SHALL NOT render the heavy active-agents strip (`.tg-agents-strip` / `.tg-agents-bar` / `<details class="tg-agents-details">`) in the page body so the top of the viewport stays focused on mail and tasks; instead, live active-agent visibility SHALL be provided via the `#tg-nav-agents` top-navigation indicator linking to the dedicated `/agents` operator console (as specified in `agent-live-activity-ui`). On `GET /tasks`, each task card with an active lease SHALL continue to render a compact badge with agent progress and current activity summary when present, enforcing strict ACL for all displayed fields.

#### Scenario: Чистая шапка `/inbox` и `/tasks` без блока `.tg-agents-strip` и сохранение бейджа агента в карточке задачи на `/tasks`
- **GIVEN** активный lease `dev-1` (`agy`, `phase=implement`, `state=working`, `activity_summary="run_command go test"`, `task_progress="3/5"`) привязан к задаче `T1` (`SDD-42`, `"Улучшить статус агентов"`)
- **WHEN** авторизованный участник открывает `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** в теле `/inbox` и `/tasks` отсутствует секция `.tg-agents-strip` и свернутый `<details class="tg-agents-details">`, в верхнем меню обеих страниц присутствует живой пункт `id="tg-nav-agents"` (`href="/agents"`) с `data-count="1"` и `data-agents-state="working"`, а на `/tasks` карточка задачи `T1` по-прежнему отображает компактный бейдж активного агента с прогрессом `3/5` и текущей активностью `run_command go test`.

### Requirement: Мягкая editorial/Notion дизайн-система, адаптивный 2-колоночный макет и ACL-счетчики шапки на чистом CSS
When an authenticated user opens any Go SSR page (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`), `control-plane` SHALL serve the pure-CSS editorial/Notion design system from embedded `embed.FS` via versioned same-origin `/assets/<name>.<hash>.<ext>` routes without external CDN assets or Node.js build runtimes, enforcing strict `Content-Security-Policy` (`default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`) and `Cache-Control: no-store` on HTML responses, providing light/dark theming with an explicit theme toggle, sticky top navigation with ACL-filtered pending counters (`data-count`) while preserving exact section links, and a responsive 2-column reading layout (`.tg-split` with sticky `.tg-aside`) on detail pages (`/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`).

#### Scenario: Единая editorial-шапка с внешним кэшируемым CSS и ACL-безопасными счетчиками без утечки restricted-страниц
- **GIVEN** в `control-plane` есть 1 открытая командная страница для `dev-1`, 1 открытая `restricted`-страница для `admin-1` (скрытая от `dev-2`) и 1 ожидающее предложение `pending`
- **WHEN** `admin-1` и `dev-2` открывают `GET /inbox` и `GET /s/{slug}` по cookie `sdd_session`
- **THEN** оба HTML-ответа возвращают строгий `Content-Security-Policy` (с `default-src 'none'`, `img-src 'none'`, `frame-ancestors 'none'`, `style-src 'self' 'unsafe-inline'`, `script-src 'self' 'unsafe-inline'`) и `Cache-Control: no-store`, подключают версионированный `<link rel="stylesheet" href="/assets/styles.<hash>.css">` без инлайна `styles.css`, содержат `.tg-topnav` с точными ссылками `>Входящие</a>`, `>Задачи</a>`, `>Предложения</a>`, `>Спецификации</a>`, при этом счетчик `data-count` на ссылке `/inbox` у `dev-2` не учитывает скрытую `restricted`-страницу `admin-1`, а в HTML и CSS отсутствуют внешние ссылки на шрифты, скрипты или изображения.

#### Scenario: Адаптивный 2-колоночный макет на страницах чтения и сохранение безопасности формы входа
- **GIVEN** опубликованная спецификация `/s/{slug}`, страница действия `/p/{id}` и задача `/t/{id}`
- **WHEN** неавторизованный пользователь запрашивает `/s/{slug}`, а затем авторизованный пользователь открывает `/s/{slug}`, `/p/{id}` и `/t/{id}`
- **THEN** неавторизованный запрос рендерит только форму входа `id="login-form"` со ссылкой на `/assets/styles.<hash>.css` без счетчиков, без `data-logout` и без метаданных потока событий, а авторизованные страницы рендерят 2-колоночную структуру `.tg-split` с боковой панелью `.tg-aside`, статус-точками и встроенным переключателем темы без использования `<img>` или `data:image/`.

### Requirement: Серверная подсветка кода на чистом Go и автоматическое оглавление `h2`/`h3` в Markdown
When `control-plane` renders Markdown content on `/s/{slug}`, `/p/{id}`, or `/t/{id}`, it SHALL highlight fenced code blocks with known languages server-side in pure Go using CSS classes (`.chroma`) and a copy-code control, fall back safely to HTML-escaped code for unknown languages, escape all raw HTML in Markdown and code blocks fail-closed, wrap tables in a scrollable container (`.tg-table-wrap`), assign deterministic unique anchor `id` attributes to `<h2>`, `<h3>`, and `<h4>` headings (including OpenSpec `Scenario:` headings), populate the table of contents (`.tg-toc`) exclusively from `<h2>` and `<h3>` headings, and leave `<h1>` headings without `id` attributes and unaltered.

#### Scenario: Подсветка Go-кода, якоря на `<h4>` `Scenario:` без попадания в `.tg-toc` и сохранность `<h1>`
- **GIVEN** спецификация `/s/{slug}` с названием `"API Guide"`, отличающимся заголовком `# Overview`, разделами `## Architecture`, `### Auth Flow`, `#### Scenario: Token refresh`, блоком ````go` с кодом и raw-тегом `<script>alert(1)</script>`
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`
- **THEN** блок Go-кода рендерится с классами `.chroma` и кнопкой копирования, сырой `<script>alert(1)</script>` экранирован, `<h1>Overview</h1>` сохраняется без атрибута `id`, заголовок `<h4>` получает детерминированный `id="sec-scenario-token-refresh"`, а оглавление `.tg-toc` содержит якорные ссылки только на `Architecture` и `Auth Flow` и не включает `Scenario: Token refresh` или `Overview`.

### Requirement: Progressive Enhancement -- live SSE-баннер, клавиатурная навигация и палитра команд `<dialog>`
When an authenticated user opens a Go SSR page, `control-plane` SHALL load the progressive-enhancement scripts (`htmx` and `ui_enhance.js`) from versioned same-origin `/assets/<name>.<hash>.<ext>` routes within the existing CSP, connect to `GET /api/v1/events` using same-origin `sdd_session` cookies and `Recovery-Version: recovery.v1` starting from the SSR-provided `data-stream-epoch` and `data-stream-cursor` attributes, keep listening to the SSE stream without aborting after the first event, perform debounced soft list updates via `htmx.ajax` on `/inbox`, `/events`, `/tasks`, and `/proposals` (preserving scroll position, updating `.tg-topnav` `data-count` badges, and deferring auto-swap to the `#tg-sse-toast` banner while the user is editing a form or has a modal open), display a visual HTMX loading progress indicator (`#tg-htmx-bar`) during HTMX requests, and provide keyboard navigation (`j`/`k`, `Enter`, `/`, `g+i/t/p/s`, `Cmd/Ctrl+Enter`) and a native `<dialog id="tg-cmdk">` command palette (`Cmd/Ctrl+K`) while keeping all core reading, search, and form workflows fully functional when JavaScript is disabled.

#### Scenario: Авторизованные SSR-страницы подключают версионированные скрипты, контейнеры мягкого SSE-обновления и индикатор HTMX
- **GIVEN** авторизованный участник с валидной cookie `sdd_session` открывает `/inbox`, `/events`, `/tasks`, `/proposals` и `/p/{id}`
- **WHEN** сервер рендерит HTML этих страниц и отдает подключенный скрипт `/assets/ui_enhance.<hash>.js`
- **THEN** HTML каждой страницы подключает версионированные `/assets/htmx.<hash>.js` и `/assets/ui_enhance.<hash>.js` (сохраняя `htmx.config.allowEval=false`), содержит `<main>` с `data-stream-epoch` и `data-stream-cursor`, индикатор загрузки `#tg-htmx-bar`, `<dialog id="tg-cmdk">`, `#tg-sse-toast`, стабильные контейнеры списков (`#inbox-list-wrap`, `#events-list-wrap`, `#tasks-list-wrap`, `#proposals-list-wrap`) и стабильные ссылки счетчиков шапки (`#tg-nav-inbox`, `#tg-nav-proposals`), а `ui_enhance.js` использует `Recovery-Version: recovery.v1` и `htmx.ajax` без остановки SSE-потока после первого события и без сохранения токенов в `localStorage`/`sessionStorage`, при этом стандартные HTML-формы работают без JavaScript.

### Requirement: Отдельная чистая Go SSR-страница ленты событий `/events` с фильтрацией по ACL
When a user requests `GET /events`, `control-plane` SHALL enforce authentication before reading any events from storage (rendering `login.html` when unauthenticated), load the requested window newest-first via cursor pagination (`before_id` corresponding to `seq < before_id`, defaulting to the latest window), filter every loaded event through `canActorSeeEvent` so restricted events are never revealed on any page, render a pure-Go SSR editorial feed with category tabs (`all`, `mail`, `tasks`, `specs`, `system`), literal metadata search (`q`), explicit search-window depth labeling (scanned window and shown count) with accurate empty states, a standard GET `"Ранее"` pagination link (`before_id`) preserving `category` and `q`, deep links to related SSR pages (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`, `/tasks`), and a `"События"` link in `.tg-topnav`, preserving exact `Content-Security-Policy` and `Cache-Control: no-store`.

#### Scenario: Страница `/events` защищена до чтения БД, показывает глубину окна и пагинирует "Ранее" с соблюдением ACL
- **GIVEN** в журнале событий записано более одного окна/страницы событий, включая более старое командное событие `spec.updated` и более старое приватное `restricted`-событие `action_page.responded` для `admin-1` (недоступное `dev-2`)
- **WHEN** неавторизованный клиент, затем `admin-1` и `dev-2` открывают `GET /events?category=all&q=...` и переходят по GET-ссылке `"Ранее"` (`before_id=...`)
- **THEN** неавторизованный запрос получает только форму входа `id="login-form"` без событий, авторизованные страницы явно отображают подпись окна (`Поиск по недавним событиям`, сколько просмотрено и показано) и сохраняют `category` и `q` в ссылке `"Ранее"`, переход по `before_id` возвращает более ранние события с точным пустым состоянием при отсутствии совпадений, `admin-1` видит старое приватное событие, а `dev-2` не видит чужое `restricted`-событие ни на первой, ни на последующих страницах пагинации.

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

### Requirement: Единый UX списков `/tasks`, `/proposals` и `/specs` с фильтрами, поиском и локализацией статусов
When an authenticated user opens `GET /tasks`, `GET /proposals`, or `GET /specs`, `control-plane` SHALL render a unified pure-Go SSR filter toolbar (`.tg-filters-stack`, `.tg-toolbar`, `.tg-tabs`, `.tg-search-bar`) with HTMX partial updates (`hx-boost="true"`, `hx-get`) and full no-JS standard HTML `GET` form fallback, supporting status tab filtering (`?status=...`), case-insensitive literal substring search (`?q=...`) with query/filter preservation across tab switches and search resets, contextual empty states with a reset link, and localized Russian labels for all task, proposal, and spec statuses and proposal kinds, while enforcing authentication before database reads, preserving `Content-Security-Policy` and `Cache-Control: no-store`, keeping the `.tg-topnav` pending proposals counter unaffected by list filters, and preventing revoked material content from leaking into `/specs` search results.

#### Scenario: Фильтрация по статусу, поиск и локализация на `/tasks`
- **GIVEN** в `control-plane` созданы задачи со статусами `in_progress`, `in_review`, `done` и `archived` (с разными заголовками и ключами тикетов)
- **WHEN** авторизованный по `sdd_session` пользователь открывает `GET /tasks`, затем фильтрует `GET /tasks?status=in_review`, ищет `GET /tasks?status=done&q=...` и отправляет поиск без совпадений
- **THEN** страница `/tasks` отображает локализованные статусы (`"В работе"`, `"На ревью"`, `"Завершена"`, `"В архиве"`), содержит стандартную GET-форму поиска и HTMX-атрибуты `#tasks-region`/`#tasks-list-wrap`, фильтр `status` и поиск `q` корректно сужают выборку и сохраняются при переключении вкладок, а при пустом результате поиска отображается `"Ничего не найдено"` со ссылкой сброса.

#### Scenario: Фильтрация, поиск, локализация и неизменный счетчик шапки на `/proposals`
- **GIVEN** в `control-plane` есть предложения со статусами `pending` (тип `decision`), `approved` (тип `note`) и `rejected` (тип `spec_delta`)
- **WHEN** авторизованный пользователь открывает `GET /proposals`, затем `GET /proposals?status=rejected` и `GET /proposals?status=approved&q=...`
- **THEN** карточки отображают русские подписи статусов (`"Ожидает"`, `"Утверждено"`, `"Отклонено"`) и типов (`"Решение"`, `"Заметка"`, `"Дельта спецификации"`), статус `rejected` выделен `.tg-status-inline.danger` и `.tg-dot-danger`, фильтр и поиск работают через GET и HTMX, а счетчик `data-count="1"` на ссылке `/proposals` в `.tg-topnav` остается равным общему числу ожидающих предложений независимо от активного фильтра.

#### Scenario: Фильтрация, поиск и локализация статусов на `/specs` с сохранением MAINTAINERS
- **GIVEN** в `control-plane` зарегистрированы спецификации со статусами `approved` и `draft`, одна из которых привязана к отозванному (`revoked`) материалу с секретным словом в тексте, а также настроен мейнтейнер в `MAINTAINERS`
- **WHEN** авторизованный пользователь открывает `GET /specs`, фильтрует `GET /specs?status=draft` и ищет по слову из отозванного материала `GET /specs?q=<revoked_word>`
- **THEN** карточки отображают русские статусы (`"Утверждена"`, `"Черновик"`), вкладки и поиск фильтруют список спецификаций с сохранением секции `MAINTAINERS` и форм управления для администратора, а поиск по слову из отозванного материала не возвращает скрытую спецификацию и не раскрывает ее текст.

### Requirement: Исправление горячей клавиши `Ctrl+K` на нелатинской раскладке и индикации `L3` в `/inbox`
`control-plane` SHALL handle `Cmd/Ctrl+K` in embedded `ui_enhance.js` using both physical key code (`ev.code === "KeyK"`) and key value (`ev.key.toLowerCase() === "k"`) so the command palette `<dialog id="tg-cmdk">` toggles reliably on Russian and other non-Latin keyboard layouts, SHALL collect `/p/` action page links from `.tg-mail-item a[href^='/p/']` (including `/proposals` cards), SHALL define `.tg-status-inline.danger` in `styles.css`, and SHALL render open `L3` items in `inbox.html` with `gate-l3`, `.tg-status-inline.danger`, and `.tg-dot-danger` while rendering answered or closed `L3` items in `/inbox?scope=all` with `.tg-dot-ok` or a neutral dot instead of `.tg-dot-danger`.

#### Scenario: `Ctrl+K` работает на нелатинской раскладке и индексирует ссылки `/p/` карточек
- **GIVEN** авторизованный пользователь открыл любую Go SSR страницу (например `/inbox` или `/proposals`)
- **WHEN** браузер загружает встроенный скрипт `ui_enhance.js`
- **THEN** обработчик клавиатуры проверяет `ev.code === "KeyK"` для `Cmd/Ctrl+K` (обеспечивая срабатывание на русской раскладке), а функция `collectCmdkItems` индексирует ссылки `.tg-mail-item a[href^='/p/']` с заголовками карточек.

#### Scenario: Корректная цветовая индикация открытых и закрытых `L3`-элементов в `/inbox`
- **GIVEN** в `control-plane` существуют открытая `L3` ActionPage `P_open`, отвеченная `L3` ActionPage `P_ans` и закрытая `L3` ActionPage `P_closed`
- **WHEN** авторизованный пользователь открывает `GET /inbox?scope=all`
- **THEN** открытая `P_open` рендерится с классами `gate-l3`, `tg-status-inline danger` и `tg-dot-danger`, отвеченная `P_ans` рендерится с `tg-status-inline ok` и `tg-dot-ok` (без `tg-dot-danger` и без `gate-l3`), а закрытая `P_closed` рендерится с нейтральной точкой без `tg-dot-danger`, и в `styles.css` определено правило `.tg-status-inline.danger`.

### Requirement: Единая тема и доступность формы входа, общий helper панели активных агентов и отказ от inline-стилей
When `control-plane` renders the unauthenticated login page (`login.html`), it SHALL include `{{themeBootScript}}` in `<head>` (reading only the `sdd_theme` preference without storing auth tokens in `localStorage` or `sessionStorage`) and an accessible `<label for="token-input">` linked to `#token-input` while keeping the page strictly isolated from authenticated counters (including `#tg-nav-agents`), SSE attributes, and protected content; `control-plane` SHALL render active agent management on the dedicated `GET /agents` page rather than duplicating `.tg-agents-strip` in `/inbox` and `/tasks`; and `control-plane` SHALL emit zero inline `style="..."` attributes across `inbox.html`, `tasks.html`, `agents.html`, `proposals.html`, `specs.html`, `login.html`, and `hubUIFooterHTML`, using reusable CSS classes in `styles.css`.

#### Scenario: Страница входа применяет тему без FOUC и содержит доступный `label` без утечки данных
- **GIVEN** неавторизованный браузер без cookie `sdd_session`
- **WHEN** пользователь запрашивает `GET /s/{slug}`, `GET /tasks` или `GET /agents`
- **THEN** сервер отвечает `200 OK` с `Content-Security-Policy` и `Cache-Control: no-store`, HTML содержит `{{themeBootScript}}` (`sdd_theme`), `<label` с `for="token-input"` и форму `id="login-form"`, не содержит `localStorage.setItem`, `sessionStorage`, `data-stream-epoch`, `data-count=`, `data-agents-state=`, защищенных данных и inline-атрибутов `style="`.

#### Scenario: Отсутствие inline-стилей на `/inbox`, `/tasks`, `/agents`, `/proposals` и `/specs`
- **GIVEN** активный `agent_lease` в статусе `waiting_human` с открытой страницей `/p/{id}` и авторизованный владелец lease
- **WHEN** пользователь открывает `GET /inbox`, `GET /tasks`, `GET /agents`, `GET /proposals` и `GET /specs`
- **THEN** `/inbox` и `/tasks` не содержат `.tg-agents-strip`, `/agents` рендерит карточку агента с ACL-проверенной ссылкой `/p/{id}` и CSRF-формой `/leases/release` (`return_to=/agents`), а в отрендеренном HTML всех пяти страниц отсутствуют inline-атрибуты `style="`.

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

### Requirement: Версионированная раздача кэшируемых статических ассетов `/assets/<name>.<hash>.<ext>`
When a browser requests `GET` or `HEAD` for `/assets/<name>.<hash>.<ext>` matching an embedded UI asset (`styles.css`, `htmx.min.js`, `ui_enhance.js`) by its SHA-256 content hash, `control-plane` SHALL serve the asset directly from `embed.FS` without requiring `sdd_session` authentication (so unauthenticated login pages receive full styling), with `Cache-Control: public, max-age=31536000, immutable`, strong `ETag`, `X-Content-Type-Options: nosniff`, `304 Not Modified` on matching `If-None-Match`, and `404 Not Found` for unknown or mismatched asset filenames without reading from the host filesystem.

#### Scenario: Публичная выдача версионированных ассетов, ETag 304 и 404 для неверных путей
- **GIVEN** запущенный `control-plane` со встроенными `styles.css`, `htmx.min.js` и `ui_enhance.js`
- **WHEN** неавторизованный клиент без cookie `sdd_session` открывает защищенную страницу (получая `login.html`), извлекает URL таблицы стилей `/assets/styles.<hash>.css`, запрашивает его через `GET`, затем повторяет запрос с `If-None-Match: <ETag>`, а также запрашивает `/assets/styles.invalid.css`
- **THEN** `login.html` содержит `<link rel="stylesheet" href="/assets/styles.<hash>.css">` без инлайна `styles.css`, первый запрос ассета возвращает `200 OK` с `Content-Type: text/css; charset=utf-8`, `Cache-Control: public, max-age=31536000, immutable`, `ETag` и `X-Content-Type-Options: nosniff`, повторный запрос с `If-None-Match` возвращает `304 Not Modified`, а запрос `/assets/styles.invalid.css` возвращает `404 Not Found`.

### Requirement: Компактная мобильная навигация (`<640px`) и выход из браузерной сессии в меню профиля
When an authenticated browser user opens any Go SSR page with an active `sdd_session` cookie, `control-plane` SHALL render a compact responsive `.tg-topnav` stylesheet rule for viewports narrower than `640px` (keeping `.tg-topnav-links` in a single horizontally scrollable row and hiding keyboard shortcut badges `.tg-kbd`), and SHALL render a Logout button (`data-logout` with `data-csrf-token`) inside `#tg-prefs-popover` without adding a `<form>` element, invoking `DELETE /api/v1/auth/session` with `X-CSRF-Token` to revoke the session for any role including `viewer` while never rendering the Logout control on unauthenticated login pages.

#### Scenario: Выход из сессии через `#tg-prefs-popover` без `<form>` и сохранение инварианта отвеченной `/p/{id}`
- **GIVEN** аутентифицированные по `sdd_session` cookie пользователи (`member` и `viewer`) и уже отвеченная страница действия `/p/{id}`
- **WHEN** пользователи открывают `/inbox` и отвеченную `/p/{id}`, а затем выполняют выход через `DELETE /api/v1/auth/session` с CSRF-токеном из кнопки `data-logout`
- **THEN** `#tg-prefs-popover` содержит кнопку `data-logout` с валидным `data-csrf-token`, отвеченная `/p/{id}` по-прежнему не содержит ни одного элемента `<form>`, в `styles.css` под `@media (max-width: 640px)` задана однострочная горизонтальная прокрутка `.tg-topnav-links` и скрытие `.tg-kbd`, а вызов `DELETE /api/v1/auth/session` с этим `X-CSRF-Token` отзывает сессию и для `member`, и для `viewer` (после чего повторный `GET /inbox` рендерит `login.html` без `data-logout`).

### Requirement: Синхронизация фильтров `/inbox` через `hx-select-oob` и сохранение выборки через `/p/{id}`
When an authenticated user searches or filters `GET /inbox` and navigates to an `ActionPage` `/p/{id}`, `control-plane` SHALL synchronize the scope tabs (`#inbox-scope-tabs`), gate chips (`#inbox-gate-chips`), permanent clear-search container (`#inbox-clear-search`, rendered even when empty), active selection caption above the page heading (`#inbox-selection-kicker`), and task-filter bar (`#inbox-task-filter`) via `hx-select-oob` alongside `#inbox-list-wrap` without replacing the search `<input>` element, SHALL keep full no-JS GET form navigation working on the same SSR template, and SHALL propagate a `safeInboxReturnPath`-validated `return_to` query parameter into `/p/{id}` so the answered receipt renders a `"Вернуться к выборке"` link preserving `scope`, `gate`, `task_id`, and `q` while preserving immediate `303` redirect for L1 quick-respond forms from `/inbox`.

#### Scenario: Поиск в `/inbox` синхронизирует все элементы фильтра через `hx-select-oob` без потери поля ввода
- **GIVEN** авторизованный участник открывает `GET /inbox?scope=all&gate=L2&q=spec` и затем `GET /inbox?scope=mine`
- **WHEN** сервер рендерит SSR-шаблон `/inbox`
- **THEN** поисковая форма и `<input type="search" name="q">` содержат `hx-select-oob` с целями `#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-clear-search`, `#inbox-selection-kicker` и `#inbox-task-filter`, контейнер `#inbox-clear-search` присутствует в DOM даже при пустом `q`, сам `<input type="search">` находится вне целевых контейнеров подмены, ссылки вкладок и чипов содержат актуальный `q`, а стандартная GET-форма `<form class="tg-search-bar" method="GET" action="/inbox">` работает без JavaScript.

#### Scenario: Переход из отфильтрованного `/inbox` в `/p/{id}` и возврат из квитанции ответа с защитой от open redirect
- **GIVEN** открытая `ActionPage` `P1` уровня `L2`, видимая в `/inbox?scope=all&gate=L2&q=deploy`
- **WHEN** авторизованный участник переходит из `/inbox` на `/p/P1?return_to=...`, отправляет валидный ответ через форму `/p/P1` (`inbox_return_to`), а также отдельно открывает `/p/P1?return_to=//evil.com/phish`
- **THEN** ссылка на `P1` в `/inbox` содержит безопасный `return_to`, после ответа `POST /p/P1/respond` перенаправляет на квитанцию `/p/P1?return_to=...` со ссылкой `"Вернуться к выборке"` на `/inbox?scope=all&gate=L2&q=deploy` и без тегов `<form>`, небезопасный `return_to=//evil.com/phish` отбрасывается (`safeInboxReturnPath`), а 1-клик L1 ответ из `/inbox` с полем `return_to` по-прежнему возвращает `303 See Other` сразу в `/inbox`.

### Requirement: Сохранение ввода при исправимой ошибке на `/p/{id}`, явное состояние устаревшего SHA и кнопка на `/s/{slug}`
When a user submits an HTML form to `POST /p/{id}/respond` and hits a recoverable validation error (`422 Unprocessable Entity`), `control-plane` SHALL preserve the user's submitted `selected` option IDs, `confirm_l3`, `comment`, and annotation fields in the re-rendered form (except clearing any field explicitly rejected by the fail-closed secret/PII scanner so raw secrets or PII are never reflected), SHALL render the error message adjacent to the offending control with `aria-invalid="true"`, `aria-describedby`, and `autofocus`, SHALL display an explicit stale-snapshot state with the reloaded current page status on `409 Conflict` SHA mismatch, and SHALL label the decision-page CTA button in `/s/{slug}` as `"Открыть согласование"`.

#### Scenario: Исправимая ошибка на `/p/{id}` сохраняет ввод пользователя, а секреты fail-closed не отражаются в HTML
- **GIVEN** открытая `ActionPage` в режиме `multi` с включенными комментариями и замечаниями
- **WHEN** пользователь отправляет `POST /p/{id}/respond` без выбранных опций с текстом в `comment` и заполненным `annotation_file_path`, а затем отдельно отправляет запрос с секретным токеном в `comment`
- **THEN** первый запрос возвращает `422` с перерисованной формой, где сохранены введенный `comment` и поля замечаний, ошибка отображена рядом с блоком выбора с `aria-invalid="true"` и `autofocus`; второй запрос возвращает `422` без сохранения записи и без отражения сырого секрета в HTML, но с сохранением выбранных безопасных опций.

#### Scenario: Конфликт устаревшего SHA на `/p/{id}` показывает актуальный статус, а паспорт `/s/{slug}` называет кнопку честно
- **GIVEN** страница `/p/{id}` (открытая либо уже отвеченная/закрытая) и черновая спецификация `/s/{slug}`
- **WHEN** пользователь отправляет `POST /p/{id}/respond` с устаревшим `page_sha256` и открывает `GET /s/{slug}`
- **THEN** `POST /p/{id}/respond` возвращает `409 Conflict` с явным баннером устаревшего снимка и актуальным статусом страницы (без `<form>`, если страница уже отвечена или закрыта), а в паспорте `/s/{slug}` кнопка открытия согласования имеет текст `"Открыть согласование"` вместо `"Утвердить спецификацию (/p)"`.

### Requirement: Предсказуемый ответ и цитирование на `/t/{id}` и быстрая навигация к переписке
When an authenticated user views `GET /t/{id}`, `control-plane` SHALL render an anchor link `"К переписке (N)"` pointing to `#task-messages` near the thread header, SHALL provide `"Ответить"` as the primary action on non-system message cards (binding `parent_id`, displaying the original author and a safe plain-text excerpt above the composer, and auto-switching the recipient without injecting quote text) and `"Цитировать"` as a separate action that also inserts a Markdown quote, and SHALL ensure `"Отменить"` removes the parent binding and restores the auto-switched recipient (when not manually overridden) without erasing user-typed text, while keeping the recipient selector markup independent of Wave 1 capability-addressing controls.

#### Scenario: Раздельные кнопки "Ответить" и "Цитировать", безопасная отмена и якорь "К переписке (N)" на `/t/{id}`
- **GIVEN** задача с открытыми документами `ActionPage` и двумя несистемными сообщениями в переписке
- **WHEN** авторизованный пользователь с правом ответа открывает `GET /t/{id}`
- **THEN** рядом с заголовком треда присутствует якорная ссылка `"К переписке (2)"` на `#task-messages`, на каждой несистемной карточке рендерятся отдельная основная кнопка `"Ответить"` (с `data-reply-action="reply"`, `data-parent`, `data-author`, `data-excerpt`) и отдельная кнопка `"Цитировать"` (с `data-reply-action="quote"`, `data-quote`), а встроенный скрипт при `"Отменить"` очищает `parent_id` и восстанавливает автоматически переключенного адресата, не изменяя содержимое `#reply-body`.

### Requirement: Мобильный порядок чтения на `/s/{slug}` и чистка избыточных суффиксов маршрутов
When `control-plane` renders `GET /s/{slug}`, it SHALL present the document title and header (`class="tg-spec-head"`) first on narrow screens (`@media (max-width: 1039px)`), followed by a collapsed-by-default native `<details class="tg-toc-mobile">` `"Оглавление"` (`order: 2`), the spec passport in `.tg-aside` (`order: 3`), and the document body wrapper (`class="tg-spec-body-wrap"`, `order: 4`) inside `.tg-split[data-spec-layout]` while serving these CSS rules via the versioned external stylesheet `<link rel="stylesheet" href="/assets/styles.<hash>.css">` and preserving the 2-column `.tg-split` layout on desktop (`>= 1040px`), and across `/inbox`, `/tasks`, `/proposals`, `/p/{id}`, `/t/{id}`, and `/events` it SHALL omit redundant technical route suffixes `(/p)`, `(/t)`, `(/r)` from card/link labels where the destination is already clear while preserving all actual route `href` targets and required test hooks.

#### Scenario: Мобильная разметка `/s/{slug}` выводит заголовок перед свернутым оглавлением и паспортом через внешний CSS, а карточки не содержат лишних суффиксов
- **GIVEN** спецификация `/s/{slug}` с заголовками `# Overview`, `## Architecture`, `### Auth Flow` и `#### Scenario: Token refresh`, открытая задача в `/tasks` с ожидающим согласованием и активная очередь `/inbox`
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, запрашивает подключенный внешний стиль `/assets/styles.<hash>.css`, а также открывает `GET /inbox` и `GET /tasks`
- **THEN** HTML-ответ `/s/{slug}` сохраняет `.tg-split` (`data-spec-layout="true"`), `.tg-aside`, `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, свернутый `<details class="tg-toc-mobile">` `"Оглавление"` без атрибута `open`, кнопку `"Открыть согласование"`, якорь `<h4 id="sec-scenario-token-refresh">` (без включения `h4` и `h1` в `.tg-toc`) и ссылку на версионированный внешний CSS; внешний CSS-ответ содержит `@media (max-width: 1039px)` с правилами мобильного порядка `.tg-spec-head` (`order: 1`) -> `.tg-toc-mobile` (`order: 2`) -> `.tg-split[data-spec-layout] > .tg-aside` (`order: 3`) -> `.tg-spec-body-wrap` (`order: 4`); а карточки `/inbox` и `/tasks` сохраняют рабочие ссылки на `/p/{id}`, `/t/{id}`, `/r/{id}` без избыточных суффиксов `(/p)` и `(/t)` в тексте ссылок.

### Requirement: Каноническая сериализация JSON без HTML-экранирования в `HashReviewAnnotations`
When `store.HashReviewAnnotations` computes the canonical SHA-256 digest of normalized `ReviewAnnotation` entries for `sdd-harness/chat-confirmation/v2` Ed25519 signature verification, the system SHALL serialize JSON with HTML escaping disabled (`SetEscapeHTML(false)`) and without a trailing newline so that characters `<`, `>`, and `&` match browser `JSON.stringify` byte-for-byte.

#### Scenario: Подпись v2 с символами `<`, `>`, `&` в замечаниях проходит проверку
- **GIVEN** администратор-принимающий подписывает решение на `/r/{id}` с массивом `annotations[]`, где `comment` содержит `a -> b && x < 10` и `requirement_ref` содержит `R1&R2`, а SHA-256 вычислен от неэкранированного JSON (эквивалентно браузерному `JSON.stringify`)
- **WHEN** клиент отправляет `POST /api/v1/tasks/{id}/workflow/decision/confirm` с этой Ed25519-подписью `v2`
- **THEN** `store.HashReviewAnnotations` вычисляет идентичный SHA-256, `ed25519.Verify` принимает подпись, решение записывается с сохраненными `annotations[]`, а повторный запрос с тем же набором замечаний возвращает идемпотентную квитанцию

#### Scenario: Обратная совместимость для пустого списка и замечаний без `<`, `>`, `&`
- **GIVEN** список замечаний пуст (`nil` или `[]`) либо содержит только строки без `<`, `>`, `&`
- **WHEN** вызывается `store.HashReviewAnnotations`
- **THEN** возвращается `sha256("[]")` для пустого списка и побайтово прежний SHA-256 для обычных замечаний

### Requirement: Фильтрация L0-заметок во вкладке «Вся почта» (`/inbox?scope=all&gate=L0`) и при поиске `q`
When an authenticated user requests `GET /inbox?scope=all&gate=L0` or `GET /api/v1/inbox?scope=all&gate=L0` (with or without search query `q`), `control-plane` SHALL select each ACL-visible thread containing at least one `status_note` or `decision_note` message, anchor the inbox item to the newest matching L0 message even when newer non-L0 messages exist in the same thread, and preserve strict `team` vs `restricted` audience ACL.

#### Scenario: Тред со status_note и более поздним вопросом отображается в `/inbox?scope=all&gate=L0`
- **GIVEN** в задаче `T1` сначала опубликована командная заметка `status_note` (`L0`), а затем более позднее сообщение `question` (`L1`), и в задаче `T2` есть приватная `restricted` заметка `status_note`, недоступная `dev-2`
- **WHEN** `dev-1` и `dev-2` запрашивают `GET /api/v1/inbox?scope=all&gate=L0` и `GET /inbox?scope=all&gate=L0`
- **THEN** `dev-1` и `dev-2` видят тред `T1` с якорем на `status_note` и `gate_level=L0`, а `dev-2` не видит приватную заметку задачи `T2`.

#### Scenario: Поиск `q` с фильтром `gate=L0` сопоставляет только L0-сообщения
- **GIVEN** в задаче `T1` есть `status_note` с текстом `"проверки пройдены"` и более поздняя реплика `reply` с текстом `"проверки пройдены повторно"`
- **WHEN** участник запрашивает `GET /api/v1/inbox?scope=all&gate=L0&q=проверки`
- **THEN** выдача возвращает тред `T1` с якорем на `status_note` (`gate_level=L0`), не теряя его из-за совпадения в `reply`.

### Requirement: Компактное inline-управление мейнтейнерами возможностей на `/specs`
When an authenticated user opens `GET /specs`, `control-plane` SHALL display the assigned maintainer badge on each specification card when present, SHALL render a compact list of all known capabilities (union of registered specification slugs and `capability_maintainers` entries) showing each capability's current maintainer, and for `admin` users SHALL render inline per-capability `<select>` + save/remove forms (with CSRF protection) plus a compact single-row custom capability form with a `<datalist>` of existing capabilities, while hiding all mutation forms from non-admin users.

#### Scenario: Администратор видит компактную матрицу capabilities с предвыбранными мейнтейнерами и datalist
- **GIVEN** спецификация со slug `action-pages` (назначен мейнтейнер `dev-1`) и спецификация `tui-cli` (без мейнтейнера), а пользователь авторизован с ролью `admin`
- **WHEN** администратор открывает `GET /specs`
- **THEN** карточка `action-pages` отображает бейдж мейнтейнера, секция `MAINTAINERS` содержит строки для обеих capabilities с inline-формами `POST /specs/maintainers` (с предвыбранным `dev-1` для `action-pages`), кнопкой снятия для назначенной capability и компактной формой добавления с `<datalist id="maint-capabilities-list">`.

#### Scenario: Не-администратор видит текущих мейнтейнеров в режиме только чтения
- **GIVEN** пользователь с ролью `member` или `viewer` открывает `GET /specs`
- **WHEN** страница рендерится
- **THEN** пользователь видит бейджи и список текущих мейнтейнеров, но страница не содержит форм `POST /specs/maintainers` и `POST /specs/maintainers/delete`.

### Requirement: Отображение кэшированных L0/L1 обзоров и связанных решений в Web UI
When an authenticated user opens `GET /specs`, `GET /s/{slug}`, or `GET /t/{task_id}`, `control-plane` SHALL render cached `abstract_l0` on `/specs` without N+1 material queries, SHALL render a collapsible `<details>` L0/L1 overview and related decisions section on `/s/{slug}`, and SHALL render a collapsible `<details>` task context (L0/L1) block on `/t/{task_id}` in pure Go `html/template` with escaped Markdown and intact ACL checks.

#### Scenario: Карточки /specs без N+1 и блоки L0/L1 на /s/{slug} и /t/{task_id}
- **GIVEN** спецификация с кэшированными `abstract_l0`/`overview_l1`, связанным командным решением и задачей с закрепленными материалами
- **WHEN** авторизованный пользователь открывает `GET /specs`, `GET /s/{slug}` и `GET /t/{task_id}`
- **THEN** `/specs` отображает L0-описание, `/s/{slug}` отображает сворачиваемый блок L0/L1 и секцию связанных решений, `/t/{task_id}` отображает сворачиваемый блок «Контекст задачи (L0/L1)» с SHA-256, а неавторизованный доступ по-прежнему блокируется формой входа.

### Requirement: Автозакрытие устаревших страниц `spec_approve` и понятный UX при устаревании ревизии спецификации
When a Git sync updates a baseline OpenSpec specification to a newer revision or SHA-256, the system SHALL automatically close any open `spec_approve` action pages bound to an older revision or SHA-256 of that specification slug; and when an operator views or submits an HTML response on an open or closed `spec_approve` page whose bound revision or SHA-256 no longer matches the latest specification, the system SHALL display a clear Russian notice with a direct link to `/s/{slug}` while preserving HTTP `409 Conflict` (`spec revision or sha256 mismatch`) for JSON API callers.

#### Scenario: Git sync автоматически закрывает устаревшую открытую страницу `spec_approve`
- **GIVEN** существует открытая страница `ActionPageKindSpecApprove` для спецификации `action-pages` на `rev 1`
- **WHEN** `gitsource.Sync` синхронизирует коммит с обновленным `openspec/specs/action-pages/spec.md` (`rev 2`, новый SHA-256)
- **THEN** старая страница `spec_approve` (`rev 1`) автоматически переводится в статус `closed` с причиной, содержащей `rev 2`, и перестает отображаться как открытая во Входящих

#### Scenario: Устаревшая страница `spec_approve` показывает русскоязычное предупреждение и ссылку на `/s/{slug}` при просмотре и отправке формы
- **GIVEN** открытая страница `ActionPageKindSpecApprove` привязана к `rev 1`, но в хранилище уже сохранена `rev 2` той же спецификации
- **WHEN** администратор открывает `GET /p/{id}` или отправляет HTML-форму `POST /p/{id}/respond` с выбором `approve`
- **THEN** HTML-страница показывает понятное русскоязычное сообщение об устаревании ревизии (без сырого `spec revision or sha256 mismatch`) и прямую ссылку на `/s/{slug}`, а при JSON-запросе (`Accept: application/json`) возвращается `409 Conflict` с `"spec revision or sha256 mismatch"`

### Requirement: Модульная организация SSR-обработчиков страниц в `internal/api` без изменения поведения
`control-plane` SHALL organize pure-Go SSR page handlers in `internal/api` into dedicated per-page source modules (`inbox_page.go` for route registration and `/inbox`, `thread_page.go` for `/t/{task_id}` and `/t/{task_id}/reply`, `tasks_page.go` for `/tasks`, and `specs_page.go` for `/specs`, `/specs/maintainers*`, and `/s/{slug}`) while preserving identical route registration, authentication-before-store-lookup enforcement, audience ACL, CSRF protection, Markdown sanitization, and SSE behavior across all endpoints.

#### Scenario: Разделение обработчиков по файлам сохраняет полную работоспособность `/inbox`, `/t/{id}`, `/tasks`, `/specs` и `/s/{slug}`
- **GIVEN** `control-plane` собран с модульной структурой `internal/api/{inbox_page,thread_page,tasks_page,specs_page}.go` в едином пакете `api`
- **WHEN** выполняются автоматизированные запросы к `GET /`, `GET /inbox`, `GET /t/{task_id}`, `POST /t/{task_id}/reply`, `GET /tasks`, `GET /specs`, `POST /specs/maintainers`, `POST /specs/maintainers/delete` и `GET /s/{slug}` (включая сценарии неавторизованного доступа, ACL `restricted`, CSRF-проверки и `stripDuplicateLeadingH1`)
- **THEN** все маршруты регистрируются через `registerInboxAndThreadHTMLRoutes` и возвращают ожидаемые HTTP-статусы, HTML-разметку, проверки ACL/CSRF и редиректы без регрессий.

### Requirement: Серверный эндпоинт глобального поиска `GET /api/v1/ui/search` с соблюдением ACL и приоритетным `next_inbox_item`
When an authenticated user requests `GET /api/v1/ui/search` (via `sdd_session` cookie, Bearer token, or `X-Workspace-Token`), `control-plane` SHALL enforce authentication strictly before querying storage, set `Cache-Control: no-store`, enforce audience ACL (`team` vs `restricted`) inside the store query layer for `action_pages` and `buildUnifiedInbox`, exclude `revoked` or non-`confirmed`/`team` materials when matching `specs`, return compact grouped matches (`pages`, `tasks`, `specs`, `proposals`) with relative SSR links (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`) without dumping raw Markdown bodies, and include the highest-priority ACL-visible `next_inbox_item` (`L3 -> L2 -> L1`) from the viewer's `mine` inbox.

#### Scenario: Глобальный поиск по cookie `sdd_session` возвращает сгруппированные результаты и не раскрывает `restricted` и `revoked` данные
- **GIVEN** в `control-plane` созданы: командная задача `T1` (`SDD-101`, `"Поиск в палитре"`), открытая командная страница `P_team` (`"Палитра: подтвердить макет"`), открытая `restricted`-страница `P_restr` (`"Секретный токен палитры"`, адресована `admin-1` и недоступна `dev-2`), утвержденная спецификация `S1` (`slug: "cmdk-search"`) с активным материалом, спецификация `S_revoked` со ссылкой на отозванный (`revoked`) материал со словом `"палитра"`, и предложение `PR1` (`"Решение по палитре"`)
- **WHEN** неавторизованный клиент, затем `admin-1` и `dev-2` (с валидной cookie `sdd_session`) вызывают `GET /api/v1/ui/search?q=палитр`
- **THEN** неавторизованный запрос отклоняется с `401 Unauthorized` без обращения к данным, ответы `admin-1` и `dev-2` возвращают `200 OK` с заголовком `Cache-Control: no-store` и сгруппированными категориями (`pages`, `tasks`, `specs`, `proposals`), `admin-1` видит `P_team` и `P_restr`, `dev-2` видит `P_team`, `T1`, `PR1`, но НЕ видит чужую `restricted`-страницу `P_restr`, и ни один участник не получает совпадение по отозванному материалу `S_revoked`.

#### Scenario: Приоритетный `next_inbox_item` учитывает гейты `L3 -> L2 -> L1` и audience ACL
- **GIVEN** в `control-plane` открыты командная `L1`-страница `P_l1` (создана позже) и `restricted` `L3`-страница `P_l3_restr`, адресованная только `admin-1` (недоступная `dev-2`)
- **WHEN** `admin-1` и `dev-2` вызывают `GET /api/v1/ui/search` (с пустым `q`)
- **THEN** `admin-1` получает `next_inbox_item` со ссылкой `/p/<P_l3_restr>` (приоритет `L3`), а `dev-2` получает `next_inbox_item` со ссылкой `/p/<P_l1>` без раскрытия существования `P_l3_restr`, при этом `groups` в обоих ответах пуст.

### Requirement: Глобальный поиск, маршрут `/team` (`g m`), группировка категорий и быстрые команды в `<dialog id="tg-cmdk">`
When an authenticated user opens `<dialog id="tg-cmdk">` on any Go SSR page, `control-plane` SHALL include `/team` (`"Команда"`, shortcut `g m`) in the palette navigation and keyboard handler (and document `m` in `.tg-cmdk-foot`), SHALL provide quick commands for switching theme (`Авто`, `Светлая`, `Темная`) and jumping to the next open inbox request (`next_inbox_item` with fallback to `/inbox`), SHALL execute debounced same-origin `GET /api/v1/ui/search` requests while typing and cancel superseded or closed-dialog requests via `AbortController`, SHALL render results grouped by category (`.tg-cmdk-group`) strictly via safe DOM APIs (`createElement` and `textContent` without `innerHTML`, validating relative `href` paths) with keyboard navigation (`ArrowDown`/`ArrowUp`/`Enter`) across both links (`a.tg-cmdk-item`) and action buttons (`button.tg-cmdk-item`), and SHALL preserve full no-JS SSR functionality and existing `Content-Security-Policy` without storing auth tokens in `localStorage` or `sessionStorage`.

#### Scenario: Палитра `Cmd+K` поддерживает `/team` (`g m`), быстрые команды, дебаунс с `AbortController` и безопасный рендеринг без `innerHTML`
- **GIVEN** авторизованный пользователь открыл любую Go SSR страницу (например `/inbox`, `/tasks` или `/specs`)
- **WHEN** сервер рендерит HTML и отдает встроенные ассеты `ui_enhance.js` и `styles.css`
- **THEN** подвал `.tg-cmdk-foot` содержит подсказку `g i/t/p/s/e/m`, `ui_enhance.js` содержит маршрут `/team` и обработчик `g m`, быстрые команды переключения темы (`applyTheme`) и перехода к следующему открытому запросу во входящих, дебаунс-вызов `/api/v1/ui/search` с `AbortController`, группировку по категориям `.tg-cmdk-group`, поддержку `button.tg-cmdk-item` в клавиатурной навигации и НЕ использует `innerHTML` в коде палитры, а `styles.css` определяет стили для `.tg-cmdk-group`, `button.tg-cmdk-item` и `.tg-cmdk-status`.

### Requirement: Индикатор пайплайна задачи и живой бейдж активного агента в шапке `/t/{id}`
When an authenticated user opens `GET /t/{task_id}`, `control-plane` SHALL render inside `#task-status-header` in the page header a compact 4-step lifecycle/SDD pipeline (`Спецификация`, `Реализация`, `Ревью`, `Завершена`) derived deterministically from `task.Status`, pending workflow state (`workflow.Pending`), and the active lease's `SDDPhase` when present, and when one or more unexpired `agent_leases` are bound to `task_id`, it SHALL also render a live active agent strip (`#task-active-agent`) displaying the resolved actor name, executor badge, localized state, localized Russian SDD phase, logical `worktree_key`/branch, `task_progress`, HTML-escaped `activity_summary`, relative heartbeat time with exact UTC timestamp in `title="..."`, conflict summary when present, and a direct `/p/{id}` link ONLY when the viewer passes audience ACL for that open page.

#### Scenario: Шапка `/t/{id}` отображает пайплайн SDD и живой бейдж активного агента с экранированием
- **GIVEN** задача `T1` в статусе `in_progress` с активным unexpired lease `dev-1` (`agy`, `phase=implement`, `state=working`, `worktree_key="feat/task-ws"`, `task_progress="2/5"`, `activity_summary="edit <script>alert(1)</script> thread.html"`)
- **WHEN** авторизованный участник `dev-1` открывает `GET /t/T1` с валидной cookie-сессией `sdd_session`
- **THEN** `#task-status-header` содержит 4-шаговый пайплайн `<ol class="tg-pipeline">` со статусом `is-done` на `Спецификация`, `is-current` и `aria-current="step"` на `Реализация`, и `is-upcoming` на `Ревью` и `Завершена`, а блок `#task-active-agent` отображает имя участника, `Агент · agy`, локализованную фазу `Реализация`, `feat/task-ws`, прогресс `2/5`, относительное время heartbeat с точным UTC в `title="..."` и экранированный `activity_summary` без сырого `<script>`.

#### Scenario: Строгая ACL-фильтрация ссылки `/p/{id}` в бейдже активного агента на `/t/{id}`
- **GIVEN** задача `T1` с активным lease `dev-1` (`state=waiting_human`, `waiting_page_id=P_restr`), где `P_restr` -- открытая `restricted`-страница, видимая `dev-1` и `admin-1`, но недоступная `dev-2`
- **WHEN** `dev-1` и `dev-2` открывают `GET /t/T1`
- **THEN** `dev-1` видит в `#task-active-agent` прямую ссылку на `/p/P_restr`, а `dev-2` видит статус активного агента без ссылки на скрытую страницу `/p/P_restr` и без утечки ее заголовка или содержимого.

### Requirement: Фильтр ленты задачи `/t/{id}` через query-параметр `view` с HTMX boost, no-JS fallback и сохранением ACL
When an authenticated user requests `GET /t/{task_id}` with an optional query parameter `view` (`all`, `docs`, `messages`, defaulting to `all` for empty or unrecognized values), `control-plane` SHALL render filter tabs (`#task-view-tabs`: `"Все"`, `"Документы и решения"`, `"Переписка"`) with ACL-filtered item counts inside `#task-live-region` configured with `hx-boost="true"`, `hx-target="#task-live-region"`, `hx-select="#task-live-region"`, `hx-swap="outerHTML"`, and `hx-push-url="true"` alongside standard `<a href>` links for full no-JS GET fallback, SHALL show only the matching ACL-visible sections (`docs` displays pending review banner, `#task-handoffs`, `#task-docs`, and `decision_note` records or a clear empty state with a link to `view=all`; `messages` displays `#task-messages` only; `all` displays all sections), and SHALL keep `#reply-box` strictly outside `#task-live-region`.

#### Scenario: Переключение вкладок `view=docs` и `view=messages` работает через HTMX и обычный GET без перерисовки `#reply-box`
- **GIVEN** задача `T1` с одной командной страницей `ActionPage`, одной передачей `handoff`, двумя сообщениями в переписке (включая одно `decision_note` и одно обычное `question`) и авторизованный участник с правом ответа
- **WHEN** участник запрашивает `GET /t/T1`, `GET /t/T1?view=docs`, `GET /t/T1?view=messages` и `GET /t/T1?view=unknown`
- **THEN** `#task-view-tabs` содержит ссылки с `hx-target="#task-live-region"` и `hx-select="#task-live-region"`, `view=docs` рендерит `#task-handoffs`, `#task-docs` и `decision_note` без обычной переписки `question`, `view=messages` рендерит `#task-messages` без `#task-docs` и `#task-handoffs`, `view=unknown` откатывается к `view=all`, а секция `#reply-box` во всех режимах располагается вне `#task-live-region`.

#### Scenario: Фильтр `view` и счетчики вкладок не раскрывают `restricted`-записи чужому участнику
- **GIVEN** задача `T1` содержит 1 командный документ, 1 `restricted`-документ (только для `dev-1`) и 1 `restricted`-сообщение (только для `dev-1`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /t/T1?view=docs` и `GET /t/T1?view=messages`
- **THEN** для `dev-2` счетчики вкладок и отрендеренное содержимое учитывают только командный документ и не раскрывают существование или количество чужих `restricted`-документов и сообщений.

### Requirement: Живое SSE soft-refresh обновление `/t/{id}` (`#task-live-region` и `#task-status-header`) без перерисовки `#reply-box`
When a browser views `GET /t/{task_id}` and receives a relevant `recovery.v1` SSE event for that task (`task_message.posted`, `action_page.responded`, `action_page.closed`, `workflow.decision_recorded`, `task.updated`, `task_handoff_updated`, or `agent_lease.updated`), `ui_enhance.js` SHALL trigger a debounced HTMX soft-refresh targeting `#task-live-region` (preserving the current `view` query parameter and scroll position) and synchronize `#task-status-header` from the refreshed HTML response without replacing `#reply-box`, SHALL allow auto soft-refresh even while the user's focus is inside `#reply-box` (blocking auto-refresh only when an editable element is inside the swap target itself), SHALL NOT reset user-typed text, `parent_id`, recipient selection, or focus inside `#reply-box`, and SHALL NOT emit noisy global toast banners for background `agent_lease.updated` events on unrelated pages.

#### Scenario: SSE soft-refresh на `/t/{id}` обновляет `#task-live-region` и `#task-status-header`, сохраняя ввод и фокус в `#reply-box`
- **GIVEN** авторизованный участник открыл `GET /t/T1?view=all` и подключил версионированный скрипт `/assets/ui_enhance.<hash>.js`
- **WHEN** проверяется HTML-разметка `/t/T1` и код встроенного ассета `ui_enhance.js`
- **THEN** на странице `/t/T1` присутствуют `#task-status-header`, `#task-live-region` (с `data-task-id="T1"`) и `#reply-box` вне `#task-live-region`, а `ui_enhance.js` сопоставляет динамический маршрут `/t/` с целью `#task-live-region`, проверяет `!targetEl.contains(active)` в `canAutoSoftRefresh` (позволяя обновление при фокусе в `#reply-box`), синхронизирует `#task-status-header` из ответа soft-refresh, не переинициализирует `#reply-box` при swap `#task-live-region` и обрабатывает `agent_lease.updated`, `task_handoff_updated` и `action_page.closed` текущей задачи в silent-режиме без спама тостами на других страницах.

### Requirement: Контекстные кнопки `+ Замечание` (Click-to-Annotate) по тексту на `/p/{id}` и `/review/{id}` с контролем прав
When `control-plane` renders an open `/p/{id}` page where `CanRespond=true` and `AllowComment=true`, or a `/review/{id}` (`/r/{id}`) page where `CanSign=true`, it SHALL mark the main content container with `data-annotatable="true"`, expose requirement keys (`data-ann-req`) and stable section heading IDs (`h2[id]`, `h3[id]`), extract optional safe relative file paths from fenced code block info-strings into `data-file-path` on `.tg-codeblock` (enforcing `store.NormalizeReviewAnnotations` path-safety constraints), and progressively inject `+ Замечание` (`[data-ann-trigger]`) buttons via `ui_enhance.js` next to requirements (`.tg-req-item`), section headings (`h2[id]`/`h3[id]` outside decision/sign/sources sections), and code blocks (`.tg-codeblock`) without rendering non-functional JS buttons in static HTML and without enabling `data-annotatable` on read-only, closed, answered, or `AllowComment=false` pages.

#### Scenario: Разметка и прогрессивные кнопки `+ Замечание` доступны только при наличии прав на ответ/подпись
- **GIVEN** открытая страница действия `/p/{id}` (`AllowComment=true`), закрытая или отвеченная страница `/p/{id}`, страница с `AllowComment=false`, а также страница согласования `/review/{id}?snapshot=<sha>` (`/r/{id}?snapshot=<sha>`) для назначенного администратора (`CanSign=true`) и для участника без права подписи (`CanSign=false`)
- **WHEN** пользователи открывают эти страницы с валидной cookie-сессией `sdd_session`
- **THEN** `data-annotatable="true"` присутствует на открытой `/p/{id}` для пользователя с `CanRespond=true` и `AllowComment=true` и на `/review/{id}` (`/r/{id}`) при `CanSign=true`, отсутствует для `viewer`, нецелевого адресата, при `AllowComment=false`, на закрытой/отвеченной `/p/{id}` и при `CanSign=false`; элементы требований на `/review/{id}` содержат `data-ann-req="<Key>"`, а `ui_enhance.js` содержит идемпотентную инициализацию `initInlineAnnotations` (с реинициализацией на `htmx:afterSwap`) и создает кнопки `[data-ann-trigger]` через DOM API без `innerHTML`.

#### Scenario: Безопасное извлечение `data-file-path` из заголовка блока кода в Markdown
- **GIVEN** Markdown-содержимое страницы `/p/{id}` содержит fenced code block с валидным относительным путем (`go title=internal/api/action_pages.go`) и fenced code block с небезопасным путем (`go title=../../etc/passwd` или `go file=/etc/passwd`)
- **WHEN** `control-plane` рендерит страницу через `RenderEditorialMarkdown`
- **THEN** первый `.tg-codeblock` содержит атрибут `data-file-path="internal/api/action_pages.go"` и отображает путь в `.tg-codehead`, а второй `.tg-codeblock` не получает атрибут `data-file-path` и не нарушает правила `store.NormalizeReviewAnnotations`.

### Requirement: Автоподстановка контекста в `data-ann-rows`, живой счетчик и быстрый переход/удаление замечаний с сохранением канонического SHA-256 и fail-closed защиты
When a user activates a `+ Замечание` (`[data-ann-trigger]`) control on an annotatable `/p/{id}` or `/review/{id}` (`/r/{id}`) page, `ui_enhance.js` SHALL expand `.tg-ann-box`, reuse an empty `.tg-ann-row` or append a new row within `data-ann-max="50"`, pre-fill `requirement_ref` (truncated to at most 64 runes, such as `R1` or section heading text) and/or safe `file_path` (at most 240 runes), focus `[data-ann-field="comment"]`, maintain a live count of non-empty annotations in `[data-ann-count]` inside `<summary>` and target badges `[data-ann-target-count]`, and provide quick jump between the annotated fragment and its row (`[data-ann-jump]`) plus row removal (`[data-ann-remove]`), while preserving no-JS form submission on `/p/{id}`, fail-closed secrets/PII scanning, and canonical SHA-256 `annotations[]` signing (`sdd-harness/chat-confirmation/v2`) on `/review/{id}` (`/r/{id}`).

#### Scenario: Клик по `+ Замечание`, живой счетчик, быстрый переход и удаление до отправки
- **GIVEN** открытая аннотируемая страница `/p/{id}` или `/review/{id}?snapshot=<sha>` с контейнером `.tg-ann-box [data-ann-rows]` и бейджем `[data-ann-count]` в `<summary>`
- **WHEN** ревьюер нажимает `+ Замечание` у требования `R1`, заголовка секции `h2[id]` или блока кода `.tg-codeblock[data-file-path="internal/api/server.go"]`, вводит текст замечания, а затем использует переход к фрагменту или удаление строки
- **THEN** `<summary>` содержит элемент `[data-ann-count]`, логика `ui_enhance.js` раскрывает `.tg-ann-box`, автоподставляет `requirement_ref` (<= 64 рун) и/или `file_path` (<= 240 рун), переводит фокус в `[data-ann-field="comment"]`, обновляет счетчик `[data-ann-count]` и бейдж цели при вводе/добавлении/удалении строк и поддерживает быстрый переход между фрагментом и строкой замечания до отправки формы.

#### Scenario: Сохранение безскриптовой отправки, fail-closed сканирования и канонического SHA-256 `annotations[]`
- **GIVEN** открытая страница `/p/{id}` (`AllowComment=true`) и ожидающее согласование `/review/{id}?snapshot=<sha>` (`CanSign=true`)
- **WHEN** пользователь отправляет форму `POST /p/{id}/respond` без JavaScript с заполненной базовой строкой замечания, затем пытается отправить замечание с секретом/PII, а на `/review/{id}` подписывает решение с несколькими замечаниями через `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- **THEN** безскриптовая отправка `/p/{id}/respond` сохраняет замечание и перенаправляет `303 See Other`, замечание с секретом/PII блокируется fail-closed с `422 Unprocessable Entity` без отражения секрета в HTML, а `/review/{id}` формирует подпись `sdd-harness/chat-confirmation/v2` по каноническому `SHA-256(JSON.stringify(payload.annotations))` без искажения формата `annotations[]`.

### Requirement: Закрепленная панель действий (Sticky Action Dock) на `/p/{id}`, `/r/{id}` и `/review/{id}`
When an authenticated user opens `GET /p/{id}`, `GET /r/{id}`, or `GET /review/{id}`, `control-plane` SHALL render a pure-Go SSR sticky action dock (`.tg-action-dock`) within the page without external runtimes or weakening `Content-Security-Policy` (`actionPageCSP`) and `Cache-Control: no-store`, displaying the current decision status (and gate level badge on `/p/{id}` when set), a structured annotations counter (`data-dock-ann-count`) reflecting recorded annotations on terminal receipts or live non-empty `.tg-ann-row` entries during editing, and a direct anchor action to `#decision-section` on open `/p/{id}` or `#sign-section` on signable `/r/{id}` and `/review/{id}` so the reviewer can jump to the choice or signature controls without scrolling through a long document.

#### Scenario: Закрепленная панель действий на открытых `/p/{id}` и `/r/{id}` (и `/review/{id}`)
- **GIVEN** открытая страница действия `/p/{id}` с длинным описанием и уровнем `L2`, а также командная задача с ожидающим согласованием `/r/{task_id}?snapshot=<sha>` (и алиасом `/review/{task_id}?snapshot=<sha>`), доступные авторизованному по cookie `sdd_session` пользователю
- **WHEN** пользователь открывает `GET /p/{id}`, `GET /r/{task_id}?snapshot=<sha>` и `GET /review/{task_id}?snapshot=<sha>`
- **THEN** сервер отвечает `200 OK` с `Cache-Control: no-store` и строгим `Content-Security-Policy`, HTML каждой страницы содержит `.tg-action-dock` с текущим статусом, счетчиком замечаний `data-dock-ann-count` и якорной ссылкой на `#decision-section` (для `/p/{id}`) или `#sign-section` (для `/r/{task_id}` и `/review/{task_id}`), а на квитанции с записанными замечаниями счетчик отображает их фактическое число.

### Requirement: Очередь решений "Следующий запрос (N) ->" и "Пропустить" на `/p/{id}`, `/r/{id}` и `/review/{id}` с соблюдением ACL
When an authenticated non-viewer user opens `GET /p/{id}`, `GET /r/{id}`, or `GET /review/{id}`, `control-plane` SHALL compute the remaining open actionable items in the user's `mine` queue (open `action_page` items the actor is permitted to answer and pending `review` items, excluding the current item) strictly enforcing `team` and `restricted` audience ACL before computing both the next URL and remaining count `N`, SHALL preserve a validated `return_to` path across `/p/{id}`, `/r/{id}`, and `/review/{id}`, SHALL render a "Следующий запрос (N) ->" action on answered/closed receipts (including post-signature `#sign-receipt` on `/r/{id}` and `/review/{id}`) when `N > 0`, and SHALL render a non-mutating "Пропустить" link to the next open item on open pages when `N > 0`.

#### Scenario: Переход к следующему запросу на квитанции ответа и кнопка "Пропустить" на открытой странице
- **GIVEN** в очереди `mine` пользователя `admin-1` есть 2 открытые командные страницы действия `P1` и `P2` и 1 ожидающее согласование `R1`, при этом пользователь открыл `P1` из `/inbox?scope=mine` с параметром `return_to`
- **WHEN** `admin-1` открывает открытую `GET /p/P1?return_to=%2Finbox%3Fscope%3Dmine`, затем фиксирует ответ через `POST /p/P1/respond` и открывает квитанцию `GET /p/P1?return_to=%2Finbox%3Fscope%3Dmine`, а также открывает квитанцию записанного решения `GET /review/{R1}?snapshot=<sha>`
- **THEN** на открытой странице `P1` отображается кнопка "Пропустить" со ссылкой на следующий открытый элемент очереди (с сохраненным `return_to`) без изменения статуса `P1`, на квитанции отвеченной `P1` отображается кнопка "Следующий запрос (2) ->" со ссылкой на следующий открытый элемент, а на странице согласования `/r/{R1}` и `/review/{R1}` переданы безопасные метаданные следующего запроса очереди для отображения в квитанции и `.tg-action-dock`.

#### Scenario: Строгая ACL-фильтрация очереди решений без утечки чужих restricted-записей
- **GIVEN** в `control-plane` есть открытая командная страница `P_open` (видимая `dev-2`), уже отвеченная командная страница `P_done` и 2 открытые `restricted`-страницы, адресованные `dev-1` и недоступные `dev-2`
- **WHEN** `dev-2` открывает квитанцию `GET /p/P_done` и открытую страницу `GET /p/P_open`
- **THEN** на `P_done` счетчик оставшихся запросов равен `1` и ссылка ведет только на `P_open`, а на `P_open` очередь оставшихся запросов пуста (`N == 0`, кнопки "Пропустить" и "Следующий запрос" не ссылаются на скрытые `restricted`-страницы и не раскрывают их количество).

### Requirement: Структурные вкладки документов OpenSpec на `/p/{id}` с режимом "Показать все целиком"
When an authenticated user opens `GET /p/{id}` whose `BodyMarkdown` contains two or more top-level OpenSpec document sections (such as `## Документ: <path>`, `## Сводка изменений и верификации`, `## Proposal`, `## Design`, `## Tasks`, `## Spec`, or `## <Title>` headings separated by `---` outside fenced code blocks), `control-plane` SHALL render those sections in pure-Go SSR as accessible tab panels (`.tg-doc-tabs` / `.tg-doc-panel`) with safe HTML-escaped Markdown, unique heading IDs synchronized with the page TOC, and an explicit "Показать все целиком" mode toggle while keeping `page.BodyMarkdown` and `content_sha256` immutable, keeping all panels visible in the initial HTML for progressive enhancement without JS, and enabling client-side tab switching without page reload when JS is available.

#### Scenario: Многодокументный чекпоинт OpenSpec рендерится со структурными вкладками и режимом "Показать все целиком"
- **GIVEN** страница действия `/p/{id}`, тело которой содержит чекпоинт с секциями `## Документ: proposal.md` (с сырым тегом `<script>alert(1)</script>`), `## Документ: design.md` (с блоком кода ```` ```md\n---\n## Fake Heading\n``` ````) и `## Документ: tasks.md`
- **WHEN** авторизованный пользователь открывает `GET /p/{id}`
- **THEN** сервер рендерит панель вкладок `.tg-doc-tabs` ровно для трех документов (`Proposal`, `Design`, `Tasks`) и кнопку режима "Показать все целиком", не разбивает документ по `## Fake Heading` внутри блока кода, экранирует `<script>`, сохраняет все три панели `.tg-doc-panel` в исходном SSR HTML с уникальными якорями TOC и не изменяет `content_sha256` страницы.

#### Scenario: Однодокументная страница действия рендерится без лишней панели вкладок
- **GIVEN** обычная страница действия `/p/{id}` с коротким вопросом без разделителей документов и без двух и более структурных секций OpenSpec
- **WHEN** авторизованный пользователь открывает `GET /p/{id}`
- **THEN** страница рендерит единый блок `.tg-body` без панели `.tg-doc-tabs`, сохраняя стандартный редакционный вид и `.tg-action-dock`.

### Requirement: Двухзонный `/inbox` с приоритетным блоком действий и компактной фоновой зоной
When an authenticated user opens `GET /inbox` in `scope=mine` or `scope=all` and at least one ACL-visible item matches the active filters (`scope`, `gate`, `task_id`, `q`), `control-plane` SHALL partition the rendered items inside `#inbox-list-wrap` into two semantic zones with a clean top header (without `.tg-agents-strip`): a priority section `#inbox-action-zone` ("Требуют действия сейчас") for open items of gate levels `L3`, `L2`, and `L1` requiring human action (displaying relative waiting duration with exact UTC in `title="..."` and an explicit action CTA alongside existing L1 quick-respond controls), and a compact secondary section `#inbox-background-zone` ("Фон и архив") for `L0` informational items, threads without an open gate, and answered/closed/resolved items with reduced pill noise (`tg-compact tg-mail-item-muted`). Empty zones SHALL be omitted, `scope=waiting` SHALL keep its flat outgoing-waiting list, every item SHALL preserve the `.tg-mail-list > .tg-mail-item` structure for keyboard navigation (`j`/`k`/`Enter`), all existing query filters and `hx-select-oob` search synchronization SHALL continue to work identically, and no inline `style="..."` attributes SHALL be emitted.

#### Scenario: Разделение `/inbox?scope=all` на приоритетную зону действий и компактный фон с сохранением ACL и чистой шапкой
- **GIVEN** в `control-plane` для `dev-1` есть открытая страница `ActionPage` `P_open` уровня `L2` (создана 15 минут назад), отвеченная страница `P_done` уровня `L1`, командная L0-заметка `status_note`, активный lease агента и чужая открытая `restricted`-страница `P_restr` уровня `L3`, недоступная `dev-1`
- **WHEN** `dev-1` открывает `GET /inbox?scope=all` с cookie `sdd_session`
- **THEN** в теле страницы отсутствует `.tg-agents-strip`, внутри `#inbox-list-wrap` рендерятся обе секции `#inbox-action-zone` ("Требуют действия сейчас") и `#inbox-background-zone` ("Фон и архив"), `P_open` находится в `#inbox-action-zone` с временем ожидания (и точным UTC в `title="..."`) и быстрым CTA, `P_done` и L0-заметка находятся в `#inbox-background-zone` с классом `tg-compact tg-mail-item-muted` и сохраненными статусами/метками видимости, `P_restr` отсутствует в HTML, все карточки сохраняют `.tg-mail-list > .tg-mail-item`, и в HTML отсутствуют inline-атрибуты `style="..."`.

#### Scenario: Скрытие пустых зон и сохранение фильтров `gate`, `q`, `task_id` и `scope=waiting`
- **GIVEN** в `control-plane` есть открытая L2-страница `P_open` и L0-заметка `status_note`, а также открытый исходящий вопрос от `dev-1` к `dev-2`
- **WHEN** `dev-1` открывает `GET /inbox?scope=all&gate=L0`, `GET /inbox?scope=mine&gate=L2`, `GET /inbox?scope=waiting` и `GET /inbox?scope=all&q=nonexistent`
- **THEN** при `gate=L0` рендерится только `#inbox-background-zone` без `#inbox-action-zone`, при `scope=mine&gate=L2` рендерится только `#inbox-action-zone` без `#inbox-background-zone`, при `scope=waiting` рендерится плоский список без двухзонных заголовков, при пустом результате поиска рендерится стандартный пустой баннер, а поисковая форма сохраняет `hx-select-oob` для `#inbox-scope-tabs,#inbox-gate-chips,#inbox-clear-search,#inbox-selection-kicker,#inbox-task-filter`.

### Requirement: Однострочная верхняя навигация `.tg-topnav` на десктопе и адаптивная раскладка на узких экранах
When an authenticated user opens any Go SSR page with the unified top navigation (`.tg-topnav`) containing the brand (`SDD Harness`), all 7 section links (`Входящие`, `Задачи`, `Агенты`, `Предложения`, `Спецификации`, `События`, `Команда`) with optional live counters and `#tg-nav-agents` state dot, the command palette trigger (`.tg-cmdk-trigger`), and the profile/preferences button (`.tg-prefs-btn`), `control-plane` SHALL render pure-Go SSR HTML without inline `style="..."` attributes and serve pure CSS in `styles.css` that keeps the entire `.tg-topnav` in a single horizontal row (`flex-wrap: nowrap`) on desktop viewports (`>= 960px`) without wrapping `.tg-topnav-right` onto a second line: `.tg-topnav` SHALL expand its `max-width` to `1240px`, tighten `.tg-topnav a` padding/gaps with `white-space: nowrap`, prevent `.tg-brand` and `.tg-topnav-right` from wrapping or shrinking into collisions, truncate long profile names in `.tg-prefs-btn` / `.tg-prefs-label` with `text-overflow: ellipsis` while preserving the full HTML-escaped name in `title` and `aria-label`, hide the `.tg-cmdk-label` word (`Переход`) on medium desktop widths (`960px-1160px`) while keeping the `Ctrl+K` shortcut badge and `aria-label`, and switch on narrow viewports (`< 960px`) to a clean responsive layout where `.tg-topnav-links` occupies a horizontally scrollable row (`flex-wrap: nowrap; overflow-x: auto;`) below the brand and right action controls without overlapping elements, while preserving the mobile `<= 640px` contract (`.tg-topnav-right .tg-kbd { display: none; }` with visible `Переход` label).

#### Scenario: Десктопная однострочная навигация с 7 разделами, живыми бейджами и усечением длинного имени профиля
- **GIVEN** авторизованный пользователь с длинным именем профиля (например, `"Very Long Team Administrator Name"`) и активными счетчиками на `#tg-nav-inbox`, `#tg-nav-agents` (со статусом `working`) и `#tg-nav-proposals`
- **WHEN** пользователь открывает Go SSR-страницу (`/inbox` или `/tasks`) и загружает версионированный `/assets/styles.<hash>.css`
- **THEN** HTML содержит `.tg-topnav` со всеми 7 ссылками, живыми бейджами, кнопкой `.tg-cmdk-trigger` (`data-open-cmdk`, `aria-label="Быстрый переход"`, `<span class="tg-cmdk-label">Переход</span>` и `<span class="tg-kbd">Ctrl+K</span>`) и кнопкой `.tg-prefs-btn` (`popovertarget="tg-prefs-popover"`, экранированный `title` и `<span class="tg-prefs-label">`) без inline `style="..."`, а `styles.css` задает для `.tg-topnav` ширину `max-width: 1240px` и `flex-wrap: nowrap`, `white-space: nowrap` для ссылок и бренда, `flex-shrink: 0` для `.tg-topnav-right` и усечение `text-overflow: ellipsis` для `.tg-prefs-label`.

#### Scenario: Компактная кнопка палитры команд на средних ширинах 960-1160px и адаптивный режим на узких экранах (< 960px и <= 640px)
- **GIVEN** встроенная таблица стилей `styles.css`, обслуживаемая `control-plane` по `/assets/styles.<hash>.css`
- **WHEN** клиент применяет медиа-запросы для ширин `960px-1160px`, `< 960px` и `<= 640px`
- **THEN** в `@media (min-width: 960px) and (max-width: 1160px)` скрывается `.tg-cmdk-label` (`display: none`) при сохранении `Ctrl+K` и доступного `aria-label`; в `@media (max-width: 959px)` `.tg-topnav` переходит на перенос с размещением `.tg-brand` и `.tg-topnav-right` в верхнем ряду и `.tg-topnav-links` в отдельном горизонтально прокручиваемом ряду (`flex: 1 0 100%`, `flex-wrap: nowrap`, `overflow-x: auto`); а в `@media (max-width: 640px)` сохраняется `.tg-topnav-right .tg-kbd { display: none; }` при видимой метке `Переход`, и в CSS по-прежнему отсутствуют внешние URL и `data:image/`.

### Requirement: Единая горизонтальная сетка 1240px, шкала вертикального ритма 4px/8px и калибровка контролов тулбара в Go SSR UI
When `control-plane` serves the embedded `styles.css` (`/assets/styles.<hash>.css`) and renders Go SSR list and detail pages (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`, `/events`, `/team`, `/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`), it SHALL define a 4px/8px spacing token scale in `:root` (`--space-1: 4px`, `--space-2: 8px`, `--space-3: 12px`, `--space-4: 16px`, `--space-5: 20px`, `--space-6: 24px`, `--space-8: 32px`), SHALL align `main.tg-shell` horizontally with `.tg-topnav` on a unified `1240px` grid (`max-width: 1240px` and `20px` / `var(--space-5)` inline padding) while preserving comfortable reading width in `.tg-split` (`grid-template-columns: minmax(0, 1fr) minmax(268px, 300px)`) and `max-width: 72ch` for prose and subtitles, SHALL apply `--space-*` tokens across `main.tg-shell` (`padding-top: var(--space-5)`), `.tg-page-head`, `.tg-filters-stack`, `.tg-mail-list` and `.tg-agents-cards` (`gap: var(--space-3)`), `.tg-inbox-zone + .tg-inbox-zone` (`margin-top: var(--space-6)`), `.tg-body` (`h2`, `h3`, `p`, `.tg-codeblock`), and `.tg-kv` (`gap: var(--space-2)`), SHALL unify the optical height of primary toolbar controls to `36px` (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) and secondary filter chips `.tg-chip` to `28px` with `align-items: center`, SHALL use a restrained editorial hover on `.tg-mail-item:hover` (`border-color: var(--border-strong)` and `box-shadow: var(--shadow-sm)` without `--shadow-md`), SHALL keep a single non-duplicated `.tg-agent-actions` CSS rule, and SHALL remain pure CSS without external URLs or `data:image/`.

#### Scenario: Единая сетка 1240px, токены 4px/8px, высота контролов 36px/28px и чистый CSS без дубля `.tg-agent-actions`
- **GIVEN** встроенная таблица стилей `styles.css`, обслуживаемая `control-plane` по `/assets/styles.<hash>.css`
- **WHEN** клиент загружает `/assets/styles.<hash>.css` и проверяет CSS-блоки дизайн-системы
- **THEN** в `:root` объявлены токены `--space-1: 4px`, `--space-2: 8px`, `--space-3: 12px`, `--space-4: 16px`, `--space-5: 20px`, `--space-6: 24px`, `--space-8: 32px`; `main.tg-shell` и `.tg-topnav` выровнены по `max-width: 1240px` и горизонтальным полям `20px` (`var(--space-5)`); `.tg-split` использует `grid-template-columns: minmax(0, 1fr) minmax(268px, 300px)` и проза/подзаголовки ограничены `max-width: 72ch`; `.tg-mail-list` и `.tg-agents-cards` используют `gap: var(--space-3)`, `.tg-inbox-zone + .tg-inbox-zone` использует `margin-top: var(--space-6)`, `.tg-kv` использует `gap: var(--space-2)`; `.tg-tabs`, `.tg-search-bar input.tg-input` и `.tg-btn.tg-btn-search` приведены к высоте `36px`, а `.tg-chip` к `28px`; `.tg-mail-item:hover` использует `border-color: var(--border-strong)` и `box-shadow: var(--shadow-sm)` без `var(--shadow-md)`; селектор `.tg-agent-actions {` встречается в `styles.css` ровно один раз; внешние URL и `data:image/` отсутствуют.

### Requirement: Компактная шапка списочных страниц без дублирования профиля и вертикальный баланс страниц чтения
When an authenticated user opens any Go SSR list page (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`, `/events`, `/team`) or reading page (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`), `control-plane` SHALL render a compact `.tg-page-head` (`margin-bottom: var(--space-4)`) with moderated heading scale `.tg-page-head h1.tg-title` (`clamp(22px, 2.2vw, 26px)`, `line-height: 1.25`, `margin-bottom: var(--space-1)`), SHALL omit duplicate `ActorName (ActorID)` text from `.tg-kicker` on all 7 list pages (while keeping user identity in `.tg-prefs-btn` and `#tg-prefs-popover` and strictly preserving `#inbox-selection-kicker` and all `hx-select-oob` anchors on `/inbox`), SHALL emit zero inline `style="..."` attributes across list pages (including `/events`), and SHALL calibrate reading pages with `html { scroll-padding-top: 72px; }`, `.tg-aside { top: 68px; }`, and sufficient bottom padding (`padding-bottom: 96px`) when `.tg-action-dock` is present (`main.tg-shell:has(.tg-action-dock)`) so the sticky dock does not overlap `.tg-footer`.

#### Scenario: Компактная шапка 7 списочных страниц без дубля профиля и inline-стилей с сохранением `#inbox-selection-kicker`
- **GIVEN** авторизованный по cookie `sdd_session` пользователь `admin-1` (`"Lead"`) в `control-plane`
- **WHEN** пользователь открывает `GET /inbox`, `GET /tasks`, `GET /agents`, `GET /proposals`, `GET /specs`, `GET /events` и `GET /team`
- **THEN** ни один `.tg-kicker` внутри `.tg-page-head` на этих 7 страницах не дублирует `Lead (<code>admin-1</code>)`, на `/inbox` сохраняются `<span id="inbox-selection-kicker"` и все `hx-select-oob` якоря (включая `#inbox-selection-kicker`), в HTML всех 7 списочных страниц (включая `/events`) отсутствуют inline-атрибуты `style="..."`, а `styles.css` задает для `.tg-page-head` отступ `margin-bottom: var(--space-4)` и для `.tg-page-head h1.tg-title` размер `clamp(22px, 2.2vw, 26px)` и `line-height: 1.25`.

#### Scenario: Калибровка sticky-панели, якорной прокрутки и нижнего запаса под `.tg-action-dock` на страницах чтения
- **GIVEN** опубликованные страницы чтения `/p/{id}`, `/t/{id}`, `/s/{slug}` и `/r/{id}` (и `/review/{id}`) и таблица стилей `styles.css`
- **WHEN** авторизованный пользователь открывает страницы чтения и загружает `/assets/styles.<hash>.css`
- **THEN** в `styles.css` заданы `scroll-padding-top: 72px;` в `html`, `top: 68px;` в `.tg-aside` и `padding-bottom: 96px;` в `main.tg-shell:has(.tg-action-dock)`, а на `/p/{id}` и `/r/{id}` сохраняются `.tg-split`, `.tg-aside`, `.tg-footer` и `.tg-action-dock` без нарушения CSP и контракта однострочной `.tg-topnav`.

### Requirement: Иерархия поверхностей, токены фокуса и теплая темная палитра в чистом CSS Go SSR
`control-plane` SHALL define semantic surface, focus, and highlight CSS custom properties (`--surface-elevated`, `--ring`, `--inset-highlight`) consistently across `:root` (light theme), `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`), and `:root[data-theme="dark"]` inside `internal/api/templates/styles.css`, providing a layered warm dark palette (`--bg`, `--card`, `--surface`, `--surface-hover`, `--border`, `--border-strong`) with WCAG AA text contrast and zero external asset URLs, `data:image/`, `@import`, or undefined `var(--warn)` references.

#### Scenario: Семантические токены поверхностей и фокуса согласованы в светлой, темной и системной темах
- **GIVEN** встроенный ассет `styles.css`, раздаваемый сервером по версионированному маршруту `/assets/styles.<hash>.css`
- **WHEN** клиент запрашивает `GET /assets/styles.<hash>.css`
- **THEN** блоки `:root`, `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`) и `:root[data-theme="dark"]` определяют `--surface-elevated`, `--ring` (`0 0 0 3px var(--accent-soft)`) и `--inset-highlight`, темная палитра задает выраженную иерархию `--bg` / `--card` / `--surface` / `--surface-elevated`, сохранены токены `--space-1`..`--space-8` и `[hidden] { display: none; }`, а в CSS отсутствуют `http://`, `https://`, `data:image/`, `@import` и `var(--warn)`.

### Requirement: Утонченные кнопки, поля ввода, селекты и сегментные табы с мягким фокус-кольцом
`styles.css` SHALL style `.tg-btn` (primary, `.secondary`, `.danger`), form inputs (`.tg-input`, `.tg-select`, `.tg-comment`), and segmented tabs (`.tg-tabs`, `.tg-tab`, `.tg-tab.active`) with subtle tactile depth (`--inset-highlight`), calm resting borders, soft focus rings (`--ring`) on `:focus-visible` / `:focus`, restrained `:active` press feedback (`transform: translateY(0.5px)`), and recessed tab tracks with elevated active tabs while preserving existing toolbar heights (`36px` / `28px`) and layout contracts.

#### Scenario: Кнопки, поля ввода и сегментные табы сохраняют тактильный отклик и контрактную калибровку тулбара
- **GIVEN** Go SSR страницы с кнопками `.tg-btn`, полями `.tg-input`/`.tg-select`/`.tg-comment` и вкладками `.tg-tabs`/`.tg-tab`
- **WHEN** браузер загружает `styles.css`
- **THEN** `.tg-btn` использует верхний блик, `transform: translateY(0.5px)` на `:active` и `--ring` на `:focus-visible`, поля `.tg-input`/`.tg-select`/`.tg-comment` используют `--card`, `--accent-border` и `--ring` при фокусе, `.tg-tabs` рендерится как утопленный трек с `--surface` и приподнятой `.tg-tab.active` на `--card`/`--surface-elevated` с `--shadow-sm`, при этом сохраняются высоты `36px` (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) и `28px` (`.tg-tab`, `.tg-chip`).

### Requirement: Единая тактильная глубина карточек, баннеров, Markdown и поддержка `prefers-reduced-motion`
`styles.css` SHALL apply unified tactile card styling across `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, and `.tg-aside-card` with restrained left priority stripes (`gate-l3`, `is-waiting`, `is-conflict`) and calm hover states (without `--shadow-md` on `.tg-mail-item:hover`), SHALL render left accent borders on `.tg-banner` variants (`ok`/default, `neutral`, `warn`, `error`/`danger`), SHALL enhance Markdown readability in `.tg-body` (tables with `--surface` header, subtle row-hover, and horizontal rules only; `blockquote` with soft accent left border and `--surface` fill; `.tg-codeblock` with refined `--code-head` and `.tg-copy-btn`), and SHALL disable `transform` transitions and active press motion under `@media (prefers-reduced-motion: reduce)`.

#### Scenario: Карточки, баннеры и Markdown оформлены в единой системе без нарушения существующих CSS-контрактов
- **GIVEN** Go SSR страницы списков (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`) и чтения (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`)
- **WHEN** браузер применяет `styles.css` в обычном режиме и при `@media (prefers-reduced-motion: reduce)`
- **THEN** `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card` и `.tg-aside-card` используют единую глубину поверхности с `--inset-highlight` (при этом `.tg-mail-item:hover` сохраняет `var(--shadow-sm)` без `var(--shadow-md)` и `.tg-agent-actions` объявлен ровно один раз), `.tg-banner` имеет левую акцентную полосу для всех статусов, таблицы `.tg-body table` имеют шапку `--surface` и мягкий row-hover без вертикальных границ, `blockquote` и `.tg-codeblock` сохраняют четкую иерархию, а блок `@media (prefers-reduced-motion: reduce)` отключает `transform`-переходы и `:active` смещение кнопок.

### Requirement: Межсессионная адресация `consult` и адресного `reply` по `recipient_session_id` и `recipient_worktree_key`
When an authenticated non-viewer agent posts a message via `POST /api/v1/tasks/{id}/messages`, `control-plane` SHALL accept optional `recipient_session_id` and `recipient_worktree_key` fields, scan all text and addressing fields fail-closed through `Scanner.SanitizeForIngestion`, and persist both fields in `task_messages` (PostgreSQL 17 via goose migration and `MemoryStore`). For `kind=consult`, `control-plane` SHALL allow the message when `recipient_actor_id != author_actor_id` OR when both `author_session` and `recipient_session_id` are non-empty and `recipient_session_id != author_session`, while rejecting self-consult targeting the same session (`recipient_session_id == author_session`) or missing a distinct target with `422 Unprocessable Entity`. In `ctx agent mail send` and `ctx agent mail reply`, the CLI SHALL support `--to-worktree <branch-or-key>` and `--to-session <session-id>` flags that resolve an active lease via `GET /api/v1/leases?active_only=true` (populating `recipient_actor_id`, `recipient_session_id`, `recipient_worktree_key`, and fallback `task_id` when unset), and `ctx agent mail list` SHALL act as an alias for `ctx agent mail thread`.

#### Scenario: Параллельные сессии одного актора отправляют `consult` через `--to-worktree` и `--to-session`, а self-consult отклоняется
- **GIVEN** у актора `dev-1` активны две агентские сессии в разных worktree: `sess-a` (`feat/a`) и `sess-b` (`feat/b`), зарегистрированные в `GET /api/v1/leases?active_only=true`
- **WHEN** `sess-a` отправляет `ctx agent mail send --kind consult --to-worktree feat/b --body "Проверь схему API"` и отдельно пытается отправить `consult` с `recipient_session_id=sess-a`
- **THEN** первый запрос резолвит lease `feat/b`, сохраняет сообщение в `task_messages` с `recipient_actor_id=dev-1`, `recipient_session_id=sess-b` и `recipient_worktree_key`, а попытка self-consult в `sess-a` отклоняется с `422 Unprocessable Entity`

#### Scenario: Fail-closed блокировка секретов и PII в полях межсессионного `consult`
- **GIVEN** аутентифицированная агентская сессия `sess-a` отправляет `POST /api/v1/tasks/{id}/messages` с `kind=consult` и `recipient_session_id=sess-b`
- **WHEN** `body_markdown` или адресное поле содержит секрет или несанитизированные PII
- **THEN** `control-plane` отклоняет запрос с `422 Unprocessable Entity`, не сохраняет сообщение и не публикует SSE-событие

### Requirement: Anti-ping-pong лимит агентских ходов (`max_peer_turns = 4`) и metadata-only SSE для межсессионных консультаций
When an agent (`author_kind == "agent"`) posts a `consult` or `reply` message referencing `parent_id`, `control-plane` SHALL count consecutive agent `consult`/`reply` messages walking up the `parent_id` chain until the first message from a `human` or `system` author (or root of the thread); if the count has already reached `max_peer_turns = 4` without human participation, `control-plane` SHALL reject the 5th consecutive agent message fail-closed with `409 Conflict` (`peer_consult_turn_limit_reached`) recommending human escalation, while a human reply in the branch SHALL reset the consecutive counter. For accepted `consult` messages and for `reply` messages with a non-empty `recipient_session_id` differing from `author_session`, `control-plane` SHALL publish a strictly metadata-only `task_message.posted` SSE event containing `message_id`, `task_id`, `kind`, `recipient_session_id`, `recipient_worktree_key`, and `author_session` without raw `body_markdown`, secrets, or PII, while plain `reply` messages without `recipient_session_id` SHALL continue not to emit waking SSE events.

#### Scenario: Пятая последовательная агентская реплика отклоняется с `409 Conflict`, а ответ человека сбрасывает счетчик
- **GIVEN** в треде задачи агенты `sess-a` и `sess-b` обменялись 4 последовательными репликами `consult`/`reply` в одной цепочке `parent_id` без участия человека
- **WHEN** `sess-a` пытается отправить 5-ю агентскую реплику `reply` в эту же цепочку, затем человек (`author_kind=human`) публикует ответ в ветку, после чего `sess-a` отправляет новую агентскую реплику
- **THEN** 5-я агентская реплика отклоняется с `409 Conflict` и кодом `peer_consult_turn_limit_reached` без сохранения и без SSE-события, а после ответа человека новая агентская реплика принимается и сохраняется

#### Scenario: Metadata-only SSE `task_message.posted` содержит поля адресации сессии без сырого текста
- **GIVEN** агент `sess-a` отправляет `consult` для `sess-b`, а `sess-b` отвечает адресным `reply` с `recipient_session_id=sess-a` и непустым `body_markdown`
- **WHEN** подписчик `recovery.v1` получает оба SSE-события `task_message.posted`
- **THEN** оба события содержат `message_id`, `task_id`, `kind`, `recipient_session_id`, `recipient_worktree_key` и `author_session`, при этом ни `summary`, ни `payload` не содержат сырого текста `body_markdown`

### Requirement: Глобальный сброс inline-стилей для `pre code` и спокойная стилизация `/architecture`
`styles.css` SHALL reset inline `code` pill styling (`background: transparent`, `padding: 0`, `border: 0`, `color: inherit`, `font-size: inherit`) for all `pre code` elements globally (not only inside `.tg-body`), SHALL style `.tg-arch-mermaid` as a clean monospaced code block on `var(--code-bg)` with `var(--text)` foreground, and SHALL style repository identifier `code` badges inside `.tg-arch-card` with muted surface tokens (`var(--surface)`, `var(--muted)`, `var(--border)`) and unified card depth (`var(--shadow-sm), var(--inset-highlight)`).

#### Scenario: Блок Mermaid и карточки на `/architecture` рендерятся без inline-code артефактов
- **GIVEN** страница `/architecture` содержит карточки `.tg-arch-card` и блок `<pre class="tg-arch-mermaid"><code>...</code></pre>` вне `.tg-body`
- **WHEN** браузер применяет `styles.css`
- **THEN** `pre code` сбрасывает `--inline-code-bg` и `--inline-code-text` в `background: transparent` и `color: inherit`, `.tg-arch-mermaid` использует `var(--code-bg)` и моноширинный шрифт с `line-height: 1.58`, а `.tg-arch-card code` использует спокойные мета-токены `var(--surface)` / `var(--muted)`.

### Requirement: Серверная визуальная SVG-диаграмма архитектуры на `/architecture`
`/architecture` SHALL render a pure-Go server-side inline `<svg>` architecture diagram above the repository list (without external JS/CDN dependencies or inline `style="..."` attributes), supporting three views via `?view=landscape|c2|c3`:
- `landscape`: multi-repo service and contract dependency graph with clickable `/s/{contract_slug}` edge labels and visual drift highlighting (`is-drift`);
- `c2`: C1/C2 system context and container diagram parsed from `RepositoryRecord.ArchitectureJSON` (`external_actors`, system boundary with `containers` and exposed `/s/{slug}` contracts, `external_systems`);
- `c3`: C3 layered component dependency DAG computed from `components[].allowed_imports` with `stdlib` indicators.
When `?view` is omitted and a single repository with C1/C2 manifest data is shown, `/architecture` SHALL default to `c2` so the user immediately sees a rich visual diagram; otherwise it SHALL default to `landscape`. All diagram labels and URIs MUST be XML/URL-escaped to prevent XSS, and all SVG styling MUST use CSS classes with theme tokens in `styles.css`.

#### Scenario: Один репозиторий с `ArchitectureJSON` по умолчанию отображает C1/C2 SVG-диаграмму и позволяет переключиться на C3 и Multi-repo
- **GIVEN** в `control-plane` зарегистрирован репозиторий `semyenov/sdd-harness` с `ArchitectureJSON`, содержащим `c1`, `containers` и `components`
- **WHEN** авторизованный пользователь открывает `GET /architecture`, `GET /architecture?view=c3` и `GET /architecture?view=landscape`
- **THEN** `GET /architecture` возвращает `200 OK` со строгим CSP, содержит inline `<svg class="tg-arch-svg"` с узлами `c1.external_actors`, `containers` и `c1.external_systems` без inline `style="..."`, `GET /architecture?view=c3` рендерит слоистый SVG-граф компонентов, `GET /architecture?view=landscape` рендерит межсервисный граф, а `<details class="tg-ann-box tg-mt-24">` с «Экспорт диаграммы (Mermaid)» остается доступным.

#### Scenario: Межсервисный граф подсвечивает устаревший контракт и экранирует пользовательские строки
- **GIVEN** в `control-plane` зарегистрированы два репозитория с зависимым контрактом `payments-api` (`drifted=true`) и именем/описанием, содержащим `<script>alert(1)</script>`
- **WHEN** авторизованный пользователь открывает `GET /architecture?view=landscape`
- **THEN** SVG содержит ребро с классом `is-drift`, кликабельную ссылку `/s/payments-api`, и не содержит неэкранированного `<script>` в HTML/SVG ответе.

### Requirement: Единый бренд CTX / CTX Hub в веб-UI, уведомлениях и пользовательском выводе CLI
All Go SSR pages (`/login`, `/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events`, `/team`, `/p/{id}`, `/t/{id}`) SHALL display `CTX` as the product brand in the top navigation bar and `<title>` suffixes, SHALL refer to the central server as `CTX Hub` in user-facing UI hints and CLI status/help output, and desktop notifications SHALL use `CTX` in their title, while preserving backward compatibility for Go module paths, environment variables (`CONTROL_PLANE_URL`, `SDD_*`), HTTP routes, and `argv[0]` binary dispatch (`harnessd`/`harness-hook`).

#### Scenario: Веб-UI отображает бренд CTX и CTX Hub без устаревших названий SDD Harness / control-plane
- **GIVEN** сервер `ctx-serve` запущен с обновленными шаблонами
- **WHEN** пользователь открывает `/login`, `/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events` и `/team`
- **THEN** шапка навигации и `<title>` содержат `CTX`, тексты подсказок используют `CTX Hub`, и в отрендеренном HTML этих страниц отсутствуют строки `SDD Harness` и `control-plane`.

### Requirement: Консистентный бренд CTX Hub и CTX Daemon в CLI, doctor, OpenAPI и описаниях C3
Пользовательские строки в `cmd/ctx/source_cmd.go`, `internal/api/server.go`, `internal/ctxclient/` (`doctor.go`, `setup.go`, `upgrade.go`, `checkpoint.go`, `agent_ops.go`) и описания компонентов в `openspec/architecture.yaml` MUST использовать бренд `CTX` / `CTX Hub` / `CTX Daemon` / `CTX Hook` вместо устаревших `SDD Harness`, `control-plane`, `harnessd` и `harness-hook` (без изменения технических идентификаторов, Go-пакетов, env-переменных и wire-контрактов).

#### Scenario: Справка ctx source и OpenAPI используют бренд CTX Hub
- WHEN пользователь открывает справку `ctx source attach --help` или OpenAPI-спецификацию `ctx-serve`
- THEN пользовательские описания содержат `CTX Hub` и не содержат `control-plane` или `SDD Harness`
