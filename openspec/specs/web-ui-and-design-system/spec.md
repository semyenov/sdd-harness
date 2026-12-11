# Capability: web-ui-and-design-system

Серверный веб-интерфейс и дизайн-система CTX Hub реализуются исключительно на чистом Go SSR с встроенными статическими ассетами, строгим CSP и единой визуальной грамматикой для списковых и детальных страниц. Спецификация фиксирует актуальные инварианты верстки, палитры, компактного хрома, 3-поясных карточек `.tg-ucard` и прогрессивных клиентских взаимодействий.

## Requirements

### Requirement: Чистый Go SSR, строгий CSP и встроенные статические ассеты
Веб-интерфейс CTX Hub MUST рендериться на чистом Go исключительно через типобезопасные `a-h/templ` компоненты (`internal/api/views/`) без использования `html/template` для HTML-страниц, с локально встроенным HTMX (`allowEval=false`, `selfRequestsOnly=true`) и встроенными ассетами `styles.css` и `ui_enhance.js` через `internal/web.AssetRegistry`, без сред выполнения Node.js, Bun, TypeScript или Python. Каталог `internal/api/templates/` MUST NOT содержать legacy-файлов `*.html` и SHALL использоваться только для встроенных статических CSS/JS ассетов. Статические ассеты SHALL раздаваться по content-hashed маршрутам `/assets/<name>.<hash12>.<ext>` с заголовками `ETag`, `Cache-Control: public, max-age=31536000, immutable`, `X-Content-Type-Options: nosniff` и поддержкой `304 Not Modified`. Все HTML-страницы MUST возвращать `Cache-Control: no-store` и строгий заголовок `Content-Security-Policy` (`default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`), не содержать inline-атрибутов `style=""`, внешних URL (`http://`/`https://`), `<img>` и `data:image/`, а неавторизованным запросам отдавать изолированную форму входа (`#login-form`) строго до чтения данных из БД.

#### Scenario: Встроенная файловая система templates не содержит legacy HTML-шаблонов
- **GIVEN** собранный пакет `internal/api` со встроенной `templateFS`
- **WHEN** выполняется проверка файлов в `internal/api/templates/`
- **THEN** в `internal/api/templates/` отсутствует хотя бы один файл с расширением `.html` (`action_page.html`, `review_page.html`, `inbox.html`, `thread.html` удалены), а статические ассеты (`styles.css`, `ui/*.js`, vendored JS) остаются доступными через `AssetRegistry`.

### Requirement: Палитра Warm Stone/Terracotta, режимы Light/Dark и Soft-UI инварианты
Таблица стилей `internal/api/templates/styles.css` MUST определять теплую палитру Stone/Terracotta через CSS-токены для светлой темы (`--bg: #f9f9f8`, `--card: #ffffff`, `--surface: #f1f0ef`, `--accent: #b5522d`) и темной темы (`--bg: #161615`, `--card: #1e1e1c`, `--surface: #262623`, `--accent: #e08a64`), поддерживая переключение `system`/`light`/`dark` через `data-theme` и стартовый `themeBootScript`. Дизайн-система MUST соблюдать Soft-UI инварианты: плоские карточки без тени в состоянии покоя (`box-shadow: none`), нулевое количество направленных левых акцентных полос `border-left` (за исключением `solid transparent`), явный индикатор клавиатурного фокуса `:focus-visible` через `--ring` и единую 4px/8px шкалу вертикального ритма (`--space-1`..`--space-8`).

#### Scenario: Встроенная таблица стилей задает Light/Dark палитру, :focus-visible и не содержит направленных border-left полос
- **GIVEN** запущенный `ctx-serve` с встроенным ресурсом `styles.css`
- **WHEN** клиент загружает `styles.css` и открывает любую авторизованную страницу
- **THEN** таблица стилей содержит токены светлой и темной тем (`:root`, `@media (prefers-color-scheme: dark)`, `:root[data-theme="dark"]`), правила `:focus-visible`, не содержит внешних `@import`/`http://`/`https://` и не содержит правил `border-left` (кроме `solid transparent`).

### Requirement: Компактный трехуровневый хром, унифицированные 32px тулбары и пустые состояния
Веб-интерфейс SHALL использовать компактный трехуровневый хром: липкую однострочную верхнюю навигацию `.tg-topnav` высотой около `42px` (`padding: 6px 20px`, `font-size: 13px`, `flex-wrap: nowrap`) с основными ссылками (`Входящие`, `Задачи`, `Спецификации`, `Агенты`), выпадающим поповером `Еще` (`#tg-more-popover`: `Предложения`, `Архитектура`, `События`, `Команда`), ACL-счетчиками `data-count`, кнопкой `Cmd+K` и меню профиля/темы (`#tg-prefs-popover`). Шапка страницы `.tg-page-head` внутри `main.tg-shell` (`padding-top: var(--space-4)`) MUST ограничивать `h1.tg-title` диапазоном `clamp(21px, 1.8vw, 24px)` и `.tg-subtitle` размером `13px`, а карточка `.tg-ucard` MUST использовать плотные пояса (`7px 16px` в head/foot, `12px 16px` в body; для `.tg-ucard-compact` -- `6px 14px` и `9px 14px`). Все тулбары фильтрации и поиска (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) SHALL иметь единую высоту `32px`, чипы субфильтров (`.tg-subfilter .tg-chip`) -- `26px`, а пустые состояния `.tg-banner.neutral` внутри списковых контейнеров (`#inbox-region`, `#tasks-list-wrap`, `#agents-list-wrap`, `#proposals-region`, `#specs-region`, `#events-region`) SHALL оформляться как структурированные карточки с рамкой `1px dashed var(--border-strong)`.

#### Scenario: Навбар, тулбары, плотные карточки и пустое состояние соответствуют компактным метрикам и ACL счетчиков
- **GIVEN** запущенный `ctx-serve` с пустым списком активных агентов и ограниченной страницей действия для администратора
- **WHEN** обычный участник открывает `/agents`, а затем загружает `styles.css`
- **THEN** `.tg-topnav` задает `padding: 6px 20px;` и не раскрывает в `data-count` скрытую страницу администратора, `.tg-tabs` и `.tg-search-bar input.tg-input` имеют высоту `32px`, `.tg-subfilter .tg-chip` имеет `min-height: 26px`, `.tg-ucard-head` имеет `padding: 7px 16px;`, а пустой `/agents` рендерит `.tg-banner.neutral` внутри `#agents-list-wrap` со стилем пунктирной рамки.

### Requirement: Универсальная 3-поясная система карточек .tg-ucard на всех списковых страницах
Все 7 списковых страниц CTX (`/agents`, `/tasks`, `/inbox`, `/proposals`, `/specs`, `/architecture`, `/events`) MUST рендерить элементы через единую 3-поясную грамматику `.tg-ucard`: заголовочный пояс `.tg-ucard-head` с идентификаторами сущности (`ticket`, `gate`, `type`, `phase`, `slug`, `repo_id`) слева в `.tg-ucard-head-start` и статусным индикатором (`.tg-state-pill` или `.tg-status-inline`) с меткой времени справа в `.tg-ucard-head-end`; тело `.tg-ucard-body` с заголовком и не более чем одним контекстным слотом; и тонированный футер `.tg-ucard-foot` (на всех страницах, кроме компактной ленты `/events`) с метаданными ответственности слева в `.tg-ucard-foot-meta` и действиями справа в `.tg-ucard-foot-actions`. Действия в `.tg-ucard-foot-actions` MUST упорядочиваться слева направо по возрастанию приоритета: деструктивное действие `.tg-btn-ghost-danger` -> вторичная навигация `.secondary` -> единственная крайняя правая основная кнопка CTA, с серверной проверкой ACL и CSRF. Семантические модификаторы `.tg-ucard-warn`, `.tg-ucard-danger`, `.tg-ucard-muted` и `.tg-ucard-compact` SHALL тонировать заголовочный пояс, сохраняя чистый читаемый фон тела карточки.

#### Scenario: Все 7 списковых страниц рендерят единую структуру .tg-ucard без inline-стилей
- **GIVEN** авторизованный пользователь и наполненные сущности (агент, задача, страница действия во входящих, предложение, спецификация, репозиторий и событие)
- **WHEN** пользователь открывает `/agents`, `/tasks`, `/inbox`, `/proposals`, `/specs`, `/architecture` и `/events`
- **THEN** каждая страница рендерит `.tg-ucard`, `.tg-ucard-head`, `.tg-ucard-head-start`, `.tg-ucard-head-end`, `.tg-ucard-body` (и `.tg-ucard-foot` везде, кроме `/events`), а ни одна страница не содержит inline-атрибута `style=""`.

#### Scenario: На /agents и /inbox слоты футера соблюдают приоритет действий и ACL
- **GIVEN** активный агент в состоянии `waiting_human` с задачей и открытой страницей действия с быстрыми опциями ответа
- **WHEN** владелец lease и другой участник открывают `/agents`, а пользователь открывает `/inbox`
- **THEN** на `/agents` для владельца кнопка `Освободить` (`.tg-btn-ghost-danger`) расположена левее `Тред задачи` и крайней правой кнопки `Ответить`, а для другого участника кнопка `Освободить` отсутствует; на `/inbox` форма `.tg-quick-actions` рендерится внутри `.tg-ucard-foot-actions` перед основной кнопкой действия.

### Requirement: Структурированные детальные страницы (/tasks/{id}, /pages/{id}, /reviews/{id}, /specs/{slug}) и управление командой (/team)
Детальные страницы `/tasks/{id}`, `/pages/{id}`, `/reviews/{id}` и `/specs/{slug}` MUST использовать двухколоночный макет `.tg-split` с липким сайдбаром `.tg-aside` (`top: 56px`), в котором карточки `.tg-aside-card` имеют рамку `1px solid var(--border)`, `box-shadow: none` и разделены на `.tg-aside-head` (фон `--surface`) и `.tg-aside-body`. На `/tasks/{id}` блок активного агента (`#task-active-agent`) и карточки документов (`.tg-doc-card.tg-ucard`) MUST использовать пояса `.tg-ucard`, а сообщения треда (`.tg-msg`) -- структурированные `.tg-msg-head`, `.tg-msg-body` и `.tg-msg-foot`. На `/pages/{id}` и `/reviews/{id}` многораздельные документы SHALL переключаться через `.tg-doc-tabs`, варианты выбора рендериться карточками `label.tg-option`/`.tg-opt`, полные SHA-256 и канонические ссылки копироваться кликом через `.tg-copyable`, а после записи ответа на `/pages/{id}` в HTML MUST отсутствовать элементы `<form>`. На `/specs/{slug}` и `/specs` MUST отображаться паспорт спецификации (`.tg-aside-card.tg-spec-passport`) и компактная матрица мейнтейнеров capability (`.tg-maint-table`) с CSRF-защищенными формами назначения и снятия. На `/team` таблица участников `.tg-team-table` SHALL дополняться для администратора панелью создания `.tg-team-add-panel.tg-ucard` с `32px` полями `.tg-team-input` и одноразовым баннером токена (`hx-history="false"`), скрытым от не-администраторов.

#### Scenario: Детальные страницы и /team рендерят структурированный сайдбар, .tg-ucard блоки и соблюдают ACL
- **GIVEN** задача с активным агентом, страницей действия, сообщением в треде, утвержденная спецификация и две сессии (администратор и обычный участник)
- **WHEN** пользователи открывают `/tasks/{id}`, `/pages/{id}`, `/reviews/{id}`, `/specs/{slug}` и `/team`
- **THEN** `/tasks/{id}` рендерит `#task-active-agent` и `.tg-doc-card` через `.tg-ucard-head`/`.tg-ucard-body`/`.tg-ucard-foot` и `.tg-msg-head`/`.tg-msg-body`, все четыре детальные страницы рендерят `.tg-aside-head` и `.tg-aside-body`, на `/team` администратор видит `.tg-team-add-panel.tg-ucard` с `csrf_token`, обычный участник видит `Режим просмотра` без админ-формы, и ни одна страница не содержит `style=""`.

### Requirement: Триаж входящих (/inbox) и SQL-фильтрация задач (/tasks) с HTMX-партиалами
Страница `/inbox` MUST поддерживать вкладки области (`mine`, `waiting`, `all`), субфильтр уровня гейта (`L3`, `L2`, `L1`, `L0`), поиск `q`, фильтр `task_id` и двухзонный триаж: верхнюю зону `#inbox-action-zone` ("Требуют действия сейчас") с быстрыми ответами `.tg-quick-actions` в футере карточки и нижнюю зону `#inbox-background-zone` ("Фон и архив") в компактном приглушенном стиле (`data-ucard="compact-muted"`). Страница `/tasks` MUST рендериться через `a-h/templ` (`internal/api/views/tasks.templ`) и выполнять фильтрацию по статусу (`all`, `active`, `in_review`, `done`) и поисковому запросу `q` на уровне хранилища (`ListTasks`) до формирования карточек, объединяя ACL-видимые счетчики страниц действий и статус активного агента. При запросах HTMX (`HX-Request: true`, `HX-Target: #tasks-list-wrap`) `/tasks` SHALL возвращать компактный HTML-партиал (`TasksListPartial`) с OOB-обновлением `#tasks-tabs` и `#tasks-clear-search`, сохраняя полную работоспособность стандартных HTML-форм (`GET`/`POST`) без JavaScript.

#### Scenario: /inbox разделяет активные решения и фон, а /tasks отдает отфильтрованный HTMX-партиал
- **GIVEN** открытый чекпоинт и уже отвеченная страница во входящих, а также задачи в статусах `in_progress` и `done`
- **WHEN** пользователь открывает `/inbox`, а затем отправляет HTMX-запрос `GET /tasks?status=active&q=SDD` с заголовками `HX-Request: true` и `HX-Target: tasks-list-wrap`
- **THEN** `/inbox` помещает открытый чекпоинт в `#inbox-action-zone`, а отвеченную запись -- в `#inbox-background-zone`; `/tasks` возвращает HTML-фрагмент `#tasks-list-wrap` с OOB-элементами `#tasks-tabs` и `#tasks-clear-search`, строгим CSP и `Cache-Control: no-store`.

