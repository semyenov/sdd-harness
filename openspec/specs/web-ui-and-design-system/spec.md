# Capability: web-ui-and-design-system

Серверный веб-интерфейс и дизайн-система CTX Hub реализуются исключительно на чистом Go SSR с встроенными статическими ассетами, строгим CSP и единой визуальной грамматикой для списковых и детальных страниц. Спецификация фиксирует актуальные инварианты верстки, палитры, компактного хрома, 3-поясных карточек `.tg-ucard` и прогрессивных клиентских взаимодействий.

## Requirements

### Requirement: Чистый Go SSR, строгий CSP и встроенные статические ассеты
Веб-интерфейс CTX Hub MUST рендериться на чистом Go (`html/template` и `a-h/templ`) с локально встроенным HTMX (`allowEval=false`, `selfRequestsOnly=true`) и встроенными ассетами `styles.css` и `ui_enhance.js` через `internal/web.AssetRegistry`, без сред выполнения Node.js, Bun, TypeScript или Python. Статические ассеты SHALL раздаваться по content-hashed маршрутам `/assets/<name>.<hash12>.<ext>` с заголовками `ETag`, `Cache-Control: public, max-age=31536000, immutable`, `X-Content-Type-Options: nosniff` и поддержкой `304 Not Modified`. Все HTML-страницы MUST возвращать `Cache-Control: no-store` и строгий заголовок `Content-Security-Policy` (`default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`), не содержать inline-атрибутов `style=""`, внешних URL (`http://`/`https://`), `<img>` и `data:image/`, а неавторизованным запросам отдавать изолированную форму входа (`#login-form`) строго до чтения данных из БД. Серверный рендеринг Markdown (`goldmark` + `Chroma`) MUST экранировать сырой HTML, формировать дедуплицированное оглавление `.tg-toc` только из заголовков `h2`/`h3` и пропускать подсветку блоков кода размером свыше 64 KB.

#### Scenario: Авторизованный и неавторизованный SSR-ответ соблюдает CSP, кэширование и изоляцию входа
- **GIVEN** запущенный `ctx-serve` со встроенными ассетами и закрытой спецификацией `/s/split-spec`
- **WHEN** неавторизованный клиент запрашивает `GET /s/split-spec`, а затем авторизованный клиент загружает `/s/split-spec` и content-hashed `/assets/styles.<hash>.css` с повторным запросом по `If-None-Match`
- **THEN** неавторизованный ответ возвращает `200 OK`, строгий `Content-Security-Policy`, `Cache-Control: no-store` и только `#login-form` без данных спецификации, счетчиков и SSE-атрибутов; авторизованный ответ не содержит `style=""` и внешних ресурсов; ассет отвечает `Cache-Control: public, max-age=31536000, immutable` и `304 Not Modified` при совпадении `ETag`.

#### Scenario: Markdown-документ экранирует XSS, подсвечивает код и строит безопасное оглавление .tg-toc
- **GIVEN** спецификация с заголовками `h1`/`h2`/`h3`, повторяющимися названиями секций, встроенным `<script>alert(1)</script>`, блоком кода `go` и блоком кода размером свыше 64 KB
- **WHEN** авторизованный пользователь открывает `/specs/{slug}`
- **THEN** сырой `<script>alert(1)</script>` не попадает в HTML, небольшой блок `go` рендерится в `<pre class="chroma"><code>` с кнопкой `data-copy-code`, блок свыше 64 KB пропускает токенизацию Chroma, а `.tg-toc` включает только `h2`/`h3` с уникальными якорями `#sec-...`.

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

All browser-facing detail pages MUST use full canonical resource prefixes (`/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`, `/proposals/{id}`), and legacy single-letter short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST NOT be registered on the router.

#### Scenario: Canonical detail routes serve SSR pages and legacy short routes return 404

- **WHEN** an authenticated user requests `/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/reviews/{id}`, or `/proposals/{id}`
- **THEN** the server responds with `200 OK` and renders the corresponding SSR detail page with canonical links
- **AND** requests to removed legacy short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) return `404 Not Found`.

#### Scenario: Generated links across Web UI, API responses, and CLI use canonical full URLs

- **WHEN** the server renders HTML lists, SVG diagrams, search results, notifications, or API path fields (`thread_path`, `message_path`, `page_path`), or the CLI prints links to tasks, specs, pages, or reviews
- **THEN** all generated links use `/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, and `/reviews/{id}` without single-letter prefixes.

### Requirement: Styled HTML Error Pages for Browser Routes
The Web UI SHALL render styled, theme-aware, CSP-compliant HTML error pages for HTTP 4xx and 5xx errors on browser routes (including unknown routes, missing resources, forbidden actions, method not allowed, and server errors), while preserving the exact HTTP status code.

#### Scenario: Unknown browser route returns styled 404 HTML page
- **WHEN** a browser requests an unknown route such as `/nonexistent` or `/t/some-task-id`
- **THEN** the server responds with HTTP status `404` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML contains the `404` status code, a Russian heading and explanation, and navigation links to `/inbox` and `/tasks`
- **AND** the response sets a strict `Content-Security-Policy` header and contains no inline `style=` attributes and no `http://` URLs

#### Scenario: Missing browser resource returns styled 404 HTML page
- **WHEN** an authenticated browser requests a missing resource such as `/tasks/<missing-id>`, `/proposals/<missing-id>`, `/specs/<missing-slug>`, `/pages/<missing-id>`, or `/reviews/<missing-id>`
- **THEN** the server responds with HTTP status `404` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML renders inside the authenticated top navigation shell with links to `/inbox` and `/tasks`

#### Scenario: Forbidden browser action returns styled 403 HTML page
- **WHEN** a browser request is rejected with HTTP `403` (for example, viewer role attempting a restricted action or non-admin submitting a team management form)
- **THEN** the server responds with HTTP status `403` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML displays the `403` status code and a clear Russian explanation

#### Scenario: Server error on browser route returns styled 500 HTML page
- **WHEN** a browser route encounters an internal server error (`500`)
- **THEN** the server responds with HTTP status `500` and `Content-Type: text/html; charset=utf-8`
- **AND** the HTML renders a standalone centered error card without requiring database queries for the navigation shell

#### Scenario: API routes and JSON clients continue receiving JSON errors
- **WHEN** a client requests an unknown `/api/...` route or sends `Accept: application/json` to a missing route
- **THEN** the server responds with HTTP status `404` and a JSON `Content-Type` (`application/problem+json` or `application/json`)
- **AND** the response body is valid JSON rather than HTML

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
