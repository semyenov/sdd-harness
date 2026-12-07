# Capability: action-pages

## ADDED Requirements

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