### Requirement: Палитра команд Cmd+K, клавиатурная навигация, SSE soft-refresh и адаптивный мобильный навбар
Клиентское прогрессивное улучшение (`internal/api/templates/ui_enhance.js`) MUST предоставлять глобальную палитру команд `<dialog id="tg-cmdk">`, открывающуюся по `Cmd+K`/`Ctrl+K` (и `?`) и запрашивающую ACL-защищенный эндпоинт `GET /api/v1/ui/search` (`Cache-Control: no-store`) с приоритетным элементом входящих (`next_inbox_item`) и сгруппированными результатами. Клавиатурная навигация MUST поддерживать перемещение по карточкам списков (`j`/`k`, `Enter`, `Escape`), фокус поиска (`/`) и двухклавишные переходы `g` + `i` (`/inbox`), `t` (`/tasks`), `a` (`/agents`), `p` (`/proposals`), `s` (`/specs`), `r` (`/architecture`), `e` (`/events`), `m` (`/team`), игнорируя нажатия внутри активных полей ввода. Стрим живых обновлений SSE (`data-stream-epoch`, `data-stream-cursor`, `Recovery-Version: recovery.v1`, координация вкладок через Web Locks API и `BroadcastChannel`) SHALL выполнять мягкое HTMX-обновление списков или отображать тост `#tg-sse-toast` с кнопками `Открыть`, `Обновить` и `Скрыть`. На экранах шириной до `640px` (`@media (max-width: 640px)`) верхняя навигация MUST перестраиваться в компактный мобильный макет с горизонтально прокручиваемым рядом ссылок `.tg-topnav-links` и скрытыми подсказками `.tg-kbd`.

#### Scenario: Палитра Cmd+K, хоткеи навигации, SSE-тост и мобильные медиа-правила доступны в SSR-оболочке
- **GIVEN** авторизованная сессия на `/inbox` и встроенные ассеты `ui_enhance.js` и `styles.css`
- **WHEN** пользователь запрашивает `/inbox`, `/api/v1/ui/search?q=spec`, `ui_enhance.js` и `styles.css`
- **THEN** HTML содержит `<dialog id="tg-cmdk">`, `#tg-sse-toast`, `data-stream-epoch` и `data-stream-cursor`; `/api/v1/ui/search` возвращает JSON с `Cache-Control: no-store` и соблюдением ACL; `ui_enhance.js` содержит карту переходов `g` (`i/t/a/p/s/r/e/m`), обработчики `j`/`k` и заголовок `Recovery-Version: recovery.v1`; `styles.css` содержит `@media (max-width: 640px)` с горизонтальной прокруткой `.tg-topnav-links`.

### Requirement: Bounded TOC scroll inside sticky detail aside
The desktop Table of Contents (`TOCDesktop`) inside the sticky right aside of detail pages (`/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`) MUST scroll its heading list internally within a bounded max-height so the bottom border and last heading of the TOC card are never clipped by the viewport edge.

#### Scenario: Long document TOC renders with internal scroll container
- GIVEN an authenticated user opens a detail page with a multi-heading Table of Contents
- WHEN the page renders `TOCDesktop`
- THEN the TOC list `<ul>` MUST include internal vertical scrolling classes (`overflow-y-auto`) and a bounded `max-h-*` class, and the sticky `<aside>` MUST include bottom padding (`pb-4`)

### Requirement: HTMX Idiomorph DOM morphing for live regions
List and live-refresh regions served by CTX Hub MUST load the vendored `idiomorph-ext.min.js` asset and declare `hx-ext="morph"` on the app shell so HTMX updates preserve focus and scroll state without full DOM replacement flicker.

#### Scenario: Authenticated shell enables Idiomorph extension
- GIVEN an authenticated user loads `/inbox`, `/tasks`, `/specs`, or `/agents`
- WHEN the SSR HTML is returned
- THEN the document MUST include the versioned `idiomorph` script asset and `hx-ext="morph"` on `main.tg-shell`

### Requirement: Unified High-Contrast Tooltip System With Keyboard Hints
The CTX Hub Web UI MUST provide a single floating tooltip layer (`#tg-tooltip`) with high-contrast light/dark styling, a directional pointer arrow, optional keyboard shortcut pills (`data-tooltip-kbd`), hover-delay smoothing, and automatic promotion of native `title` attributes so tooltips are consistent and never clipped by `overflow: hidden` containers.

#### Scenario: Interactive controls render custom tooltip attributes
- GIVEN an authenticated user loads `/inbox`, `/tasks`, `/agents`, or `/architecture`
- WHEN the SSR HTML and `ui_enhance.js` are served
- THEN header controls, sidebar actions, and C4 zoom controls MUST include `data-tooltip` attributes and `ui_enhance.js` MUST support `data-tooltip-kbd` rendering and `data-placement` flipping without inline event handlers.

### Requirement: Unified Proposal Detail Page
CTX Hub MUST serve an authenticated 2-column detail page at `GET /proposals/{id}` matching `/tasks/{id}` and `/specs/{slug}` with full rendered Markdown content, table of contents, and a right-hand Passport card displaying status, kind, author, SHA-256, and approval controls.

#### Scenario: Authenticated user opens a proposal detail page
- GIVEN an existing proposal in CTX Hub
- WHEN an authenticated user requests `GET /proposals/{id}`
- THEN CTX Hub MUST return HTTP 200 HTML containing the proposal title, rendered Markdown body, Passport sidebar metadata, and breadcrumb navigation back to `/proposals`.

### Requirement: Uniform Tasks and Proposals List and Detail Chrome
`/tasks`, `/proposals`, `/tasks/{id}`, and `/proposals/{id}` MUST share uniform `h-8` filter tab heights, centered zero-states without `border-dashed`, single top-bar breadcrumbs, and consistent right-sidebar passport dividers and copy-link actions.

#### Scenario: Tasks and proposals render uniform chrome
- GIVEN an authenticated user opens `/tasks`, `/proposals`, `/tasks/{id}`, or `/proposals/{id}`
- WHEN the SSR HTML is rendered
- THEN filter tabs MUST use `h-8`, empty states MUST use the centered zero-state without `border-dashed`, and detail sidebars MUST include the `Скопировать ссылку` action.

### Requirement: Canonical Full URLs for All Web UI Detail Pages
All browser-facing detail pages MUST use unified hierarchical canonical resource URLs (`/<project>/tasks/{key_or_id}`, `/<project>/<repo>/specs/{slug}`, `/<project>/<repo>/specs/{slug}/revisions/{rev}`, `/<project>/pages/{id}`, `/<project>/reviews/{key_or_id}`, `/<project>/proposals/{id}`, `/<project>/adrs/{id}`, `/<project>/<repo>/adrs/{id}`, and `/specs/{slug}` / `/specs/{slug}/revisions/{rev}` for global repo-less specs). Legacy flat detail routes (`/tasks/{id_or_ticket}`, `/specs/{slug_or_uuid}`, `/pages/{id}`, `/reviews/{id}`, `/proposals/{id}`, `/adrs/{id}`) MUST provide `302 Found` canonical redirection (or disambiguation when ambiguous), and legacy single-letter short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST NOT be registered on the router.

#### Scenario: Hierarchical detail routes serve 200 OK while legacy flat routes redirect 302 and single-letter routes return 404
- **GIVEN** an authenticated user and project `payments` with repository `payments/ledger` and entities (task `SDD-25`, spec `checkout-api`, action page, review, proposal, ADR)
- **WHEN** the user requests the hierarchical detail routes, the legacy flat detail routes, and removed legacy single-letter routes (`/t/some-task-id`, `/s/some-spec-slug`, `/p/some-page-id`, `/r/some-review-id`)
- **THEN** the hierarchical detail routes respond with `200 OK`, the legacy flat detail routes respond with `302 Found` pointing to the canonical hierarchical paths, and the removed legacy single-letter routes respond with `404 Not Found`.

### Requirement: Styled HTML Error Pages for Browser Routes
The Web UI SHALL render styled, theme-aware, CSP-compliant HTML error pages for HTTP 4xx and 5xx errors on browser routes (including structurally unknown or reserved routes, authenticated requests to missing projects/repositories/resources, forbidden actions, method not allowed, and server errors), while preserving the exact HTTP status code. To prevent an unauthenticated project/repository existence oracle, unauthenticated HTML requests to syntactically valid, non-reserved `/{project}` and `/{project}/{repo}` paths MUST render the isolated login form (`#login-form`) strictly before querying the database, while structurally invalid/reserved paths return `404` HTML immediately and `/api/...` or `Accept: application/json` clients receive `404` JSON.

#### Scenario: Structurally unknown or reserved browser routes and authenticated unknown projects return styled 404 HTML
- **GIVEN** a running CTX Hub server with project `payments`
- **WHEN** an unauthenticated browser requests `/nonexistent/unknown/path`, `/inbox/nonexistent`, and `/t/some-task-id/reply`, an authenticated browser requests `/nonexistent` and `/t/some-task-id`, and an unauthenticated browser requests `/payments` vs `/nonexistent`
- **THEN** the structurally unknown/reserved routes and authenticated unknown project/legacy-short routes return `404` styled Russian HTML with strict CSP and zero inline `style=""`, while unauthenticated HTML requests to `/payments` and `/nonexistent` both render `#login-form` identically without leaking project existence.

#### Scenario: API routes and Accept application/json requests to missing browser paths return 404 JSON
- **GIVEN** a running CTX Hub server
- **WHEN** a client requests `/api/v1/does-not-exist`, `/api/tasks`, or `/nonexistent` with `Accept: application/json`
- **THEN** every request responds with HTTP status `404` and a JSON `Content-Type` (`application/problem+json` or `application/json`) containing valid JSON rather than HTML.

### Requirement: Единая хронологическая лента чата в `/tasks/{id}` с компактными чекпоинтами
Страница задачи `/tasks/{id}` MUST отображать документы/чекпоинты (`ActionPage`) и сообщения переписки (`TaskMessage`) в единой хронологической ленте чата `#task-messages`, отсортированной по `CreatedAt` по возрастанию. Чекпоинты MUST рендериться как компактные чат-элементы с бейджем уровня гейта (`L0`–`L3`), автором и бейджем роли/агента, временем, заголовком, статусом ответа, одной строкой итога решения (если ответ записан или чекпоинт закрыт) и прямой ссылкой `Открыть ->` на `/pages/{id}`, без инлайн-раскрытия полного текста документа в треде. Вкладки `Все` (`view=all`), `Документы и решения` (`view=docs`) и `Переписка` (`view=messages`) MUST фильтровать эту единую ленту с сохранением ACL и строгого CSP.

#### Scenario: Хронологический порядок сообщений и чекпоинтов в view=all
- **GIVEN** в задаче есть сообщение `M1` (T+1m), чекпоинт `P1` (T+2m) и сообщение `M2` (T+3m)
- **WHEN** пользователь открывает `/tasks/{id}` (`view=all`)
- **THEN** в единой ленте `#task-messages` элементы идут строго в порядке `M1`, `P1`, `M2`
- **AND** карточка `P1` содержит бейдж уровня гейта, автора, статус, ссылку `Открыть ->` на `/pages/{id}` и не содержит инлайн-раскрытия полного текста документа

#### Scenario: Фильтрация единой ленты по вкладкам view=docs и view=messages
- **GIVEN** в задаче есть видимые чекпоинты, зафиксированное решение (`decision_note`) и обычные сообщения переписки
- **WHEN** пользователь открывает `/tasks/{id}?view=docs`
- **THEN** лента отображает чекпоинты и зафиксированные решения и не отображает обычные вопросы переписки
- **WHEN** пользователь открывает `/tasks/{id}?view=messages`
- **THEN** лента отображает только сообщения переписки и не отображает карточки чекпоинтов или передачи задачи

### Requirement: Fast triage navigation and inline decisions for proposals

The `/proposals` list and `/proposals/{id}` detail page SHALL support direct navigation into decision-making and inline approval/rejection for `pending` proposals without requiring an intermediate action page creation step.

#### Scenario: Pending proposal title in /proposals links directly to open decision page
- **WHEN** an authenticated user views `/proposals` and a `pending` proposal has an open approval action page `/pages/{page_id}`
- **THEN** the proposal title link points directly to `/pages/{page_id}`.

#### Scenario: Pending proposal title in /proposals links to inline decision anchor when no action page exists
- **WHEN** an authenticated user views `/proposals` and a `pending` proposal does not have an open approval action page
- **THEN** the proposal title link points to `/proposals/{id}#decision`.

#### Scenario: Approved or rejected proposal title in /proposals links to detail page
- **WHEN** an authenticated user views `/proposals` and a proposal has status `approved` or `rejected`
- **THEN** the proposal title link points to `/proposals/{id}`.

#### Scenario: Inline approve from /proposals or /proposals/{id} succeeds with valid CSRF and SHA-256
- **WHEN** an admin with a valid cookie session submits `POST /proposals/{id}/approve` with matching `csrf_token` and `blob_sha256`
- **THEN** the server approves the proposal via `approveProposalCore` and redirects (`303 See Other`) to the requested safe local `/proposals` or `/proposals/{id}` URL.

#### Scenario: Inline reject from /proposals/{id} succeeds with valid CSRF and SHA-256
- **WHEN** an admin with a valid cookie session submits `POST /proposals/{id}/reject` with matching `csrf_token`, `blob_sha256`, and optional `reason`
- **THEN** the server rejects the proposal via `rejectProposalCore` and redirects (`303 See Other`) to `/proposals/{id}`.

#### Scenario: Inline approve rejects mismatched SHA-256 or invalid CSRF
- **WHEN** a client submits `POST /proposals/{id}/approve` with an invalid `csrf_token` or mismatched `blob_sha256`
- **THEN** the server returns `403 Forbidden` for invalid CSRF or `409 Conflict` for mismatched `blob_sha256` and leaves the proposal unchanged.

