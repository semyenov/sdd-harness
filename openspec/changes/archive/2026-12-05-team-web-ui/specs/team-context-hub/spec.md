# Capability: team-context-hub

## ADDED Requirements

### Requirement: Командный реестр задач в PostgreSQL и Huma API с оптимистичной конкурентностью
`control-plane` SHALL предоставлять эндпоинты `GET /api/v1/tasks`, `POST /api/v1/tasks`, `GET /api/v1/tasks/{id}`, `PATCH /api/v1/tasks/{id}` и `GET /api/v1/actors` поверх таблицы PostgreSQL `tasks` (миграция `00005_team_tasks_and_web_sessions.sql`), поддерживая статусы (`todo`, `in_progress`, `in_review`, `done`, `archived`), SDD-фазы (`spec`, `implement`, `review`), привязку к актору-исполнителю, спецификации (`spec_id`), `task_material_pins` и дополнительным URI `viking://resources/...`, а также публикуя события `task.created`, `task.updated` и `task.pins_updated` в поток `events`. `GET /api/v1/actors` MUST NOT возвращать `token_hash` или сырые токены.

#### Scenario: Участник создает командную задачу и обновляет ее с проверкой expected_revision
- **GIVEN** аутентифицированный актор с ролью `member` или `admin` и зарегистрированная спецификация `auth`
- **WHEN** актор вызывает `POST /api/v1/tasks` с заголовком, `ticket_key = RISKINT-169`, `spec_id`, `pinned_uris = ["viking://resources/specs/auth/spec.md"]`, а затем вызывает `PATCH /api/v1/tasks/{id}` с `expected_revision = 1` и `status = in_progress`
- **THEN** `control-plane` сохраняет задачу с `revision = 1`, инкрементирует ее до `revision = 2` при обновлении, публикует события `task.created` и `task.updated` в `events`, а `GET /api/v1/tasks/{id}` возвращает актуальную карточку вместе с пинами и связанными предложениями

#### Scenario: Конкурентное обновление задачи с устаревшей ревизией отклоняется с 409 Conflict
- **GIVEN** задача существует с `revision = 2`
- **WHEN** актор вызывает `PATCH /api/v1/tasks/{id}` с `expected_revision = 1`
- **THEN** `control-plane` возвращает HTTP `409 Conflict` с актуальным значением `revision = 2` и не изменяет состояние задачи

#### Scenario: Попытка закрепить запрещенный URI или мутировать задачу с ролью viewer отклоняется
- **GIVEN** актор с ролью `viewer` или актор с ролью `member`, передающий `pinned_uris = ["viking://user/admin/memories/secret.md"]`
- **WHEN** выполняется `POST /api/v1/tasks` или `PATCH /api/v1/tasks/{id}`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` для роли `viewer` и HTTP `400 Bad Request` / `422 Unprocessable Entity` для URI вне префикса `viking://resources/`

#### Scenario: Список акторов не раскрывает хеши токенов
- **GIVEN** в базе данных зарегистрированы активные акторы с `token_hash`
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/actors`
- **THEN** `control-plane` возвращает HTTP `200 OK` со списком `{id, name, role, active}` и не включает поле `token_hash` в ответ

### Requirement: Браузерные HttpOnly-cookie сессии с защитой от CSRF и сохранением RBAC
`control-plane` SHALL предоставлять `POST /api/v1/auth/session` и `DELETE /api/v1/auth/session` для обмена существующего токена актора на серверную сессию `web_sessions` (в БД хранится только `SHA-256` хеш токена сессии), устанавливая cookie `sdd_session` с флагами `HttpOnly`, `SameSite=Lax`, `Path=/` (и `Secure` для HTTPS). При аутентификации через cookie `sdd_session` любой изменяющий запрос (`POST`, `PUT`, `PATCH`, `DELETE`, кроме `POST /api/v1/auth/session`) MUST проверять заголовок `X-CSRF-Token` константным по времени сравнением и возвращать HTTP `403 Forbidden` при его отсутствии или несовпадении, сохраняя полную обратную совместимость для клиентов `Authorization: Bearer` и `X-Workspace-Token`.

#### Scenario: Обмен токена на HttpOnly-cookie сессию и доступ к API и SSE recovery.v1
- **GIVEN** активный актор с валидным bearer-токеном
- **WHEN** браузер отправляет `POST /api/v1/auth/session` с этим токеном, а затем вызывает `GET /api/v1/me` и `GET /api/v1/events?once=true` с полученной cookie `sdd_session` и заголовком `Recovery-Version: recovery.v1`
- **THEN** `POST /api/v1/auth/session` возвращает HTTP `200 OK`, устанавливает `Set-Cookie: sdd_session=...; Path=/; HttpOnly; SameSite=Lax`, возвращает `{actor, csrf_token, expires_at}` без сырого bearer-токена, а `GET /api/v1/me` и `GET /api/v1/events` успешно аутентифицируют актора по cookie

#### Scenario: Изменяющий запрос по cookie без валидного X-CSRF-Token блокируется
- **GIVEN** браузер аутентифицирован через cookie `sdd_session` (без заголовков `Authorization` и `X-Workspace-Token`)
- **WHEN** выполняется `POST /api/v1/tasks` без заголовка `X-CSRF-Token` или с неверным значением
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` и не создает задачу

