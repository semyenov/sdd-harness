# Capability: action-pages

## ADDED Requirements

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
