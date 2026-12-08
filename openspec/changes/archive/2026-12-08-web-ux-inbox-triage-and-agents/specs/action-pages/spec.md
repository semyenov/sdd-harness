# Capability: action-pages

## MODIFIED Requirements

### Requirement: Живая панель активных агентов в Go SSR `/inbox` и `/tasks` с соблюдением ACL
When an authenticated user opens `GET /inbox` or `GET /tasks`, `control-plane` SHALL NOT render the heavy active-agents strip (`.tg-agents-strip` / `.tg-agents-bar` / `<details class="tg-agents-details">`) in the page body so the top of the viewport stays focused on mail and tasks; instead, live active-agent visibility SHALL be provided via the `#tg-nav-agents` top-navigation indicator linking to the dedicated `/agents` operator console (as specified in `agent-live-activity-ui`). On `GET /tasks`, each task card with an active lease SHALL continue to render a compact badge with agent progress and current activity summary when present, enforcing strict ACL for all displayed fields.

#### Scenario: Чистая шапка `/inbox` и `/tasks` без блока `.tg-agents-strip` и сохранение бейджа агента в карточке задачи на `/tasks`
- **GIVEN** активный lease `dev-1` (`agy`, `phase=implement`, `state=working`, `activity_summary="run_command go test"`, `task_progress="3/5"`) привязан к задаче `T1` (`SDD-42`, `"Улучшить статус агентов"`)
- **WHEN** авторизованный участник открывает `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** в теле `/inbox` и `/tasks` отсутствует секция `.tg-agents-strip` и свернутый `<details class="tg-agents-details">`, в верхнем меню обеих страниц присутствует живой пункт `id="tg-nav-agents"` (`href="/agents"`) с `data-count="1"` и `data-agents-state="working"`, а на `/tasks` карточка задачи `T1` по-прежнему отображает компактный бейдж активного агента с прогрессом `3/5` и текущей активностью `run_command go test`.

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

## ADDED Requirements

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