### Requirement: Единая 5-цветная семантическая матрица бейджей и индикаторов Web UI
Все бейджи, статусы, точки и индикаторы на страницах Web UI (`/inbox`, `/tasks`, `/tasks/{id}`, `/pages/{id}`, `/proposals`, `/proposals/{id}`, `/specs`, `/specs/{slug}`, `/agents`, `/events`, `/team`, а также в навигации) MUST следовать единой 5-цветной семантической матрице (один смысл = один цвет на всех страницах, максимум 1-2 цветных акцента на строку):
1. **Neutral (`bg-surface text-muted border-border`):** `L0 · Инфо`, обычные реплики (`reply`), `Участник`, `SHA-256`, `#Seq`, архивные/закрытые элементы, тип предложения (`note`/`decision`/`spec_delta` в списках).
2. **Terracotta (`bg-accent-soft text-accent border-accent-border`):** главные CTA-кнопки, бейдж/аватар `AI / Агент`, `L1 · Уточнение` (вопрос/поручение), активный пункт меню.
3. **Amber (`bg-warn-bg text-warn-text border-warn-border` / `bg-warn-dot`):** `L2 · Чекпоинт`, `Ожидает решения` / `Pending` / `На ревью`, `Устарело (Stale)`, `Needs Attention`.
4. **Emerald (`bg-ok-bg text-ok-text border-ok-border` / `bg-ok-dot`):** `Утверждено` / `Approved` / `Ответ записан` / `Завершена`, `● Работает` (активный агент), `healthy`.
5. **Crimson (`bg-danger-bg text-danger border-danger-border` / `bg-danger`):** `L3 · Эскалация`, `Отклонено` / `Rejected`, `Конфликт` worktree, `Без связи`, ошибки `4xx/5xx`.

#### Scenario: Бейджи и индикаторы на списковых и детальных страницах используют единую 5-цветную матрицу без нарушения CSP
- **GIVEN** авторизованный пользователь и наполненные сущности (входящие `L0`–`L3`, задачи, предложения в статусах `pending`/`approved`/`rejected`, спецификации, агенты в состояниях `working`/`waiting_human`/`offline`, события, участники команды)
- **WHEN** пользователь открывает `/inbox`, `/tasks`, `/tasks/{id}`, `/pages/{id}`, `/proposals`, `/proposals/{id}`, `/specs`, `/specs/{slug}`, `/agents`, `/events` и `/team`
- **THEN** каждый статус, уровень гейта, тип роли и индикатор состояния использует токены своей семантической группы (`surface/muted`, `accent-soft/accent`, `warn-bg/warn-text`, `ok-bg/ok-text`, `danger-bg/danger`), тип предложения в списках рендерится в Neutral, а HTML не содержит inline `style=""` или внешних `http://` ссылок.

### Requirement: Пользовательский таймлайн (/timeline) с группировкой по времени и фильтром Важное | Всё
Веб-интерфейс CTX Hub MUST предоставлять отдельный SSR-раздел `GET /timeline` и пункт «Таймлайн» с иконкой Lucide (`Activity`) и хоткеем `g l` в левой навигации. Обработчик `GET /timeline` MUST выполнять аутентификацию строго до чтения событий из БД, фильтровать события по ACL через `canActorSeeEvent` и соблюдать строгий CSP без inline-атрибутов `style=""` и ссылок `http://`.

Таймлайн MUST группировать события по времени относительно текущего момента в 5 секций: `Сейчас` (<10 минут), `Последний час` (от 10 до 60 минут), `Сегодня`, `Вчера` и `Ранее`, отображая вертикальную линию-нить слева и цветные узлы по 5-цветной матрице (`ok`, `warn`, `accent`, `danger`, `neutral`).

Таймлайн MUST поддерживать фильтр `Важное | Всё` (`?mode=important` по умолчанию и `?mode=all`): в режиме `Важное` скрывается технический шум (`git.doc_updated`, `source.synced`, `context.updated`, `admission.recorded`, `task.pins_updated`, L0-переходы), оставляя решения, чекпоинты, предложения, вопросы и вехи задач; в режиме `Всё` отображается полная картина со схлопыванием подряд идущих однотипных системных событий. Каждый узел таймлайна, связанный с сущностью, SHALL вести в 1 клик на канонический URL (`/tasks/{id}`, `/pages/{id}`, `/proposals/{id}` или `/proposals`, `/specs/{slug}`, `/reviews/{id}`).

#### Scenario: Авторизованный пользователь открывает /timeline в режиме Важное по умолчанию
- **GIVEN** в системе записаны важные события (решение, чекпоинт, предложение, задача) и технический шум (`context.updated`, `admission.recorded`, `git.doc_updated`) в разные интервалы времени (`Сейчас`, `Последний час`, `Сегодня`, `Вчера`, `Ранее`)
- **WHEN** авторизованный пользователь запрашивает `GET /timeline`
- **THEN** ответ возвращает `200 OK` со строгим CSP без inline `style=` и `http://`, левая навигация содержит активный пункт «Таймлайн» (`href="/timeline"`), события сгруппированы по временным секциям, узлы окрашены по 5-цветной матрице и ведут на канонические URL, а технический шум скрыт.

#### Scenario: Переключение в режим Всё показывает системные события и схлопывает однотипные серии
- **GIVEN** в системе записаны подряд идущие однотипные системные события (`context.updated`) и важные события
- **WHEN** авторизованный пользователь запрашивает `GET /timeline?mode=all`
- **THEN** ответ возвращает `200 OK`, отображает и важные, и системные события, а подряд идущие однотипные системные события схлопнуты в один узел с индикатором количества.

#### Scenario: Неавторизованный запрос к /timeline изолирован формой входа
- **GIVEN** запущенный `ctx-serve` с событиями в БД
- **WHEN** неавторизованный клиент запрашивает `GET /timeline`
- **THEN** ответ возвращает форму входа `#login-form` без раскрытия событий таймлайна.

### Requirement: Унифицированный Avatar, тумблеры Switch и группа «Действия» в палитре Cmd+K
Веб-интерфейс CTX Hub MUST использовать единую визуальную грамматику аватаров (`data-avatar-variant`) в `nav.templ`, `team.html`, `thread.html` и `action_page.html`: вариант `human` (инициалы, Neutral `bg-surface text-text-strong border-border`), вариант `agent` (`AI`, Terracotta `bg-accent-soft text-accent border-accent-border`) и вариант `system` (`L0`, Neutral `bg-surface text-muted border-border`). Переключатель фоновых уведомлений в центре уведомлений (`#tg-notif-push-toggle`) и переключатель «Уведомить» в форме ответа треда (`#reply-kind`) MUST рендериться как доступные тумблеры (`role="switch"`) на классах Tailwind v4 без inline-атрибутов `style=""` и внешних `http://` ссылок. Палитра `Cmd+K` в `ui_enhance.js` MUST отображать группу «Действия» (при пустом запросе и при фильтрации по русским и английским ключевым словам) с быстрыми командами: «Сменить тему (светлая / тёмная / система)» (циклическое переключение темы), «Открыть Таймлайн» (`/timeline`), «Открыть Входящие» (`/inbox`) и «Открыть Предложения» (`/proposals`).

#### Scenario: Унифицированный Avatar рендерится в вариантах human, agent и system без inline-стилей
- **GIVEN** SSR-представления `nav.templ`, `team.html`, `thread.html` и `action_page.html`
- **WHEN** рендерятся аватары человека, агента и системного сообщения `L0`
- **THEN** `human` использует `bg-surface text-text-strong border-border` с инициалами, `agent` использует `bg-accent-soft text-accent border-accent-border` с подписью `AI`, `system` использует `bg-surface text-muted border-border` с подписью `L0`, а HTML не содержит inline `style=""` или `http://`.

#### Scenario: Переключатели Push и Уведомить рендерятся как доступные тумблеры Switch
- **GIVEN** авторизованная страница с центром уведомлений (`nav.templ`) и страница треда задачи с формой ответа (`thread.html`)
- **WHEN** рендерятся элементы `#tg-notif-push-toggle` и `#reply-kind`
- **THEN** оба элемента имеют `role="switch"`, используют классы Tailwind v4 без inline `style=""`, а `ui_enhance.js` синхронизирует `aria-checked` для `#tg-notif-push-toggle`.

#### Scenario: Палитра Cmd+K содержит группу «Действия» с быстрыми командами и двуязычной фильтрацией
- **GIVEN** встроенный скрипт `internal/api/templates/ui_enhance.js`
- **WHEN** пользователь открывает палитру `Cmd+K` с пустым запросом или вводит ключевые слова на русском/английском языке
- **THEN** отображается группа «Действия» с командами «Сменить тему (светлая / тёмная / система)», «Открыть Таймлайн» (`/timeline`), «Открыть Входящие» (`/inbox`) и «Открыть Предложения» (`/proposals`).

### Requirement: Universal ActiveScope resolution for org/repo and project:<namespace>

`resolveActiveRepo` and `repoScopeResolver` MUST resolve the active operational scope using the priority order `?repo=` query parameter > `ctx_repo` cookie > empty (unscoped), supporting both repository scopes (`<org>/<repo>` or `<repo>`) and project namespace scopes (`project:<namespace>`) without hardcoding any specific repository or project names.

#### Scenario: Explicit query parameter overrides ctx_repo cookie
- **GIVEN** an HTTP request with cookie `ctx_repo=org-a/repo-a` and query parameter `?repo=org-b/repo-b`
- **WHEN** the active scope is resolved
- **THEN** the active scope is `org-b/repo-b`

#### Scenario: Project namespace scope matches repositories belonging to that project
- **GIVEN** repositories `org-a/repo-a` (with `project_id: alpha`) and `org-b/repo-b` (with `project_id: beta`)
- **WHEN** the active scope is `project:alpha`
- **THEN** entities belonging to `org-a/repo-a` or `project_id: alpha` match the active scope, and entities belonging to `org-b/repo-b` or `project_id: beta` do not match

#### Scenario: Explicit all scope disables filtering
- **GIVEN** an HTTP request with cookie `ctx_repo=org-a/repo-a` and query parameter `?repo=all`
- **WHEN** the active scope is resolved
- **THEN** the active scope is empty and entities from all repositories and projects match

### Requirement: Scope-filtered SSE stream on GET /api/v1/events

`GET /api/v1/events` MUST filter emitted SSE events by the caller's active `ctx_repo` / `?repo=` scope (supporting `<org>/<repo>` and `project:<namespace>`). When a scope is active, events belonging to another repository or project MUST NOT be emitted to the stream, while the server cursor MUST still advance past skipped events without breaking `recovery.v1` epoch or retention boundary checks. When no scope is set, all ACL-permitted events MUST continue to be emitted.

#### Scenario: Scoped SSE stream excludes events from another repository
- **GIVEN** events exist for `org-a/repo-a` and `org-b/repo-b`
- **WHEN** a client requests `GET /api/v1/events?once=true&repo=org-a/repo-a` (or sends cookie `ctx_repo=org-a/repo-a`)
- **THEN** the SSE stream emits only events matching `org-a/repo-a` and omits events from `org-b/repo-b`

#### Scenario: Scoped SSE stream supports project namespace filtering
- **GIVEN** events exist for `project:alpha` (`org-a/repo-a`) and `project:beta` (`org-b/repo-b`)
- **WHEN** a client requests `GET /api/v1/events?once=true&repo=project:alpha`
- **THEN** the SSE stream emits only events matching `project:alpha` and omits events from `project:beta`

#### Scenario: Unscoped SSE stream preserves unfiltered behavior for daemons
- **GIVEN** events exist for `org-a/repo-a` and `org-b/repo-b`
- **WHEN** a client requests `GET /api/v1/events?once=true` without `?repo=` or `ctx_repo`
- **THEN** the SSE stream emits ACL-permitted events from both repositories

### Requirement: Scope-isolated BroadcastChannel and SSE refresh in 30_sse_refresh.js

`internal/api/templates/ui/30_sse_refresh.js` MUST bind its SSE subscription URL, Web Lock name, and `BroadcastChannel` channel/payload to the active scope (`org/repo`, `project:<namespace>`, or `all`) so that events from another repository or project never trigger soft-refreshes, counter updates, or toast notifications in a tab scoped to a different repository or project.

`internal/api/templates/ui/30_sse_refresh.js` MUST NOT cache a top-level reference to `main[data-stream-epoch]` or `#ctx-sse-toast` across HTMX body swaps. Instead, `resolveActiveScope` and SSE lifecycle reconciliation MUST query the live DOM (`document.querySelector("main[data-stream-epoch]")` and `document.getElementById("ctx-sse-toast")`) on initial load and on `document`-level `htmx:afterSwap` and `htmx:historyRestore` events:
- When `hx-boost` navigation or history restoration changes the active scope (`?repo=` or live `data-active-scope`) or `data-stream-epoch`, the controller MUST abort any in-flight SSE stream, increment a stream generation counter so superseded in-flight reads/locks/retries are ignored, close the previous `BroadcastChannel`, open a new `BroadcastChannel("sdd-sse-v1:" + scopeKey)`, and start leader election and `/api/v1/events` subscription for the new scope and epoch.
- When a swap preserves the same `scopeKey` and `epoch`, the controller MUST keep the active SSE stream and `BroadcastChannel` alive without reconnect churn, advancing `cursor` if the live `<main>` carries a higher `data-stream-cursor`.
- When a swapped page has no live `main[data-stream-epoch]` or `#ctx-sse-toast`, the controller MUST safely abort any active SSE stream and close any open `BroadcastChannel` without throwing exceptions or polling a stale scope.

#### Scenario: BroadcastChannel isolates tabs with different active scopes
- **GIVEN** Tab A is rendered with active scope `org-a/repo-a` and Tab B is rendered with active scope `org-b/repo-b`
- **WHEN** an SSE event arrives in Tab B for `org-b/repo-b` and is broadcast on its `BroadcastChannel`
- **THEN** Tab A does not receive or process the broadcast and does not trigger a soft-refresh or toast

#### Scenario: SSE client propagates active scope to /api/v1/events
- **GIVEN** a page rendered with active scope `project:alpha`
- **WHEN** `30_sse_refresh.js` opens the SSE connection
- **THEN** the request URL includes `repo=project%3Aalpha` (in addition to cursor parameters)