#### Scenario: Выход из сессии отзывает cookie на сервере
- **GIVEN** активная браузерная сессия `sdd_session` с известным `csrf_token`
- **WHEN** браузер вызывает `DELETE /api/v1/auth/session` с валидным `X-CSRF-Token`, а затем повторяет `GET /api/v1/me` с той же cookie
- **THEN** сессия удаляется из `web_sessions`, cookie сбрасывается (`Max-Age=-1`), а повторный запрос `GET /api/v1/me` возвращает HTTP `401 Unauthorized`

### Requirement: Read-only проводник OpenViking (дерево и слои L0/L1/L2) с деградацией на PostgreSQL
`control-plane` SHALL предоставлять аутентифицированным акторам (`admin`, `member`, `viewer`) read-only эндпоинты `GET /api/v1/context/tree`, `GET /api/v1/context/node` (параметр `layer=l0|l1|l2`) и `GET /api/v1/context/skills`, проксирующие чтение дерева и слоев L0/L1/L2 из немодифицированного OpenViking строго в пределах разрешенных префиксов `viking://resources` и `viking://agent/skills`. При недоступности OpenViking `control-plane` MUST деградировать на авторитетную проекцию PostgreSQL (`materials`/`blobs`, детерминированные L0/L1 сводки каталогов и `BuiltinSkills`), возвращая `source = "postgres_fallback"` и `degraded = true` без раскрытия `OPENVIKING_API_KEY`.

#### Scenario: Чтение дерева viking://resources и слоев L0/L1/L2 при доступном OpenViking
- **GIVEN** OpenViking доступен и содержит опубликованные материалы в `viking://resources/specs/` и навыки в `viking://agent/skills/`
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/context/tree?uri=viking://resources&depth=3`, `GET /api/v1/context/node?uri=viking://resources/specs&layer=l1` и `GET /api/v1/context/skills`
- **THEN** `control-plane` возвращает HTTP `200 OK` с `source = "openviking"`, `degraded = false`, иерархическим деревом (обогащенным `material_id` и `zone` из PostgreSQL), содержимым выбранного слоя и списком навыков

#### Scenario: Деградация проводника на PostgreSQL при недоступном OpenViking
- **GIVEN** в PostgreSQL есть активные материалы зон `confirmed` и `team`, а HTTP-сервер OpenViking возвращает `503` или недоступен
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/context/tree?uri=viking://resources` и `GET /api/v1/context/node?uri=<material_uri>&layer=l2`
- **THEN** `control-plane` возвращает HTTP `200 OK` с `source = "postgres_fallback"`, `degraded = true`, деревом, построенным из активных материалов PostgreSQL, и очищенным содержимым материала из `blobs`

#### Scenario: Запрос к приватным или некорректным URI viking:// блокируется
- **GIVEN** аутентифицированный актор любой роли
- **WHEN** актор вызывает `GET /api/v1/context/tree?uri=viking://user/admin/memories` или `GET /api/v1/context/node?uri=viking://resources/../system/secret`
- **THEN** `control-plane` возвращает HTTP `400 Bad Request` или `403 Forbidden` и не выполняет запрос к OpenViking

### Requirement: Раздача собранного Web SPA на одном origin без перехвата API и MCP
При заданной переменной `CONTROL_PLANE_WEB_DIST_DIR` (или переданном `WebUI fs.FS`), содержащей `index.html`, `control-plane` SHALL раздавать статические ассеты Web SPA и выполнять history fallback на `index.html` для маршрутов браузера, не перехватывая пути `/api/*`, `/mcp`, `/health`, `/openapi*`, `/docs` и `/schemas/*` и выставляя заголовки безопасности (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`).

#### Scenario: SPA маршруты отдают index.html, а несуществующий API-путь возвращает 404 JSON
- **GIVEN** `control-plane` запущен с `WebUI`, содержащим `index.html` и `assets/app.js`
- **WHEN** клиент запрашивает `GET /tasks/1234`, `GET /assets/app.js` и `GET /api/v1/unknown`
- **THEN** `GET /tasks/1234` возвращает `200 OK` с `index.html` и заголовками безопасности, `GET /assets/app.js` возвращает JS-ассет, а `GET /api/v1/unknown` возвращает HTTP `404 Not Found` без подмены на HTML
