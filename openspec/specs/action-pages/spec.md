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

# Capability: action-pages

## ADDED Requirements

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