#### Scenario: Live mainEl resolution and SSE scope reconciliation after hx-boost navigation
- **GIVEN** an authenticated page initially loaded with `main[data-stream-epoch]` scoped to `org-a/repo-a` and sidebar navigation using `hx-boost="true"`
- **WHEN** an `hx-boost` transition replaces `<body>` with a new `main[data-stream-epoch]` scoped to `org-b/repo-b` (or `all`) and dispatches `htmx:afterSwap`
- **THEN** `30_sse_refresh.js` reads `data-active-scope`, `data-stream-epoch`, and `data-stream-cursor` from the live `<main>` element instead of a detached initial reference
- **AND** it aborts the previous stream, closes the old `BroadcastChannel`, opens `BroadcastChannel("sdd-sse-v1:" + scopeKey)` for the new scope, and subscribes `/api/v1/events` and `navigator.locks` to the new scope.

#### Scenario: Same-scope hx-boost navigation keeps existing SSE stream without reconnect churn
- **GIVEN** an active SSE stream and `BroadcastChannel` already initialized for scope `org-a/repo-a` and epoch `e1`
- **WHEN** `hx-boost` swaps `<body>` (or HTMX performs a partial swap) whose live `main[data-stream-epoch]` keeps the same `scopeKey` and `epoch` with a newer `data-stream-cursor`
- **THEN** `30_sse_refresh.js` advances `cursor` to the newer value and preserves the existing SSE connection and `BroadcastChannel` without aborting or re-creating them.

#### Scenario: History restore reconciles SSE stream from restored DOM
- **GIVEN** a user navigated across scopes via `hx-boost` and triggers browser Back/Forward navigation
- **WHEN** HTMX dispatches `htmx:historyRestore` on `document`
- **THEN** `30_sse_refresh.js` reconciles `activeScope`, `scopeKey`, `epoch`, `cursor`, `BroadcastChannel`, and the SSE stream from the restored live `main[data-stream-epoch]`.

#### Scenario: Missing stream main element after swap halts SSE cleanly without errors
- **GIVEN** an active SSE stream running on an authenticated page
- **WHEN** an HTMX swap replaces `<body>` with a page lacking `main[data-stream-epoch]` or `#ctx-sse-toast` (for example, a standalone error or login view)
- **THEN** `30_sse_refresh.js` aborts the active stream, closes any open `BroadcastChannel`, and completes reconciliation without throwing runtime errors or keeping stale polling active.

#### Scenario: Stale in-flight SSE response from superseded scope is ignored
- **GIVEN** an in-flight SSE `fetch` reader or pending `navigator.locks` callback started under stream generation `G1` for `org-a/repo-a`
- **WHEN** an `hx-boost` scope change advances the stream generation to `G2` for `org-b/repo-b` before the `G1` promise settles
- **THEN** the `G1` handler exits without mutating `cursor`, invoking `notifyUpdate`, altering `streamHalted`, or scheduling a retry timer for the superseded scope.

### Requirement: Scope-aware UI global search on GET /api/v1/ui/search

`GET /api/v1/ui/search` (Cmd+K) MUST respect the active `ctx_repo` / `?repo=` scope (supporting `<org>/<repo>` and `project:<namespace>`) for `next_inbox_item` and all returned search groups, in addition to existing actor ACL enforcement.

#### Scenario: Cmd+K search returns only items in active repository scope
- **GIVEN** tasks and proposals matching query `"deploy"` exist in both `org-a/repo-a` and `org-b/repo-b`
- **WHEN** an authenticated actor calls `GET /api/v1/ui/search?q=deploy` with cookie `ctx_repo=org-a/repo-a` (or `?repo=org-a/repo-a`)
- **THEN** `next_inbox_item` and every group in the response contain only items belonging to `org-a/repo-a`

#### Scenario: Cmd+K search respects project namespace scope
- **GIVEN** tasks matching query `"audit"` exist in `project:alpha` and `project:beta`
- **WHEN** an authenticated actor calls `GET /api/v1/ui/search?q=audit&repo=project:alpha`
- **THEN** the response contains only items belonging to `project:alpha`

### Requirement: Scope-aware UI notifications on GET /api/v1/ui/notifications

`GET /api/v1/ui/notifications` and `POST /api/v1/ui/notifications/read-all` MUST respect the active `ctx_repo` / `?repo=` scope so that notification items and `unread_count` reflect only the active repository or project.

#### Scenario: Notification list and unread count are filtered by active scope
- **GIVEN** an actor has 1 unread notification in `org-a/repo-a` and 2 unread notifications in `org-b/repo-b`
- **WHEN** the actor calls `GET /api/v1/ui/notifications` with cookie `ctx_repo=org-a/repo-a`
- **THEN** `unread_count` is `1` and `items` contains only the notification from `org-a/repo-a`

### Requirement: Scope-aware decision queue in resolveDecisionQueue

`resolveDecisionQueue` (used by `/pages/{id}` and `/reviews/{id}`) MUST respect the active `ctx_repo` / `?repo=` scope so that `NextURL`, `NextTitle`, and `Remaining` only include actionable decisions from the active repository or project.

#### Scenario: Decision queue on /pages/{id} skips decisions from other repositories
- **GIVEN** an actor has open action pages in `org-a/repo-a` (`page-a1`, `page-a2`) and in `org-b/repo-b` (`page-b1`)
- **WHEN** `resolveDecisionQueue` is evaluated while viewing `page-a1` with active scope `org-a/repo-a`
- **THEN** `Remaining` is `1` and `NextURL` points to `page-a2`, excluding `page-b1`

#### Scenario: Decision queue on /reviews/{id} respects project namespace scope
- **GIVEN** an admin has pending reviews in `project:alpha` and `project:beta`
- **WHEN** `resolveDecisionQueue` is evaluated with active scope `project:alpha`
- **THEN** only pending reviews and open action pages in `project:alpha` are counted and linked

### Requirement: Accurate org/repo extraction in extractRepoFromPath

`extractRepoFromPath` MUST preserve two-segment `<org>/<repo>` identifiers when parsing `repos/<org>/<repo>/...` paths instead of truncating at the first slash after `repos/`.

#### Scenario: Two-segment org/repo path is preserved
- **GIVEN** a canonical path `viking://resources/repos/org-a/repo-a/specs/auth/spec.md`
- **WHEN** `extractRepoFromPath` is called
- **THEN** it returns `org-a/repo-a`

#### Scenario: Single-segment repo path continues to work
- **GIVEN** a canonical path `viking://resources/repos/solo-repo/specs/auth/spec.md`
- **WHEN** `extractRepoFromPath` is called
- **THEN** it returns `solo-repo`

### Requirement: Explicit proposal attribution without title substring matching

`ProposalRepo` MUST NOT perform substring matching against `ProposalRecord.Title`. Proposal scope attribution MUST use explicit task-to-repository links, explicit `repo_name` / `project_id` metadata, or canonical `SpecID` path extraction.

#### Scenario: Proposal title mentioning another repo does not misattribute scope
- **GIVEN** known repositories `org-a/repo-a` and `org-b/repo-b`, and a proposal with `repo_name: "org-a/repo-a"` (or linked to a task in `org-a/repo-a`) whose title is `"Sync contract with repo-b"`
- **WHEN** `ProposalRepo` and `MatchesProposal` are evaluated
- **THEN** the proposal is attributed to `org-a/repo-a` and does NOT match `org-b/repo-b`

#### Scenario: Unlinked proposal without explicit repo_name/project_id or canonical SpecID is not matched by title substring
- **GIVEN** a known repository `org-b/repo-b` and a proposal with empty `TaskUUID`, empty `repo_name`, empty `project_id`, non-repo `SpecID`, and title `"Notes about repo-b"`
- **WHEN** `ProposalRepo` is called
- **THEN** it returns `""` and `MatchesProposal` returns `false` for active scope `org-b/repo-b`

### Requirement: Unified Activity Hub Navigation and In-Page Tabs
`TopNav` in `internal/api/views/nav.templ` SHALL consolidate `/timeline` and `/events` into a single sidebar navigation link labeled "Активность" pointing to `/timeline` (highlighted for both `active == "timeline"` and `active == "events"`), and SHALL NOT render a separate `/events` sidebar link. Both `/timeline` (`TimelinePage`) and `/events` (`EventsPage`) SHALL remain accessible and SHALL render a unified in-page tab switcher with "Вехи и решения" (`/timeline`) and "Аудит-лог" (`/events`).

#### Scenario: Sidebar renders single Activity link and both pages render Activity Hub tabs
- **GIVEN** an authenticated user
- **WHEN** the user requests `GET /timeline` and `GET /events`
- **THEN** both responses return `200 OK`, the sidebar contains a single "Активность" link to `/timeline` (active on both pages) without a separate `/events` sidebar item, and both pages render the Activity Hub tab switcher containing "Вехи и решения" (`/timeline`) and "Аудит-лог" (`/events`).

### Requirement: Unused templUI Component and Script Removal
`internal/api/views/ui/` SHALL retain only `templUI` component packages that are imported by the application (`badge`, `button`, `card`, `icon`, `input`) and SHALL NOT keep dead, unimported `templUI` packages or their unused JS assets in `internal/api/templates/ui/`.

#### Scenario: Only used templUI packages and active JS assets remain
- **GIVEN** the cleaned-up repository
- **WHEN** `go build ./...` and `go test -race ./internal/api/...` are executed
- **THEN** the build and tests succeed cleanly, `internal/api/views/ui/` contains only the used component packages (`badge`, `button`, `card`, `icon`, `input`), and `internal/api/templates/ui/` preserves `00_core.js`..`99_boot.js` and `input*.js` without dead component scripts.

### Requirement: Typed Templ Rendering for /inbox
`GET /inbox` SHALL be rendered via `views.InboxPage` in `internal/api/views/inbox.templ` on top of `BaseLayout` and `views/ui` primitives (`card`, `badge`, `button`), preserving all triage DOM IDs, `data-*` attributes, two-zone layout (`#inbox-action-zone` and `#inbox-background-zone`), quick-respond forms, split preview aside (`#inbox-split-preview`), keyboard help dialog (`#inbox-kbd-help`), HTMX partial swap attributes, and SSE stream attributes (`data-stream-epoch`, `data-stream-cursor`, `data-active-scope`).

#### Scenario: Authenticated user loads /inbox rendered by templ
- **GIVEN** an authenticated user with inbox items across action and background zones
- **WHEN** the user requests `GET /inbox`
- **THEN** the response returns `200 OK` rendered by `views.InboxPage` within `BaseLayout`, containing `#inbox-region`, `#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-triage-layout`, `#inbox-split-preview`, `#inbox-kbd-help`, and all `data-inbox-*`, HTMX, and SSE attributes expected by existing triage and repo-isolation tests.

### Requirement: Typed Templ Rendering for /tasks/{id}
`GET /tasks/{id}` (and validation error re-renders on `POST /tasks/{id}/reply`) SHALL be rendered via `views.ThreadPage` in `internal/api/views/thread.templ` on top of `BaseLayout` and `views/ui` primitives (`card`, `badge`, `button`), preserving all task thread DOM IDs (`#task-live-region`, `#task-view-tabs`, `#task-status-header`, `#task-next-action`, `#task-handoffs`, `#task-messages`, `#reply-box`, `#task-active-agent`, `#task-subscriptions`), `data-*` attributes, tab switching with HTMX partial swap attributes, reply/handoff/subscription forms, and SSE stream attributes (`data-stream-epoch`, `data-stream-cursor`, `data-active-scope`).

#### Scenario: Authenticated user loads /tasks/{id} rendered by templ
- **GIVEN** an authenticated user viewing an accessible task with timeline items, handoffs, active agents, and subscriptions
- **WHEN** the user requests `GET /tasks/{id}`
- **THEN** the response returns `200 OK` rendered by `views.ThreadPage` within `BaseLayout`, containing `#task-live-region`, `#task-view-tabs`, `#task-status-header`, `#task-messages`, `#reply-box`, `#task-subscriptions`, and all `data-*`, HTMX, and SSE attributes expected by existing thread and workspace tests.

### Requirement: Semantic templUI Token Bridge
`internal/api/ui/input.css` SHALL define shadcn/`templUI` semantic color tokens in `@theme` mapped to the CTX palette variables (`--color-primary`, `--color-primary-foreground`, `--color-secondary`, `--color-secondary-foreground`, `--color-muted`, `--color-muted-foreground`, `--color-destructive`, `--color-destructive-foreground`, `--color-popover`, `--color-popover-foreground`, `--color-background`, `--color-foreground`, `--color-input`, `--color-ring`), and `internal/api/templates/styles.css` SHALL be rebuilt from `input.css`.

#### Scenario: Stylesheet exposes templUI semantic tokens
- **WHEN** `internal/api/ui/input.css` is compiled with Tailwind v4 CLI into `internal/api/templates/styles.css`
- **THEN** `@theme` contains all required semantic token bridge mappings and the compiled CSS builds cleanly without errors.

### Requirement: Consolidated ContentHeader Navigation
`ContentHeader` in `internal/api/views/nav.templ` SHALL NOT render duplicate "Входящие: N" or "Агенты: N" pills or a manual page-reload `<a href="">` button, relying on the persistent left sidebar for counters and SSE for live updates.

#### Scenario: ContentHeader omits duplicate pills and manual refresh
- **WHEN** a Web UI page is rendered with non-zero `InboxCount` and `AgentsCount`
- **THEN** `ContentHeader` renders the breadcrumb, command palette trigger, theme switcher, and notification center, and does NOT render "Входящие: N", "Агенты: N", or `<a href="" ... aria-label="Обновить страницу">`.

### Requirement: Idiomorph Soft Refresh and Visible Sidebar Counter Sync
`internal/api/templates/ui/30_sse_refresh.js` SHALL perform SSE soft list refreshes using `swap: "morph:outerHTML"`, and `syncNavCountersFromHTML` SHALL synchronize both `data-count` attributes and the visible counter badge content inside sidebar navigation links.

#### Scenario: SSE soft refresh uses Idiomorph morph swap
- **WHEN** `softRefreshList` issues an `htmx.ajax` GET request
- **THEN** it specifies `swap: "morph:outerHTML"`.

