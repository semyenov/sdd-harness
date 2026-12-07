# Delta Specification: action-pages (ui-lists-filters-polish)

## ADDED Requirements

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
When `control-plane` renders the unauthenticated login page (`login.html`), it SHALL include `{{themeBootScript}}` in `<head>` (reading only the `sdd_theme` preference without storing auth tokens in `localStorage` or `sessionStorage`) and an accessible `<label for="token-input">` linked to `#token-input` while keeping the page strictly isolated from authenticated counters, SSE attributes, and protected content; `control-plane` SHALL render `.tg-agents-strip` in both `/inbox` and `/tasks` through a single shared template helper `activeAgentsStrip` preserving ACL and `return_to`; and `control-plane` SHALL replace inline `style="..."` attributes in `inbox.html`, `tasks.html`, `proposals.html`, `specs.html`, `login.html`, `agents_strip.html`, and `hubUIFooterHTML` with reusable utility CSS classes in `styles.css`.

#### Scenario: Страница входа применяет тему без FOUC и содержит доступный `label` без утечки данных
- **GIVEN** неавторизованный браузер без cookie `sdd_session`
- **WHEN** пользователь запрашивает `GET /s/{slug}` или `GET /tasks`
- **THEN** сервер отвечает `200 OK` с `Content-Security-Policy` и `Cache-Control: no-store`, HTML содержит `{{themeBootScript}}` (`sdd_theme`), `<label` с `for="token-input"` и форму `id="login-form"`, не содержит `localStorage.setItem`, `sessionStorage`, `data-stream-epoch`, `data-count=`, защищенных данных и inline-атрибутов `style="`.

#### Scenario: Панель активных агентов рендерится общим helper в `/inbox` и `/tasks` без inline-стилей
- **GIVEN** активный `agent_lease` в статусе `waiting_human` с открытой страницей `/p/{id}` и авторизованный владелец lease
- **WHEN** пользователь открывает `GET /inbox` и `GET /tasks` (а также `GET /proposals` и `GET /specs`)
- **THEN** `/inbox` и `/tasks` рендерят идентичную структуру `.tg-agents-strip` через `activeAgentsStrip` с корректным `return_to` (`/inbox` и `/tasks` соответственно), ACL-проверенной ссылкой на `/p/{id}` и CSRF-формой `/leases/release`, а в отрендеренном HTML страниц `/inbox`, `/tasks`, `/proposals`, `/specs` и `login.html` отсутствуют inline-атрибуты `style="`.
