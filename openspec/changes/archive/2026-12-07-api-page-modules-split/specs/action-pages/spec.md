# Capability Delta: action-pages

## MODIFIED Requirements

### Requirement: Мобильный порядок чтения на `/s/{slug}` и чистка избыточных суффиксов маршрутов
When `control-plane` renders `GET /s/{slug}`, it SHALL present the document title and header (`class="tg-spec-head"`) first on narrow screens (`@media (max-width: 1039px)`), followed by a collapsed-by-default native `<details class="tg-toc-mobile">` `"Оглавление"` (`order: 2`), the spec passport in `.tg-aside` (`order: 3`), and the document body wrapper (`class="tg-spec-body-wrap"`, `order: 4`) inside `.tg-split[data-spec-layout]` while serving these CSS rules via the versioned external stylesheet `<link rel="stylesheet" href="/assets/styles.<hash>.css">` and preserving the 2-column `.tg-split` layout on desktop (`>= 1040px`), and across `/inbox`, `/tasks`, `/proposals`, `/p/{id}`, `/t/{id}`, and `/events` it SHALL omit redundant technical route suffixes `(/p)`, `(/t)`, `(/r)` from card/link labels where the destination is already clear while preserving all actual route `href` targets and required test hooks.

#### Scenario: Мобильная разметка `/s/{slug}` выводит заголовок перед свернутым оглавлением и паспортом через внешний CSS, а карточки не содержат лишних суффиксов
- **GIVEN** спецификация `/s/{slug}` с заголовками `# Overview`, `## Architecture`, `### Auth Flow` и `#### Scenario: Token refresh`, открытая задача в `/tasks` с ожидающим согласованием и активная очередь `/inbox`
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, запрашивает подключенный внешний стиль `/assets/styles.<hash>.css`, а также открывает `GET /inbox` и `GET /tasks`
- **THEN** HTML-ответ `/s/{slug}` сохраняет `.tg-split` (`data-spec-layout="true"`), `.tg-aside`, `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, свернутый `<details class="tg-toc-mobile">` `"Оглавление"` без атрибута `open`, кнопку `"Открыть согласование"`, якорь `<h4 id="sec-scenario-token-refresh">` (без включения `h4` и `h1` в `.tg-toc`) и ссылку на версионированный внешний CSS; внешний CSS-ответ содержит `@media (max-width: 1039px)` с правилами мобильного порядка `.tg-spec-head` (`order: 1`) -> `.tg-toc-mobile` (`order: 2`) -> `.tg-split[data-spec-layout] > .tg-aside` (`order: 3`) -> `.tg-spec-body-wrap` (`order: 4`); а карточки `/inbox` и `/tasks` сохраняют рабочие ссылки на `/p/{id}`, `/t/{id}`, `/r/{id}` без избыточных суффиксов `(/p)` и `(/t)` в тексте ссылок.

## ADDED Requirements

### Requirement: Модульная организация SSR-обработчиков страниц в `internal/api` без изменения поведения
`control-plane` SHALL organize pure-Go SSR page handlers in `internal/api` into dedicated per-page source modules (`inbox_page.go` for route registration and `/inbox`, `thread_page.go` for `/t/{task_id}` and `/t/{task_id}/reply`, `tasks_page.go` for `/tasks`, and `specs_page.go` for `/specs`, `/specs/maintainers*`, and `/s/{slug}`) while preserving identical route registration, authentication-before-store-lookup enforcement, audience ACL, CSRF protection, Markdown sanitization, and SSE behavior across all endpoints.

#### Scenario: Разделение обработчиков по файлам сохраняет полную работоспособность `/inbox`, `/t/{id}`, `/tasks`, `/specs` и `/s/{slug}`
- **GIVEN** `control-plane` собран с модульной структурой `internal/api/{inbox_page,thread_page,tasks_page,specs_page}.go` в едином пакете `api`
- **WHEN** выполняются автоматизированные запросы к `GET /`, `GET /inbox`, `GET /t/{task_id}`, `POST /t/{task_id}/reply`, `GET /tasks`, `GET /specs`, `POST /specs/maintainers`, `POST /specs/maintainers/delete` и `GET /s/{slug}` (включая сценарии неавторизованного доступа, ACL `restricted`, CSRF-проверки и `stripDuplicateLeadingH1`)
- **THEN** все маршруты регистрируются через `registerInboxAndThreadHTMLRoutes` и возвращают ожидаемые HTTP-статусы, HTML-разметку, проверки ACL/CSRF и редиректы без регрессий.