#### Scenario: Sidebar counter badge text updates on SSE refresh
- **WHEN** `syncNavCountersFromHTML` receives refreshed HTML with an updated count for `ctx-nav-inbox`, `ctx-nav-proposals`, or `ctx-nav-agents`
- **THEN** both the `data-count` attribute and the visible badge element inside the sidebar link are updated to reflect the new count.

### Requirement: Templ SSR for proposal detail, spec detail, and architecture pages
The web UI MUST render `/proposals/{id}`, `/specs/{slug}`, and `/architecture` using type-safe `templ` components in `internal/api/views/` wrapped in `BaseLayout`, without legacy `html/template` files.

#### Scenario: Proposal detail page renders via templ
- **WHEN** an authenticated user requests `GET /proposals/{id}`
- **THEN** the response is rendered by `views.ProposalDetailPage` with the unified right inspector card (`rounded-lg border border-border bg-card p-4`), `h-8` action buttons, CSRF hidden inputs on mutation forms, and desktop/mobile TOC.

#### Scenario: Spec detail page renders via templ
- **WHEN** an authenticated user requests `GET /specs/{slug}`
- **THEN** the response is rendered by `views.SpecDetailPage` with the unified right inspector card (`rounded-lg border border-border bg-card p-4`), `h-8` action buttons, CSRF hidden input on the open-decision form, and Alpine CSP collapsible summary (`x-data="sidebarNav"`).

#### Scenario: Architecture page renders via templ
- **WHEN** an authenticated user requests `GET /architecture`
- **THEN** the response is rendered by `views.ArchitecturePage` with `#architecture-region` targeted HTMX swaps, C1/C2/C3/Landscape diagram switcher, SVG zoom controls, and Alpine CSP collapsible sections (`x-data="sidebarNav"`).

### Requirement: Новый стек Web UI без Node.js (Go templ + Tailwind CSS v4 standalone + HTMX + Alpine.js CSP)
All 14 Web UI pages MUST be rendered via typed Go `templ` components in `internal/api/views/`, styled with Tailwind CSS v4 compiled via the standalone CLI into `internal/api/templates/styles.css`, and enhanced with vendored HTMX and CSP-safe Alpine.js (`alpine.csp.min.js`) without introducing Node.js, npm, Bun, TypeScript, or relaxing CSP `script-src`.

#### Scenario: Все страницы рендерятся через templ и используют Tailwind + Alpine CSP
- GIVEN сервер `ctx-serve` запущен
- WHEN пользователь запрашивает любую из 14 страниц Web UI (`/login`, `/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/events`, `/team`, `/pages/{id}`, `/reviews/{id}`, `/tasks/{id}`, `/specs/{slug}`)
- THEN сервер возвращает HTTP 200 с HTML, отрендеренным через `templ`, с подключенными `/assets/styles.<hash>.css`, `/assets/htmx.<hash>.js`, `/assets/alpine.<hash>.js` и `/assets/ui_enhance.<hash>.js` без нарушения CSP

### Requirement: Фиксированный левый Sidebar, fixed container и плотные списки в стиле GitHub
Authenticated Web UI pages MUST render a fixed left sidebar (`w-60` on desktop, slide-over drawer on mobile) showing all 8 navigation sections directly with right-aligned counters, a `⌘K`/`Ctrl+K` trigger, and bottom user/theme controls, paired with a centered fixed-width content container (`max-w-5xl`) and dense bordered list rows.

