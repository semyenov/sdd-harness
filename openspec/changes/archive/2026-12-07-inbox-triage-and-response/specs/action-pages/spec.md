# Capability: action-pages

## ADDED Requirements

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
When `control-plane` renders `GET /s/{slug}`, it SHALL present the document title and revision first on narrow screens (`@media (max-width: 1039px)`), followed by a collapsed-by-default native `<details>` `"Оглавление"` and the spec passport before the body while preserving the 2-column `.tg-split` layout on desktop (`>= 1040px`), and across `/inbox`, `/tasks`, `/proposals`, `/p/{id}`, `/t/{id}`, and `/events` it SHALL omit redundant technical route suffixes `(/p)`, `(/t)`, `(/r)` from card/link labels where the destination is already clear while preserving all actual route `href` targets and required test hooks.

#### Scenario: Мобильная разметка `/s/{slug}` выводит заголовок перед свернутым оглавлением и паспортом, а карточки не содержат лишних суффиксов
- **GIVEN** спецификация `/s/{slug}` с заголовками `##` и `###`, открытая задача в `/tasks` с ожидающим согласованием и активная очередь `/inbox`
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, `GET /inbox` и `GET /tasks`
- **THEN** `/s/{slug}` сохраняет `.tg-split` и `.tg-aside` для десктопа, включает свернутый `<details class="tg-spec-mobile-toc">` `"Оглавление"` без атрибута `open` и CSS-правила `@media (max-width: 1039px)` с порядком заголовок -> оглавление -> паспорт -> текст, а карточки `/inbox` и `/tasks` сохраняют рабочие ссылки на `/p/{id}`, `/t/{id}`, `/r/{id}` без избыточных суффиксов `(/p)` и `(/t)` в тексте ссылок.

## MODIFIED Requirements

### Requirement: Живая панель активных агентов в Go SSR `/inbox` и `/tasks` с соблюдением ACL
When an authenticated user opens `GET /inbox` or `GET /tasks` while active unexpired `agent_leases` exist, `control-plane` SHALL render a compact 1-line `"Активные агенты"` summary strip above the queue showing the count of active agents, the count of waiting agents with direct ACL-verified links to open `/p/{id}` pages (only when the viewer passes audience ACL for that page), and explicit conflict summaries when present, and SHALL place the detailed per-agent rows (resolved actor name, executor badge, logical `worktree_key`/branch, SDD phase, state, heartbeat, thread link, and the CSRF-protected `POST /leases/release` `"Освободить"` control for the owner or `RoleAdmin`) inside a native collapsed-by-default `<details>` element.

#### Scenario: Компактная 1-строчная сводка активных агентов с ACL-проверенными ссылками и деталями в `<details>`
- **GIVEN** активный lease `dev-1` (`agy`, `state=waiting_human`, с конфликтом) привязан к открытой `restricted` странице `P1` (видимой `dev-1` и `admin-1`, но скрытой от `dev-2`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** оба видят компактную полосу `"Активные агенты"` со сводкой в 1 строку, индикатором конфликта и нативным `<details>` (без атрибута `open`), содержащим подробную строку `Developer 1` / `Агент · agy`, при этом `dev-1` получает прямую ссылку на `/p/P1` и кнопку `"Освободить"`, а `dev-2` не получает ссылку на скрытую `restricted` страницу и не может освободить чужой lease.

### Requirement: Серверная подсветка кода на чистом Go и автоматическое оглавление `h2`/`h3` в Markdown
When `control-plane` renders Markdown content on `/s/{slug}`, `/p/{id}`, or `/t/{id}`, it SHALL highlight fenced code blocks with known languages server-side in pure Go using CSS classes (`.chroma`) and a copy-code control, fall back safely to HTML-escaped code for unknown languages, escape all raw HTML in Markdown and code blocks fail-closed, wrap tables in a scrollable container (`.tg-table-wrap`), assign deterministic unique anchor `id` attributes to `<h2>`, `<h3>`, and `<h4>` headings (including OpenSpec `Scenario:` headings), populate the table of contents (`.tg-toc`) exclusively from `<h2>` and `<h3>` headings, and leave `<h1>` headings without `id` attributes and unaltered.

#### Scenario: Подсветка Go-кода, якоря на `<h4>` `Scenario:` без попадания в `.tg-toc` и сохранность `<h1>`
- **GIVEN** спецификация `/s/{slug}` с названием `"API Guide"`, отличающимся заголовком `# Overview`, разделами `## Architecture`, `### Auth Flow`, `#### Scenario: Token refresh`, блоком ````go` с кодом и raw-тегом `<script>alert(1)</script>`
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`
- **THEN** блок Go-кода рендерится с классами `.chroma` и кнопкой копирования, сырой `<script>alert(1)</script>` экранирован, `<h1>Overview</h1>` сохраняется без атрибута `id`, заголовок `<h4>` получает детерминированный `id="sec-scenario-token-refresh"`, а оглавление `.tg-toc` содержит якорные ссылки только на `Architecture` и `Auth Flow` и не включает `Scenario: Token refresh` или `Overview`.

### Requirement: Отдельная чистая Go SSR-страница ленты событий `/events` с фильтрацией по ACL
When a user requests `GET /events`, `control-plane` SHALL enforce authentication before reading any events from storage (rendering `login.html` when unauthenticated), load the requested window newest-first via cursor pagination (`before_id` corresponding to `seq < before_id`, defaulting to the latest window), filter every loaded event through `canActorSeeEvent` so restricted events are never revealed on any page, render a pure-Go SSR editorial feed with category tabs (`all`, `mail`, `tasks`, `specs`, `system`), literal metadata search (`q`), explicit search-window depth labeling (scanned window and shown count) with accurate empty states, a standard GET `"Ранее"` pagination link (`before_id`) preserving `category` and `q`, deep links to related SSR pages (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`, `/tasks`), and a `"События"` link in `.tg-topnav`, preserving exact `Content-Security-Policy` and `Cache-Control: no-store`.

#### Scenario: Страница `/events` защищена до чтения БД, показывает глубину окна и пагинирует "Ранее" с соблюдением ACL
- **GIVEN** в журнале событий записано более одного окна/страницы событий, включая более старое командное событие `spec.updated` и более старое приватное `restricted`-событие `action_page.responded` для `admin-1` (недоступное `dev-2`)
- **WHEN** неавторизованный клиент, затем `admin-1` и `dev-2` открывают `GET /events?category=all&q=...` и переходят по GET-ссылке `"Ранее"` (`before_id=...`)
- **THEN** неавторизованный запрос получает только форму входа `id="login-form"` без событий, авторизованные страницы явно отображают подпись окна (`Поиск по недавним событиям`, сколько просмотрено и показано) и сохраняют `category` и `q` в ссылке `"Ранее"`, переход по `before_id` возвращает более ранние события с точным пустым состоянием при отсутствии совпадений, `admin-1` видит старое приватное событие, а `dev-2` не видит чужое `restricted`-событие ни на первой, ни на последующих страницах пагинации.