#### Scenario: Sidebar отображает все 8 разделов, а контент ограничен fixed container
- GIVEN авторизованный пользователь открывает любую списковую страницу (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/events`, `/team`)
- WHEN страница рендерится
- THEN в левом sidebar присутствуют прямые ссылки на все 8 разделов без выпадающего меню «Еще», а основной контент обернут в фиксированный контейнер `max-w-5xl`

### Requirement: Header Notification Center for Unread L1/L2/L3 Items
The CTX Hub top navigation bar MUST display a notification bell with an unread count badge and a dropdown listing unread L1, L2, and L3 items with direct navigation and mark-as-read actions.

#### Scenario: Viewing and clearing unread notifications from the header
- **GIVEN** an authenticated user has 2 unread L1/L2 notifications
- **WHEN** the user opens any CTX Hub page and clicks the header notification bell
- **THEN** the badge displays `2` and the dropdown lists both items with their tier (`L1`/`L2`) and target link
- **AND** marking an item as read decrements the badge to `1` without a full page reload.

### Requirement: Optional Browser Desktop Push When Tab Is Backgrounded
The Notification Center MUST provide an opt-in Desktop Push toggle using the browser `Notification API` that dispatches OS notifications for new L1/L2 items only when permission is granted and the tab is in the background.

#### Scenario: Background tab receives L1 notification
- **GIVEN** the user has enabled Desktop Push and granted browser `Notification` permission
- **AND** the CTX Hub browser tab is in the background (`document.hidden === true`)
- **WHEN** a new L1 notification event arrives over SSE
- **THEN** the client displays a browser desktop notification with the item title and navigates to the item URL when clicked.

### Requirement: Визуальная иерархия хедера TopNav
The TopNav header in `internal/api/templates/styles.css` MUST separate the brand mark from navigation links, render secondary header triggers (`.tg-nav-more-btn`, `.tg-prefs-btn`) in a borderless ghost style so they do not compete with the active section or search trigger, and display `⌘K` on macOS via `ui_enhance.js`.

#### Scenario: Хедер использует легкую иерархию и ⌘K на macOS
- GIVEN загружены `styles.css` и `ui_enhance.js`
- WHEN проверяются стили хедера и скрипт
- THEN `.tg-nav-more-btn` и `.tg-prefs-btn` используют прозрачную рамку в состоянии покоя, а `ui_enhance.js` заменяет `Ctrl+K` на `⌘K` на macOS

### Requirement: Читаемость и отсутствие обрезания в палитре команд Cmd+K
The command palette `#tg-cmdk` MUST prevent right-edge clipping of `.tg-cmdk-meta` and MUST highlight `.tg-cmdk-item.is-active` with a clean background (`var(--accent-soft)`) instead of a curved directional left inset shadow.

#### Scenario: Палитра команд не обрезает метаданные и подсвечивает активный пункт фоном
- GIVEN загружен `styles.css`
- WHEN проверяются правила `.tg-cmdk`, `.tg-cmdk-item.is-active` и `.tg-cmdk-meta`
- THEN `.tg-cmdk-item.is-active` использует `background: var(--accent-soft)` без `inset 2px 0 0`, а `.tg-cmdk-meta` имеет `flex-shrink: 0` и `text-overflow: ellipsis`

### Requirement: Sidebar Repository Switcher and Cookie Persistence
Web UI MUST render a global repository switcher in the left navigation sidebar and persist the selected repository in the `ctx_repo` cookie via `POST /ui/repo`.

#### Scenario: Switching to a specific repository sets ctx_repo cookie
- **WHEN** an authenticated user submits `POST /ui/repo` with `repo=service-a` and `return_to=/tasks`
- **THEN** the server responds with `303 See Other` redirecting to `/tasks`
- **AND** sets the `ctx_repo` cookie to `service-a` with `Path=/`, `HttpOnly=false`, and `SameSite=Lax`.

#### Scenario: Switching to All Repositories clears ctx_repo cookie
- **WHEN** an authenticated user submits `POST /ui/repo` with empty `repo` (or `repo=all`) and `return_to=/tasks?repo=service-a`
- **THEN** the server responds with `303 See Other` redirecting to `/tasks` without the stale `repo` query parameter
- **AND** clears the `ctx_repo` cookie (`Max-Age=0` / expired).

#### Scenario: Open redirect protection on return_to
- **WHEN** an authenticated user submits `POST /ui/repo` with an external `return_to=https://evil.example/phish`
- **THEN** the server ignores the external URL and redirects to `/inbox`.

### Requirement: Repository Resolution Priority
Hierarchical Web UI routes (`/<project>/...`, `/<project>/<repo>/...`) and direct entity detail links MUST resolve scope exclusively from explicit URL path segments or target entity ownership and MUST NEVER consult or overwrite the `ctx_repo` cookie. Legacy flat list pages (`/tasks`, `/specs`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`, `/inbox`) MUST continue resolving the active repository with explicit URL query parameter `?repo=` taking precedence over the `ctx_repo` cookie until Wave 3 switchover.

#### Scenario: Hierarchical path scope overrides ctx_repo cookie without mutating it
- **GIVEN** an authenticated user with cookie `ctx_repo=core/gateway` and registered repositories `payments/ledger` and `core/gateway`
- **WHEN** the user requests `GET /payments/ledger/specs`
- **THEN** the page displays only specifications belonging to `payments/ledger` and emits no `Set-Cookie` header changing `ctx_repo`.

#### Scenario: Legacy flat list pages retain ?repo= over ctx_repo resolution priority
- **GIVEN** an authenticated user with cookie `ctx_repo=service-a`
- **WHEN** the user requests `GET /specs?repo=service-b` and `GET /tasks`
- **THEN** `GET /specs?repo=service-b` filters data for `service-b`, while `GET /tasks` filters data for `service-a` and shows `service-a` selected in the sidebar switcher.

### Requirement: Cross-Cutting Page Isolation and Navigation Counters
When an active repository is resolved, all working pages and sidebar/header counters MUST be scoped to that repository.

#### Scenario: Inbox page and sidebar counter reflect active repository
- **WHEN** a user has cookie `ctx_repo=service-a` and there are pending inbox items in both `service-a` and `service-b`
- **THEN** `GET /inbox` displays only items belonging to `service-a`
- **AND** the `Входящие` badge count in the sidebar reflects only `service-a` items.

#### Scenario: Working pages filter content by active repository
- **WHEN** a user has cookie `ctx_repo=service-a`
- **THEN** `GET /tasks`, `GET /proposals`, `GET /specs`, `GET /agents`, `GET /architecture`, `GET /timeline`, and `GET /events` display only entities scoped to `service-a`.

#### Scenario: All Repositories mode displays compact repository badges
- **WHEN** a user has no `ctx_repo` cookie (or `All Repositories` mode is active) and requests a working page containing items from `service-a` and `service-b`
- **THEN** items from both repositories are displayed
- **AND** each repository-bound item displays a compact repository badge identifying its `repo_id`.

### Requirement: Global Team Page Exclusion
The `/team` page MUST remain global across all repositories regardless of the `ctx_repo` cookie.

#### Scenario: Team page is not filtered by ctx_repo
- **WHEN** a user has cookie `ctx_repo=service-a` and requests `GET /team`
- **THEN** `/team` displays all team members globally without repository filtering
- **AND** the left sidebar still renders the repository switcher reflecting `service-a`.

### Requirement: Templ SSR для страниц действия (/pages/{id}) и согласования (/reviews/{id})
Страницы `/pages/{id}` (включая повторный рендер при ошибке валидации `POST /pages/{id}/respond`) и `/reviews/{id}` MUST рендериться типобезопасными `templ`-компонентами `views.ActionPage` (`internal/api/views/action_page.templ`) и `views.ReviewPage` (`internal/api/views/review_page.templ`), обернутыми в `views.BaseLayout`, с сохранением контрактов документов и форм ответа и подписи.

Страница `/pages/{id}` MUST сохранять двухколоночный макет, `data-annotatable="true"` для открытых комментируемых страниц, баннер устаревшей версии (`data-latest-action-page`), многораздельные вкладки документа (`[data-doc-tabs]`, `#tab-all`) или оглавление (`TOCMobile`/`TOCDesktop`), список источников (`#sources-section`), секцию решения (`#decision-section`) для всех состояний (`open` с CSRF/SHA-256/L3/структурированными замечаниями `x-data="sidebarNav"`, `answered` с `#decision-receipt` без `<form>`, `closed`, read-only), видимый липкий `[data-action-dock]` и липкий правый `<aside>` с `h-8` действиями и копированием канонической ссылки (`data-copy-url`).

Страница `/reviews/{id}` MUST сохранять двухколоночный макет, `article.ctx-main-col`, дифф требований (`#req-{idx}`, `data-ann-req`), открытые вопросы и источники спецификации, блок поручения/сдачи, секцию подписи `#sign-section` (`#key-reg-box`, `#sign-error`, `#sign-receipt`, `#ann-box` с `x-data="sidebarNav"`, `#confirm-btn`), сворачиваемый снимок `RawSnapshotText`, видимый липкий `[data-action-dock]`, липкий правый `<aside>` (`#browser-key-row`, `#browser-key-copy`) и клиентскую подпись WebCrypto Ed25519 без небезопасной подстановки строк в тело `<script>`.

#### Scenario: Открытая страница действия /pages/{id} рендерится через templ с формой ответа и замечаниями
- **GIVEN** авторизованный пользователь и открытая страница действия уровня `L3` с разрешенными комментариями и несколькими разделами документа
- **WHEN** пользователь запрашивает `GET /pages/{id}`
- **THEN** ответ возвращает `200 OK`, строгий CSP и `Cache-Control: no-store`, рендерит `views.ActionPage` внутри `views.BaseLayout` с `data-annotatable="true"`, вкладками `[data-doc-tabs]`, формой `POST /pages/{id}/respond` с `_csrf`, `page_sha256`, чекбоксом `confirm_l3`, блоком замечаний `data-ann-rows` и правым сайдбаром без inline-атрибутов `style=""`.

#### Scenario: Отвеченная или недоступная страница /pages/{id} не содержит форму ответа и соблюдает ACL
- **GIVEN** уже отвеченная страница действия и закрытая страница, адресованная другому пользователю
- **WHEN** авторизованный пользователь открывает отвеченную страницу `GET /pages/{id}`, а затем запрашивает чужую ограниченную страницу или отправляет `POST /pages/{id}/respond` с устаревшим `page_sha256`
- **THEN** отвеченная страница рендерит `#decision-receipt` и не содержит ни одного элемента `<form>`; чужая ограниченная страница возвращает `404 Not Found`; отправка с устаревшим `page_sha256` перерендеривает `views.ActionPage` со статусом ошибки и блоком `#err-stale_sha`.

#### Scenario: Страница согласования /reviews/{id} рендерится через templ с WebCrypto-подписью и диффом требований
- **GIVEN** авторизованный администратор с cookie-сессией и активное pending-согласование задачи с валидным 64-символьным `snapshot`
- **WHEN** администратор запрашивает `GET /reviews/{id}?snapshot=<sha256>`
- **THEN** ответ возвращает `200 OK`, рендерит `views.ReviewPage` внутри `views.BaseLayout` с `data-annotatable="true"`, карточками требований `data-ann-req`, секцией `#sign-section`, `#confirm-btn`, `#ann-box`, `#browser-key-row` и параметрами подписи, переданными через безопасные `data-*` атрибуты без inline `style=""`.

#### Scenario: Некорректный или устаревший snapshot на /reviews/{id} рендерит ошибку без формы подписи
- **GIVEN** авторизованный пользователь и задача с активным workflow
- **WHEN** пользователь запрашивает `GET /reviews/{id}?snapshot=invalid` или `GET /reviews/{id}?snapshot=<stale_sha256>`
- **THEN** при невалидном `snapshot` возвращается `400 Bad Request` с `role="alert"`, при устаревшем `snapshot` возвращается `200 OK` с сообщением об изменении версии, и в обоих случаях секция `#sign-section` и кнопка `#confirm-btn` отсутствуют в HTML.

#### Scenario: Dock available while reading

- **GIVEN** an authorized reader opens a long action page or review with a decision or signing section
- **WHEN** the reader scrolls through the document
- **THEN** the visible dock stays within reach, its jump link targets the corresponding section, and annotation count and queue navigation are available according to page state and permissions

### Requirement: Inbox Preview SSR via templ

The Web UI inbox preview pane SHALL be rendered exclusively with `templ` (`internal/api/views/inbox.templ`) and MUST NOT use `html/template` template parsing (`template.New` / `template.Must`) in `internal/api/`.

#### Scenario: Inbox preview renders action page with triage controls via templ
- **GIVEN** an open action page with options, CSRF token, and `page_sha256`
- **WHEN** the inbox preview pane is rendered via `views.InboxPreview`
- **THEN** the rendered HTML contains `data-preview-content`, `data-preview-type`, `data-preview-id`, hidden `_csrf` and `page_sha256` inputs, and `data-triage-action` attributes matching the option styles.

#### Scenario: No legacy html/template parsing remains in internal/api
- **GIVEN** the `internal/api/` package source files
- **WHEN** inspected for `html/template` template compilation (`template.New` or `template.Must`)
- **THEN** zero occurrences exist in production Go files under `internal/api/`.

### Requirement: Top Document Filter Bar on Multi-Document Action Pages

When an action page (`/pages/{id}`) contains multiple OpenSpec documents (`len(DocSections) > 0`), the Web UI SHALL render a horizontal document filter bar directly above the document body allowing users to switch between each individual spec document (`proposal.md`, `design.md`, `tasks.md`, `specs/*/spec.md`) or view all documents together (`all`).

#### Scenario: Multi-document checkpoint page renders top filter bar with all documents
- **GIVEN** an action page with `proposal.md`, `design.md`, `tasks.md`, and `spec.md` sections
- **WHEN** `/pages/{id}` is rendered
- **THEN** the HTML contains a top `[data-doc-tabs]` bar above `.ctx-body` with a `[data-doc-tab]` button for every section and a `data-doc-tab="all"` button.

### Requirement: Modular UI Global Search Handler

`internal/api/ui_search.go` SHALL separate route registration (`registerUISearchRoutes`), parameter normalization (`normalizeUISearchParams`), and top-priority inbox resolution (`resolveNextInboxSearchItem`) while preserving identical `/api/v1/ui/search` behavior.

#### Scenario: Existing UI search and Cmd+K tests pass unchanged
- **GIVEN** the decomposed handlers in `internal/api/ui_search.go`
- **WHEN** `go test -race ./internal/api -run Search` is executed
- **THEN** all UI search, ACL, repo-scoping, and semantic search tests pass with zero regressions.

### Requirement: Visible inline search in list toolbars

When an authorized user opens `/inbox`, `/tasks`, `/proposals`, `/specs`, or `/events`, the SSR toolbar MUST show a keyboard-focusable search input named `q` with an accessible name. The GET form and debounced HTMX requests MUST preserve active filters and apply the query to the existing results region.

#### Scenario: Accessible search in all five lists

- **GIVEN** an authorized user opens any of the five lists with an active filter and search query
- **WHEN** the server renders the list and the user edits the search field
- **THEN** the field is visible and focusable, displays the current query, and updates the results with the filter still applied

### Requirement: Editorial rendering for ADR detail

When an authenticated reader requests `/adrs/{id}`, the page MUST render the body using Editorial Markdown, with a single page title and a Passport containing the ADR metadata. On desktop the Passport and TOC MUST use a sticky sidebar. TOC links MUST point to rendered section headings and MUST be omitted when there are no headings. A missing ADR or a storage failure MUST return the shared HTML error view with HTTP 404 or 500 respectively and a generic message.

#### Scenario: ADR Markdown, anchors, and Passport

- **GIVEN** an ADR body starts with a heading matching its title and contains section headings, a list, and a fenced code block
- **WHEN** an authenticated reader requests the detail page
- **THEN** the title appears once, the body renders the list and code block, and the Passport and TOC render with links to the section anchors

#### Scenario: ADR without headings

- **GIVEN** an ADR body contains paragraphs and no headings
- **WHEN** an authenticated reader requests the detail page
- **THEN** the body and Passport render without TOC links

#### Scenario: ADR storage failure and missing record

- **GIVEN** the ADR lookup returns a missing record or an unexpected storage error
- **WHEN** an authenticated reader requests the detail page
- **THEN** the response uses the shared error view with status 404 or 500 respectively and omits the underlying storage error

### Requirement: Инвентаризация документации GitHub Pages, группа ADR и динамический счетчик разделов

Генератор статического сайта документации (`scripts/gen_pages.go` / пакет `scripts/pagesgen`) MUST включать `docs/ROADMAP.md` в основной список документов и автоматически обнаруживать все файлы `docs/adr/ADR-*.md` в стабильном лексикографическом порядке. Сгенерированные страницы ADR MUST отображаться в отдельной группе навигации ADR в левом сайдбаре и на главной странице `_site/index.html`. Главная страница MUST выводить динамический счетчик разделов на основе фактического количества документов (`len(Docs)`), без захардкоженных чисел. Устаревший статический файл `docs/site/index.html` MUST быть удален из репозитория. При отсутствии каталога `docs/adr/` или отсутствии в нем файлов `ADR-*.md` генератор MUST завершаться успешно без создания битых ссылок.

#### Scenario: Включение ROADMAP, группы ADR и динамического счетчика разделов

- **GIVEN** репозиторий содержит основные документы в `docs/` (включая `docs/ROADMAP.md`) и три файла `docs/adr/ADR-0001-*.md` .. `ADR-0003-*.md`
- **WHEN** запускается генератор `go run ./scripts/gen_pages.go -out <tmp>`
- **THEN** в `<tmp>` создаются `<tmp>/docs/roadmap.html` и `<tmp>/docs/adr/ADR-*.html`, левый сайдбар и `<tmp>/index.html` содержат отдельную группу ADR, счетчик разделов на `<tmp>/index.html` равен фактическому `len(Docs)`, а устаревший файл `docs/site/index.html` отсутствует в репозитории.

#### Scenario: Отсутствие каталога docs/adr не приводит к падению генератора

- **GIVEN** временный тестовый каталог документации содержит базовые `.md` файлы в `docs/`, но подкаталог `docs/adr/` отсутствует
- **WHEN** выполняется генерация статического сайта
- **THEN** генератор завершается без ошибки, создает `<tmp>/index.html` и HTML-страницы основных разделов, не рендерит пустую или сломанную секцию ADR и записывает валидный `<tmp>/search-index.json`.

### Requirement: Корректный рендер Markdown, YAML frontmatter, GitHub Alerts и переписывание ссылок

Пайплайн рендера Markdown генератора GitHub Pages MUST использовать Goldmark с опцией `parser.WithAutoHeadingID()` для детерминированных якорных атрибутов `id` у заголовков. Генератор MUST извлекать и удалять ведущий YAML frontmatter (`--- ... ---`) до рендера тела документа и отображать метаданные `status` и `scope` (а при наличии и `affects_c4`) в виде структурированных бейджей для страниц ADR. Блоки GitHub Alerts (`[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`, `[!CAUTION]`) MUST преобразовываться в стилизованные callout-элементы без вывода сырого текстового тега `[!...]`.

Переписывание ссылок MUST поддерживать поддиректории внутри `docs/` (включая ссылки `adr/ADR-*.md` из `docs/*.md` и обратные ссылки `../<doc>.md` / `../README.md` из `docs/adr/*.md`) и MUST преобразовывать относительные ссылки на файлы репозитория вне `docs/` (например, `../openspec/architecture.yaml`) в канонические GitHub blob URL, исключая локальные 404 на GitHub Pages.

Файлы без YAML frontmatter или с синтаксически некорректным/незакрытым YAML frontmatter MUST обрабатываться безопасно без паники и без прерывания генерации сайта.

#### Scenario: Авто-якоря заголовков, бейджи frontmatter ADR и GitHub Alerts

- **GIVEN** страница ADR содержит валидный YAML frontmatter (`title`, `status: accepted`, `scope: service`), заголовки `h2`/`h3` и цитаты со всеми 5 маркерами GitHub Alerts (`[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`, `[!CAUTION]`)
- **WHEN** генератор рендерит HTML-страницу документа
- **THEN** каждый заголовок `h2`/`h3` содержит непустой атрибут `id`, сырой блок YAML frontmatter отсутствует в HTML-теле, шапка страницы содержит бейджи `status` и `scope`, а все 5 GitHub Alerts отрендерены как стилизованные callout-блоки без сырых подстрок `[!NOTE]`..`[!CAUTION]`.

#### Scenario: Файл без frontmatter и с некорректным frontmatter обрабатываются без падения

- **GIVEN** входной Markdown-документ без YAML frontmatter и второй документ с незакрытым разделителем `---` или синтаксически невалидным YAML в шапке
- **WHEN** генератор обрабатывает оба документа
- **THEN** генератор не падает и не паникует, успешно записывает валидные HTML-страницы для обоих документов, а для документа с некорректным frontmatter выводит диагностическое предупреждение и сохраняет рендер основного контента.

#### Scenario: Переписывание ссылок на поддиректории docs/adr и файлы вне docs

- **GIVEN** документ `docs/architecture.md` ссылается на `./adr/ADR-0001-service-layer-and-narrow-store-ports.md` и `../openspec/architecture.yaml`, а документ `docs/adr/ADR-0001-service-layer-and-narrow-store-ports.md` ссылается на `../architecture.md#section`
- **WHEN** генератор строит HTML-страницы в `_site`
- **THEN** ссылка на ADR в `docs/architecture.html` переписана в `adr/ADR-0001-service-layer-and-narrow-store-ports.html`, ссылка на `../openspec/architecture.yaml` переписана в `https://github.com/semyenov/sdd-harness/blob/main/openspec/architecture.yaml`, обратная ссылка в ADR переписана в `../architecture.html#section`, и в сгенерированном `_site` отсутствуют битые локальные `.md` ссылки.

### Requirement: Навигация, клиентский поиск Cmd+K, адаптивный UX и защита от XSS

Каждая сгенерированная страница документа MUST предоставлять:
- правое липкое оглавление (TOC "На этой странице"), собранное из заголовков `h2` и `h3` с привязкой к их `id`;
- нижнюю навигацию "Предыдущий / Следующий раздел" по сквозному порядку документов;
- обертку `<div class="table-wrap">` со стилем `overflow-x: auto` вокруг каждой Markdown-таблицы;
- кнопку "Копировать" на всех блоках `<pre><code>` (кроме диаграмм `language-mermaid`);
- сворачиваемое мобильное меню при ширине viewport `<= 860px`;
- переключатель темы (`Light / Dark / System`), сохраняющий выбор в `localStorage` и синхронизирующий тему рендера диаграмм Mermaid.

Генератор MUST создавать файл `_site/search-index.json` со всеми опубликованными документами (включая `ROADMAP.md` и ADR) и встраивать клиентский поиск без внешних JS-зависимостей, открываемый по `Cmd+K` / `Ctrl+K` и `/`. Пустой или пробельный поисковый запрос MUST обрабатываться без JS-ошибок. При рендере результатов поиска весь текст заголовков, фрагментов и пользовательского запроса MUST проходить HTML-экранирование (или рендериться через безопасные DOM-методы `textContent`), исключая XSS-инъекции.

#### Scenario: Правое оглавление TOC, кнопки перехода, копирование кода, таблицы, мобильное меню и тема

- **GIVEN** сгенерированный сайт содержит страницы документации с заголовками `h2`/`h3`, таблицами, блоками `<pre><code>` и диаграммами Mermaid
- **WHEN** проверяется сгенерированный HTML, CSS и встроенный скрипт страниц документации
- **THEN** страницы содержат правый блок TOC со ссылками на `id` заголовков `h2`/`h3`, навигацию "Предыдущий / Следующий раздел", обертки `.table-wrap` с `overflow-x: auto` для таблиц, логику кнопки "Копировать" для `<pre><code>`, медиа-правила и элементы сворачиваемого мобильного меню для `<= 860px`, а также переключатель темы `Light / Dark / System` с сохранением в `localStorage` и переинициализацией Mermaid.

#### Scenario: Клиентский поиск Cmd+K по search-index.json и пустой запрос

- **GIVEN** сгенерирован сайт `_site` с файлом `_site/search-index.json`
- **WHEN** открывается модаль поиска по `Cmd+K` или `/` и вводится пустой или пробельный запрос, а затем непустой запрос по заголовку или тексту ADR/документа
- **THEN** `_site/search-index.json` является валидным JSON-массивом всех разделов (включая `roadmap` и ADR), клиентский скрипт не зависит от внешних библиотек, пустой запрос корректно показывает дефолтный список/подсказку без исключений, а непустой запрос возвращает релевантные ссылки с правильным `RootPrefix`.

#### Scenario: Защита от XSS при рендере результатов поиска

- **GIVEN** индексируемый документ или пользовательский поисковый запрос содержит потенциально опасный HTML-payload вида `<img src=x onerror=alert(1)>` или `<script>alert(1)</script>`
- **WHEN** генератор строит `_site/search-index.json`, а клиентский поиск рендерит список совпадений
- **THEN** клиентский рендер экранирует все HTML-спецсимволы (`&`, `<`, `>`, `"`, `'`) или использует `textContent`, не допуская вставки неэкранированного HTML и исполнения произвольных скриптов.

### Requirement: Document-level HTMX re-initialization and leak-free lifecycle for boot widgets

All modules in `internal/api/templates/ui/` (including `99_boot.js`) MUST NOT attach `htmx:afterSwap` or `htmx:historyRestore` listeners to `document.body`.

`internal/api/templates/ui/99_boot.js` MUST register re-initialization of `initArchPanZoom`, `initCodeCopyButtons`, and `initNotificationCenter` on `document` for both `htmx:afterSwap` and `htmx:historyRestore` so that pan/zoom controls on `/architecture`, code copy buttons in `.ctx-body pre`, and the header notification center `#ctx-notif-center` reliably initialize after sidebar `hx-boost="true"` navigation (`internal/api/views/nav.templ:500`) and browser history restoration.

`initNotificationCenter` in `internal/api/templates/ui/70_notifications.js` MUST clean up previously registered `document`-level `click` and `keydown` listeners before binding a newly swapped `#ctx-notif-center` element (and when `#ctx-notif-center` is absent after a swap), while remaining idempotent on partial swaps where the existing `#ctx-notif-center` retains `data-notif-bound="1"`.

#### Scenario: Pan/zoom and code copy buttons re-initialize after hx-boost navigation and history restore
- **GIVEN** the assembled `ui_enhance.js` bundle loaded on an initial page and sidebar `<nav aria-label="Разделы" hx-boost="true">`
- **WHEN** the user navigates via `hx-boost` to `/architecture` or a detail page with `.ctx-body pre` blocks (dispatching `htmx:afterSwap`), or returns via browser history (dispatching `htmx:historyRestore`)
- **THEN** the `document`-level listeners invoke `initArchPanZoom` and `initCodeCopyButtons`, initializing newly swapped `svg.ctx-arch-svg` and `.ctx-body pre` elements while skipping nodes already marked initialized.

#### Scenario: Notification center re-binds after hx-boost body swap without leaking document listeners
- **GIVEN** an initialized `#ctx-notif-center` with `document`-level outside-click and `Escape` keydown handlers
- **WHEN** `hx-boost` swaps `<body>` with a fresh `#ctx-notif-center` node and dispatches `htmx:afterSwap` or `htmx:historyRestore`
- **THEN** `initNotificationCenter` removes the previous `document` `click` and `keydown` handlers before attaching handlers for the new `#ctx-notif-center` and binds `window.__sddOnSSENotification` to the live connected node.

#### Scenario: Partial swap preserves existing notification center bindings without churn
- **GIVEN** an already initialized `#ctx-notif-center` with `data-notif-bound="1"`
- **WHEN** HTMX performs a partial list swap (such as `#tasks-list-wrap`) that does not replace `#ctx-notif-center`
- **THEN** `initNotificationCenter` observes `data-notif-bound="1"` and returns without removing or duplicating existing listeners.

#### Scenario: No document.body listeners remain in ui_enhance modules and missing widgets fail safely
- **GIVEN** all frontend modules under `internal/api/templates/ui/` and the assembled `ui_enhance.js` bundle
- **WHEN** the bundle is inspected and when a swapped page omits `svg.ctx-arch-svg`, `.ctx-body pre`, or `#ctx-notif-center`
- **THEN** zero occurrences of `document.body.addEventListener` exist across `internal/api/templates/ui/*.js` and `ui_enhance.js`, and running the boot initializers on a page without those elements cleans up stale notification listeners and completes cleanly without exceptions.

### Requirement: Unified Pure-Go Canonical URL Builder and Resource Ownership Matrix
The stdlib-only leaf package `internal/contracts` MUST provide a single canonical URL builder implementing the unified CTX Hub resource ownership matrix so Web UI, REST API, CLI/TUI, MCP, and notification dispatchers can import one authoritative path generator without violating `openspec/architecture.yaml` C3 boundaries:
- **Global routes:** `/inbox`, `/team`, `/projects`.
- **Project-scoped routes:** `/<project>`, `/<project>/tasks`, `/<project>/tasks/<ticket_key_or_uuid>`, `/<project>/proposals/<id>`, `/<project>/pages/<id>`, `/<project>/reviews/<task_key_or_id>`, `/<project>/adrs/<id>` (platform ADR), `/<project>/architecture`, `/<project>/specs`, `/<project>/agents`, `/<project>/events`, `/<project>/timeline`.
- **Repository-scoped routes:** `/<project>/<repo>`, `/<project>/<repo>/architecture`, `/<project>/<repo>/specs`, `/<project>/<repo>/specs/<slug>`, `/<project>/<repo>/specs/<slug>/revisions/<n>`, `/<project>/<repo>/adrs/<id>` (service ADR), `/<project>/<repo>/tasks`, `/<project>/<repo>/proposals`, `/<project>/<repo>/agents`, `/<project>/<repo>/events`.
- **Global specifications without `repo_name`:** `/specs/<slug>` and `/specs/<slug>/revisions/<n>`.
- Polymorphic dispatchers `URLSpec`, `URLSpecRevision`, and `URLADR` MUST route repository-owned specs and service ADRs to repository-scoped URLs, global repo-less specs to `/specs/<slug>` (and `/specs/<slug>/revisions/<n>`), and platform ADRs to `/<project>/adrs/<id>`.

#### Scenario: Canonical URL builder formats global, project-scoped, repository-scoped, and global spec routes
- **GIVEN** valid project segment `payments`, valid repository slug `ledger`, task key `SDD-101`, entity identifier `id-42`, spec slug `checkout-api`, and revision `3`
- **WHEN** callers invoke the global, project-scoped, repository-scoped, and global-spec builder functions in `internal/contracts`
- **THEN** each builder returns the exact canonical relative path (`/inbox`, `/team`, `/projects`, `/payments`, `/payments/tasks`, `/payments/tasks/SDD-101`, `/payments/proposals/id-42`, `/payments/pages/id-42`, `/payments/reviews/SDD-101`, `/payments/adrs/id-42`, `/payments/architecture`, `/payments/specs`, `/payments/agents`, `/payments/events`, `/payments/timeline`, `/payments/ledger`, `/payments/ledger/architecture`, `/payments/ledger/specs`, `/payments/ledger/specs/checkout-api`, `/payments/ledger/specs/checkout-api/revisions/3`, `/payments/ledger/adrs/id-42`, `/payments/ledger/tasks`, `/payments/ledger/proposals`, `/payments/ledger/agents`, `/payments/ledger/events`, `/specs/checkout-api`, `/specs/checkout-api/revisions/3`).

#### Scenario: Polymorphic URLSpec and URLADR dispatchers route by repository ownership and ADR scope
- **GIVEN** a repo-scoped spec (`project="payments"`, `repo="ledger"`, `slug="billing"`), a global spec (`project=""`, `repo=""`, `slug="platform-rules"`), a platform ADR (`project="payments"`, `scope=ADRScopePlatform`, `id="adr-1"`), and a service ADR (`project="payments"`, `repo="ledger"`, `scope=ADRScopeService`, `id="adr-2"`)
- **WHEN** callers invoke `URLSpec`, `URLSpecRevision`, and `URLADR`
- **THEN** `URLSpec` returns `/payments/ledger/specs/billing` for the repo-scoped spec and `/specs/platform-rules` for the global spec, `URLSpecRevision` returns `/payments/ledger/specs/billing/revisions/2` and `/specs/platform-rules/revisions/2`, and `URLADR` returns `/payments/adrs/adr-1` for the platform ADR and `/payments/ledger/adrs/adr-2` for the service ADR.

### Requirement: Fail-Closed URL Construction Against Reserved Segments, Traversal, and Invalid Identifiers
Every parameterized URL builder function in `internal/contracts` MUST validate all path segments before formatting and MUST fail closed by returning an empty string and a non-nil error whenever any input violates segment rules:
- Reserved Level-1 project segments (such as `api`, `inbox`, `projects`, `install.sh`) MUST be rejected with `ErrReservedProjectSegment`.
- Reserved Level-2 repository segments (such as `tasks`, `specs`, `adrs`, `overview`) MUST be rejected with `ErrReservedRepoSegment`.
- Empty segments, path traversal sequences (`..`), embedded slashes (`/` or `\`), percent encodings (`%`), query/fragment delimiters (`?`, `#`), whitespace, or non-positive revision numbers (`revision <= 0`) MUST be rejected so builders can never emit broken paths (`//...`) or open-redirect payloads.

#### Scenario: URL builder fails closed on reserved segments, traversal sequences, and non-positive revisions
- **GIVEN** invalid inputs including `project = "api"`, `repo = "tasks"`, `slug = "../secret"`, `id = "a/b"`, `id = "x?y=1"`, `revision = 0`, `revision = -2`, and a service ADR with empty `repo`
- **WHEN** callers invoke `URLProject`, `URLRepo`, `URLRepoSpec`, `URLProjectTask`, `URLRepoSpecRevision`, `URLGlobalSpecRevision`, and `URLADR`
- **THEN** every call returns an empty string and a non-nil typed error (`ErrReservedProjectSegment`, `ErrReservedRepoSegment`, or `ErrInvalidURLIdentifier`) and never constructs a malformed or ambiguous URL.

### Requirement: Hierarchical Project, Repository, Global Projects Directory, and Global Spec SSR Routes
CTX Hub MUST serve pure-Go `templ` SSR routes implementing the unified hierarchical URL hierarchy built by `internal/contracts`, returning `Cache-Control: no-store`, strict `Content-Security-Policy`, and zero inline `style=""` attributes:
- **Global projects directory:** `GET /projects` MUST list all available projects with direct links to `/<project>` and their registered repositories `/<project>/<repo>`, independent of the `ctx_repo` cookie.
- **Project-scoped routes:** `GET /<project>`, `GET /<project>/tasks`, `GET /<project>/tasks/{key_or_id}`, `GET /<project>/architecture`, `GET /<project>/specs`, `GET /<project>/adrs`, `GET /<project>/adrs/{id}`, `GET /<project>/proposals`, `GET /<project>/proposals/{id}`, `GET /<project>/pages/{id}`, `GET /<project>/reviews/{key_or_id}`, `GET /<project>/agents`, `GET /<project>/events`, and `GET /<project>/timeline` MUST scope list views strictly to `<project>` and verify project ownership on detail views.
- **Case-insensitive ticket key and UUID canonicalization:** On `GET /<project>/tasks/{key_or_id}` and `GET /<project>/reviews/{key_or_id}`, the server MUST resolve `ticket_key` case-insensitively via `GetTaskByProjectTicket` and respond with `302 Found` to the canonical `ticket_key` casing when input casing differs, and MUST respond with `302 Found` to `/<project>/tasks/<ticket_key>` (or `/<project>/reviews/<ticket_key>`) when addressed by task UUID and `ticket_key` is non-empty, preserving safe query parameters (including `?snapshot=` and `?view=`).
- **Repository-scoped routes:** `GET /<project>/<repo>`, `GET /<project>/<repo>/architecture`, `GET /<project>/<repo>/specs`, `GET /<project>/<repo>/specs/{slug}`, `GET /<project>/<repo>/specs/{slug}/revisions/{rev}`, `GET /<project>/<repo>/adrs`, `GET /<project>/<repo>/adrs/{id}`, `GET /<project>/<repo>/tasks`, `GET /<project>/<repo>/proposals`, `GET /<project>/<repo>/agents`, and `GET /<project>/<repo>/events` MUST resolve the repository strictly by `GetRepositoryByProjectSlug(project, repo)`.
- **Shared multi-repository tasks:** `GET /<project>/<repo>/tasks` and `GET /<project>/tasks` MUST link each task card to its canonical project task URL `/<project>/tasks/<ticket_or_uuid>`, so a task linked to multiple repositories opens at one identical project URL from every associated repository task list.
- **Global specifications without `repo_name`:** `GET /specs/{slug}` and `GET /specs/{slug}/revisions/{rev}` MUST render global repo-less specifications directly with `200 OK`.

#### Scenario: Global projects directory and project-scoped routes render canonical views
- **GIVEN** an authenticated user and registered repositories under projects `payments` (`payments/ledger`, `payments/checkout`) and `core` (`core/gateway`)
- **WHEN** the user requests `GET /projects`, `GET /payments`, `GET /payments/tasks`, `GET /payments/architecture`, `GET /payments/specs`, `GET /payments/adrs`, `GET /payments/proposals`, `GET /payments/agents`, `GET /payments/events`, and `GET /payments/timeline`
- **THEN** `GET /projects` returns `200 OK` HTML containing direct links `/payments` and `/core`, `GET /payments` returns `200 OK` HTML listing `/payments/ledger` and `/payments/checkout`, every project sub-route returns `200 OK` scoped strictly to `payments`, and every response sets `Cache-Control: no-store`, strict CSP, and zero inline `style=""`.

#### Scenario: Case-insensitive ticket key and UUID canonicalize via 302 on project task and review routes
- **GIVEN** an authenticated user and a task in project `payments` with UUID `task-uuid-1` and canonical `ticket_key = "SDD-25"`
- **WHEN** the user requests `GET /payments/tasks/sdd-25?view=docs`, `GET /payments/tasks/<task-uuid-1>`, and `GET /payments/reviews/sdd-25?snapshot=<64hex>`
- **THEN** `GET /payments/tasks/sdd-25?view=docs` responds with `302 Found` and `Location: /payments/tasks/SDD-25?view=docs`, `GET /payments/tasks/<task-uuid-1>` responds with `302 Found` and `Location: /payments/tasks/SDD-25`, `GET /payments/reviews/sdd-25?snapshot=<64hex>` responds with `302 Found` and `Location: /payments/reviews/SDD-25?snapshot=<64hex>`, and requesting the canonical URLs responds with `200 OK`.

#### Scenario: Shared multi-repository task opens via unified project task URL from both repository lists
- **GIVEN** an authenticated user, two registered repositories `payments/ledger` (`repo_slug = "ledger"`) and `payments/billing` (`repo_slug = "billing"`) in project `payments`, and a single task `SDD-88` linked to both repositories in `task_repositories`
- **WHEN** the user requests `GET /payments/ledger/tasks` and `GET /payments/billing/tasks`
- **THEN** both responses return `200 OK` containing task `SDD-88` with the exact same link `href="/payments/tasks/SDD-88"`, and requesting `GET /payments/tasks/SDD-88` returns `200 OK` displaying the task thread.

#### Scenario: Identical spec slug across two repositories resolves to distinct repository-scoped URLs
- **GIVEN** an authenticated user and two specifications with the same `slug = "checkout-api"` owned by `payments/ledger` (content A) and `payments/billing` (content B)
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api` and `GET /payments/billing/specs/checkout-api`
- **THEN** `/payments/ledger/specs/checkout-api` renders content A with repository badge `payments/ledger` and canonical path `/payments/ledger/specs/checkout-api`, while `/payments/billing/specs/checkout-api` renders content B with repository badge `payments/billing` and canonical path `/payments/billing/specs/checkout-api`.

#### Scenario: Global specification without repo_name renders directly at /specs/{slug} and /specs/{slug}/revisions/{rev}
- **GIVEN** an authenticated user and a global specification with `repo_name = ""` and `slug = "platform-rules"` having immutable revisions 1 and 2
- **WHEN** the user requests `GET /specs/platform-rules` and `GET /specs/platform-rules/revisions/1`
- **THEN** both requests return `200 OK` without redirecting, rendering the current head on `/specs/platform-rules` and immutable revision 1 with a link to `/specs/platform-rules` on `/specs/platform-rules/revisions/1`.

### Requirement: Reserved Prefix Guard and Fail-Closed Project/Repository Resolution
Hierarchical route groups MUST validate `{project}` with `contracts.ValidateProjectSegment` and `{repo}` with `contracts.ValidateRepoSlug` before authentication or store queries so Level-1 and Level-2 reserved segments and malformed paths can never shadow platform routes (`/api/...`, `/mcp`, `/assets/...`, `/inbox`, `/projects`, `/team`, `/health`, `/install.sh`, `/downloads/...`) and MUST fail closed with `404 Not Found`. After authentication, any unknown project, unknown repository, or entity belonging to a different project or repository MUST return `404 Not Found`.

#### Scenario: Reserved Level-1 and Level-2 segments return 404 without hijacking system routes
- **GIVEN** a running CTX Hub router (including distribution routes `/install.sh` and `/downloads/{file}`) and a registered project `payments`
- **WHEN** a client requests `/api/tasks`, `/inbox/tasks`, `/payments/tasks/specs`, `/payments/overview`, `/BadCase/tasks`, and valid system routes `/health`, `/inbox`, `/install.sh`
- **THEN** `/api/tasks` returns `404 Not Found` JSON, `/inbox/tasks`, `/payments/tasks/specs`, `/payments/overview`, and `/BadCase/tasks` return `404 Not Found`, and `/health`, `/inbox`, and `/install.sh` continue serving their respective system handlers without interference.

#### Scenario: Unknown project, unknown repository, or cross-project entity mismatch returns 404
- **GIVEN** an authenticated user, project `payments` owning task `SDD-25` and repo `ledger`, and project `core` owning repo `gateway`
- **WHEN** the user requests `GET /unknown/repo/specs/x`, `GET /payments/missing-repo/specs/x`, `GET /core/tasks/SDD-25`, and `GET /core/tasks/<payments-task-uuid>`
- **THEN** every request returns `404 Not Found` and never discloses entities from another project.

### Requirement: Immutable Spec Revision Viewer with Source Repository and Revision Context
The SSR specification viewer MUST support immutable revision routes `GET /<project>/<repo>/specs/{slug}/revisions/{rev}` and `GET /specs/{slug}/revisions/{rev}` backed by `GetSpecRevision` and `ListSpecRevisions`:
- The viewer MUST render the immutable snapshot body, status, SHA-256, and approval metadata stored in `spec_revisions` for revision `{rev}`, even after subsequent edits advance the mutable head of the specification.
- Every specification detail page MUST visibly display an explicit source repository badge (`data-spec-repo-badge="true"`) and revision indicator (`data-spec-revision-badge="true"`) alongside the spec identifier.
- When rendering a pinned revision URL (`.../revisions/{rev}`), the page MUST display an immutable revision banner (`data-spec-revision-banner="true"`) with a direct link (`data-spec-latest-link="true"`) to the current/latest specification URL, and MUST disable mutable head-only actions (such as opening a new approval decision) when `{rev}` is older than the current head revision.
- Non-numeric, non-positive (`rev <= 0`), or nonexistent revision numbers, as well as specifications backed by revoked or quarantined source materials, MUST return `404 Not Found`.

#### Scenario: Pinned spec revision renders immutable snapshot with repository badge and link to latest version
- **GIVEN** an authenticated user and spec `checkout-api` in `payments/ledger` with immutable revision 2 containing `"Snapshot V2 content"` and current head revision 3 containing `"Head V3 content"`
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api/revisions/2`
- **THEN** the server returns `200 OK` rendering `"Snapshot V2 content"` (and NOT `"Head V3 content"`), displays the source repository badge for `payments/ledger`, displays the pinned revision badge for revision 2 and the exact spec ID, displays the immutable revision banner linking to `/payments/ledger/specs/checkout-api`, and omits the mutable head open-decision form.

#### Scenario: Nonexistent, invalid, or revoked-material spec revision returns 404
- **GIVEN** an authenticated user, spec `checkout-api` in `payments/ledger` with revisions 1..2, and spec `revoked-spec` whose `source_material_id` has `exposure = revoked`
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api/revisions/0`, `GET /payments/ledger/specs/checkout-api/revisions/99`, `GET /payments/ledger/specs/checkout-api/revisions/abc`, and `GET /payments/ledger/specs/revoked-spec/revisions/1`
- **THEN** every request returns `404 Not Found`.

### Requirement: Direct Link Isolation from ctx_repo Cookie and In-Place Login Reload (SDD-97)
Direct navigation to any hierarchical URL (`/<project>/...`, `/<project>/<repo>/...`) or any legacy flat entity link (`/specs/{slug_or_uuid}`, `/specs/{slug_or_uuid}/revisions/{rev}`, `/tasks/{id_or_ticket}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`, `/review/{id}`) MUST be completely isolated from the `ctx_repo` cookie:
- The server MUST NEVER read `ctx_repo` to resolve, filter, or reject the target entity on direct links.
- The server MUST NEVER emit a `Set-Cookie` header for `ctx_repo` when serving direct links or compatibility redirects.
- Unauthenticated HTML requests to direct links MUST render the isolated in-place login page (`renderLoginPage` with `#login-form`) strictly before querying the database, without redirecting to `/inbox` or `/login`, so after session creation via `POST /api/v1/auth/session` the browser reloads the exact requested direct URL.

#### Scenario: Direct link from SDD-25 ignores conflicting ctx_repo cookie and preserves cookie untouched
- **GIVEN** an authenticated user whose browser carries cookie `ctx_repo=other-project/other-repo` and a spec `sdd-25-spec` in `payments/ledger` pinned at revision 2 (referenced from `SDD-25`)
- **WHEN** the user requests `GET /payments/ledger/specs/sdd-25-spec/revisions/2` with cookie `ctx_repo=other-project/other-repo`
- **THEN** the server returns `200 OK` displaying the exact spec ID, source repository badge `payments/ledger`, and immutable revision 2 content, and the HTTP response contains NO `Set-Cookie` header modifying `ctx_repo`.

#### Scenario: Clean unauthenticated session renders in-place login and reloads exact direct revision URL after login
- **GIVEN** a clean browser session with no `sdd_session` cookie and no `ctx_repo` cookie, and spec `sdd-25-spec` in `payments/ledger` with immutable revision 2
- **WHEN** the unauthenticated user requests `GET /payments/ledger/specs/sdd-25-spec/revisions/2`, then posts valid credentials to `POST /api/v1/auth/session`, and reloads `GET /payments/ledger/specs/sdd-25-spec/revisions/2` with the issued `sdd_session` cookie
- **THEN** the initial unauthenticated request returns `200 OK` with `#login-form` and `window.location.reload()` (no `Location: /inbox` redirect and no spec content leaked), and the post-login reload of `/payments/ledger/specs/sdd-25-spec/revisions/2` returns `200 OK` rendering the exact spec ID, `payments/ledger` badge, and revision 2 snapshot.

#### Scenario: Legacy flat direct entity link ignores ctx_repo cookie when resolving target
- **GIVEN** an authenticated user with cookie `ctx_repo=other/repo` and a unique spec `billing-api` owned by `payments/ledger`
- **WHEN** the user requests `GET /specs/billing-api` with cookie `ctx_repo=other/repo`
- **THEN** the server ignores `ctx_repo`, responds with `302 Found` and `Location: /payments/ledger/specs/billing-api`, and emits no `Set-Cookie` header for `ctx_repo`.

### Requirement: Legacy Flat Route 302 Canonical Redirects and ACL-Filtered Disambiguation Without Existence Oracle
Legacy flat detail routes (`GET /tasks/{id_or_ticket}`, `GET /specs/{slug_or_uuid}`, `GET /specs/{slug_or_uuid}/revisions/{rev}`, `GET /adrs/{id}`, `GET /proposals/{id}`, `GET /pages/{id}`, `GET /reviews/{id}`, and `GET /review/{id}`) MUST provide backward compatibility without introducing an existence oracle:
- The server MUST authenticate the request strictly before querying the database.
- When the target identifier unambiguously matches a single object accessible to the current actor (and that object has valid canonical project/repo ownership), the server MUST respond with `302 Found` (`Cache-Control: no-store`) whose `Location` header is produced by `internal/contracts` and preserves safe query parameters (such as `?snapshot=...`, `?view=...`, `?return_to=...`, stripping only redundant `?repo=` when redirecting to a repo-scoped spec URL).
- When a legacy `/specs/{slug}`, `/specs/{slug}/revisions/{rev}`, or `/tasks/{ticket}` path matches multiple objects accessible to the current actor, the server MUST respond with `200 OK` (`Cache-Control: no-store`, strict CSP) rendering the pure-Go `templ` disambiguation page (`views.DisambiguationPage`, `data-disambiguation="true"`) containing ONLY candidates accessible to the current actor, each linking directly to its canonical URL.
- When an object does not exist, is denied by actor ACL (`canAccessTaskMail`), or is backed by revoked/quarantined material, the server MUST respond with unified `404 Not Found` and MUST NEVER emit a `302 Found` redirect, `403 Forbidden`, or disambiguation entry exposing the inaccessible object.

#### Scenario: Legacy flat routes redirect 302 to canonical URLs while preserving query parameters
- **GIVEN** an authenticated user with access to project `payments` and repo `payments/ledger`, containing task `SDD-25` (UUID `t1`), repo spec `checkout-api` (UUID `s1`, rev 2), platform ADR `adr1`, service ADR `adr2`, proposal `prop1`, action page `page1`, and review on task `t1`
- **WHEN** the user requests `GET /tasks/<t1>?view=docs`, `GET /tasks/sdd-25`, `GET /specs/<s1>`, `GET /specs/checkout-api/revisions/2`, `GET /adrs/<adr1>`, `GET /adrs/<adr2>`, `GET /proposals/<prop1>`, `GET /pages/<page1>?return_to=/inbox`, and `GET /reviews/<t1>?snapshot=<64hex>`
- **THEN** each route responds with `302 Found`, `Cache-Control: no-store`, and the exact canonical `Location`: `/payments/tasks/SDD-25?view=docs`, `/payments/tasks/SDD-25`, `/payments/ledger/specs/checkout-api`, `/payments/ledger/specs/checkout-api/revisions/2`, `/payments/adrs/<adr1>`, `/payments/ledger/adrs/<adr2>`, `/payments/proposals/<prop1>`, `/payments/pages/<page1>?return_to=%2Finbox`, and `/payments/reviews/SDD-25?snapshot=<64hex>`.

#### Scenario: Ambiguous legacy /specs/{slug} renders pure-Go templ disambiguation page for accessible specs
- **GIVEN** an authenticated user and two accessible specifications with `slug = "checkout-api"` in `payments/ledger` and `payments/billing`
- **WHEN** the user requests `GET /specs/checkout-api`
- **THEN** the server responds with `200 OK`, `Cache-Control: no-store`, strict CSP, `data-disambiguation="true"`, zero inline `style=""`, and direct links to both `/payments/ledger/specs/checkout-api` and `/payments/billing/specs/checkout-api`.

#### Scenario: Ambiguous legacy /tasks/{ticket} across projects renders disambiguation page
- **GIVEN** an authenticated user and two tasks with identical `ticket_key = "OPS-10"` in two distinct projects `payments` and `core`
- **WHEN** the user requests `GET /tasks/OPS-10`
- **THEN** the server responds with `200 OK` rendering the disambiguation page with direct links to `/payments/tasks/OPS-10` and `/core/tasks/OPS-10`.

#### Scenario: Unauthorized or revoked target returns unified 404 and never leaks in 302 Location or disambiguation
- **GIVEN** a restricted action page `page-secret` in project `payments` accessible only to `admin`, a revoked-material spec `shared-slug` in `payments/secret-repo`, and an active spec `shared-slug` in `payments/public-repo`
- **WHEN** a non-admin member requests `GET /pages/<page-secret>`, `GET /payments/pages/<page-secret>`, `GET /pages/<nonexistent-uuid>`, and `GET /specs/shared-slug`
- **THEN** `GET /pages/<page-secret>`, `GET /payments/pages/<page-secret>`, and `GET /pages/<nonexistent-uuid>` all return identical `404 Not Found` (zero `302` redirects and zero `Location` leakage), and `GET /specs/shared-slug` redirects `302 Found` directly to `/payments/public-repo/specs/shared-slug` without revealing `payments/secret-repo` in any disambiguation list.
