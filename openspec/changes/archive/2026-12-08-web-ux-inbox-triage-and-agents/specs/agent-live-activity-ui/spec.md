# Capability: agent-live-activity-ui

## MODIFIED Requirements

### Requirement: agent-live-activity-ui
`control-plane` SHALL provide live agent activity visibility through a dedicated top-navigation indicator (`#tg-nav-agents`) across all authenticated Go SSR pages and a full pure-Go SSR operator console at `GET /agents` (replacing the heavy `.tg-agents-strip` block previously embedded in `/inbox` and `/tasks`), preserving strict authentication before database reads, `Cache-Control: no-store`, strict `Content-Security-Policy`, audience ACL, and zero-polling SSE soft-refresh updates.

#### Scenario: Перенос мониторинга активных агентов из `/inbox` и `/tasks` в топбар и операторский пульт `/agents`
- **GIVEN** активный lease `dev-1` (`agy`, `phase=implement`, `state=working`, `task_progress="2/5"`, `activity_summary="edit_file internal/api/agents_page.go"`)
- **WHEN** `dev-1` открывает `GET /inbox`, `GET /tasks` и `GET /agents` с cookie `sdd_session`
- **THEN** `/inbox` и `/tasks` не рендерят `.tg-agents-strip` в теле страницы, все три страницы содержат в верхнем меню `#tg-nav-agents` (`href="/agents"`, `data-count="1"`, `data-agents-state="working"`), а `/agents` отображает полноценную карточку агента с прогрессбаром `<progress>` и элементами управления.

## ADDED Requirements

### Requirement: Раздел "Агенты" в верхнем меню с живым индикатором состояния, хоткеем и `Cmd+K`
When `control-plane` renders `hubTopNavHTML` on any authenticated Go SSR page, it SHALL include the `"Агенты"` navigation link (`id="tg-nav-agents"`, `href="/agents"`, `class="active"` when on `/agents`) displaying `data-count="<N>"` whenever at least one active unexpired agent lease exists and setting `data-agents-state` according to severity priority: `"danger"` when any active lease has a non-empty `conflict_summary`, else `"warn"` when any active lease is waiting for a human response (`waiting_human`), else `"working"` when active leases exist without conflicts or waiting states (omitting `data-count` and `data-agents-state` when zero active leases exist). `ui_enhance.js` SHALL bind the keyboard shortcut `g a` to navigate to `/agents`, SHALL list `"Агенты"` (`/agents`) in the `Cmd+K` command palette, and SHALL synchronize `#tg-nav-agents` (`data-count` and `data-agents-state`) on every SSE soft-refresh across all pages.

#### Scenario: Индикатор `#tg-nav-agents` отражает приоритет состояний `working`, `warn` и `danger`
- **GIVEN** в `control-plane` последовательно меняются активные lease: (1) 0 активных агентов, (2) 1 работающий агент без конфликтов, (3) добавлен агент в состоянии `waiting_human`, (4) у агента появился `conflict_summary="overlap in inbox.html"`
- **WHEN** авторизованный пользователь открывает `GET /inbox` на каждом шаге
- **THEN** в шаге (1) `#tg-nav-agents` не имеет атрибутов `data-count` и `data-agents-state`, в шаге (2) имеет `data-count="1"` и `data-agents-state="working"`, в шаге (3) имеет `data-count="2"` и `data-agents-state="warn"`, а в шаге (4) имеет `data-count="2"` и `data-agents-state="danger"`.

#### Scenario: Хоткей `g a` и пункт "Агенты" в палитре `Cmd+K`
- **GIVEN** встроенный скрипт `ui_enhance.js` и футер `hubUIFooterHTML`
- **WHEN** проверяются встроенные ассеты навигации
- **THEN** `ui_enhance.js` сопоставляет последовательность `g` + `a` маршруту `"/agents"` и включает пункт `"Агенты"` (`href: "/agents"`) в `collectCmdkItems()`, а подсказка хоткеев в `hubUIFooterHTML` содержит клавишу `a`.

### Requirement: Операторский пульт активных агентов на странице `GET /agents` с фильтрами, карточками и строгим ACL
When a browser requests `GET /agents`, `control-plane` SHALL verify `sdd_session` authentication strictly before any database lookups (rendering the minimal login form with `Cache-Control: no-store` and strict `Content-Security-Policy` when unauthenticated without leaking lease or task data). For authenticated users, `GET /agents` SHALL render a standalone pure-Go SSR operator console with `Cache-Control: no-store`, strict `Content-Security-Policy`, and zero inline `style="..."` attributes containing:
1. A top summary filter bar `#agents-filter-tabs` supporting query parameter `filter=all|waiting|working|conflicts` (defaulting unknown values to `all`) with HTMX boost (`hx-target="#agents-list-wrap"`, `hx-select="#agents-list-wrap"`, `hx-select-oob="#agents-filter-tabs"`, `hx-push-url="true"`) and full fallback to standard `GET /agents?filter=...`, showing counts for `"Все"`, `"Ждут ответа"`, `"В работе"`, and `"Конфликты"`.
2. Full-featured agent cards (`.tg-agent-card` inside `#agents-list-wrap`, without collapsed `<details>`) displaying actor name, executor badge (`agy`/`codex`/`pi-go`), state, localized Russian SDD phase (`Спецификация`/`Реализация`/`Ревью`), native `<progress class="tg-agent-progress-bar" value="N" max="M">` alongside `N/M` when `task_progress` parses as valid `N/M` (`M > 0`, `0 <= N <= M`) and omitting `<progress>` otherwise, linked task `/t/{id}` with `TicketKey`/`TaskTitle`, branch/worktree with one-click copy control (`data-copy-text`), safe `activity_summary`, latest ACL-verified L0 `status_note`, relative heartbeat with exact UTC in `title="..."` and stale-heartbeat highlight (`.is-stale` when older than 5 minutes), file conflict highlight (`.is-conflict`), and direct actions `"Ответить ->"` (only when `/p/{id}` passes viewer ACL), `"Тред задачи"` (without `(/p)`/`(/t)` suffixes), and `"Освободить"` (`POST /leases/release` with CSRF token and `return_to=/agents`, only for lease owner or `RoleAdmin`).

#### Scenario: Защита `GET /agents` до чтения БД и полноценный рендер карточек, фильтров, `<progress>` и подвисшего heartbeat
- **GIVEN** в `control-plane` есть два активных lease: lease `dev-1` (`agy`, `phase=implement`, `state=waiting_human`, `task_progress="2/5"`, `activity_summary="edit_file internal/api/agents_page.go"`, `conflict_summary="overlap in styles.css"`, heartbeat 8 минут назад, привязан к задаче `T1` с командной L0-заметкой `status_note` и открытой командной страницей `P1`) и lease `admin-1` (`codex`, `phase=spec`, `state=working`, `task_progress="invalid"`, heartbeat 10 секунд назад)
- **WHEN** неавторизованный браузер запрашивает `GET /agents`, затем `dev-1` открывает `GET /agents`, `GET /agents?filter=waiting`, `GET /agents?filter=working` и `GET /agents?filter=conflicts`
- **THEN** неавторизованный ответ возвращает минимальную форму входа `id="login-form"` с `Cache-Control: no-store` без данных lease и без `data-count=`; авторизованный `GET /agents` рендерит `#agents-filter-tabs` со счетчиками (`Все` 2, `Ждут ответа` 1, `В работе` 1, `Конфликты` 1), карточку `dev-1` без `<details>` с `Агент · agy`, `Реализация`, `<progress class="tg-agent-progress-bar" value="2" max="5"`, ссылкой `/t/T1`, кнопкой копирования ветки `data-copy-text`, текстом `activity_summary` и `status_note`, подсветкой `.is-stale` (heartbeat > 5 мин) с точным UTC в `title="..."`, подсветкой `.is-conflict`, кнопками `"Ответить ->"` (`/p/P1`), `"Тред задачи"` и формой `POST /leases/release` с `return_to=/agents`, карточку `admin-1` без `<progress>` (для невалидного `task_progress`) и без кнопки `"Освободить"`, фильтры `waiting`/`working`/`conflicts` оставляют только соответствующие карточки, а в HTML отсутствуют inline `style="..."` и суффиксы `(/p)`/`(/t)`.

#### Scenario: Строгий ACL на `GET /agents` и освобождение lease через `POST /leases/release` с возвратом на `/agents`
- **GIVEN** активный lease `dev-1` привязан к `restricted` странице `P_restr` (скрытой от `dev-2`) и имеет свежую `restricted` заметку `status_note` `"Приватный статус dev-1"`
- **WHEN** `dev-2` открывает `GET /agents`, а затем `dev-1` отправляет `POST /leases/release` с валидным CSRF-токеном и `return_to=/agents`
- **THEN** `dev-2` видит карточку lease без ссылки `/p/P_restr`, без текста `"Приватный статус dev-1"` и без кнопки `"Освободить"`, а `POST /leases/release` от `dev-1` освобождает lease и отвечает `303 See Other` с `Location: /agents`.

### Requirement: Живое SSE soft-refresh обновление `/agents` и синхронизация `#tg-nav-agents` на всех страницах
When `ui_enhance.js` receives SSE events, it SHALL register `"/agents": "#agents-list-wrap"` in `SOFT_REFRESH_TARGETS`, SHALL handle `agent_lease.updated` in silent mode (triggering debounced soft-refresh without displaying `#tg-sse-toast` and without spamming toasts on non-list pages), SHALL refresh `#agents-list-wrap` on `/agents` upon `agent_lease.updated` and `action_page.*` events without toast spam, and SHALL synchronize `#tg-nav-agents` (`data-count` and `data-agents-state`) alongside `#tg-nav-inbox`, `#tg-nav-proposals`, and `#agents-filter-tabs` (when on `/agents`) from the same single HTMX GET HTML response via safe DOM parsing (`DOMParser` + `importNode` + `replaceChildren`, without `innerHTML` and without extra HTTP requests).

#### Scenario: `ui_enhance.js` обновляет `#agents-list-wrap`, `#agents-filter-tabs` и `#tg-nav-agents` из одного ответа soft-refresh без спама тостами
- **GIVEN** встроенный ассет `ui_enhance.js` и авторизованные страницы `/agents`, `/inbox` и `/tasks`
- **WHEN** проверяются встроенный скрипт `ui_enhance.js` и разметка страниц
- **THEN** `SOFT_REFRESH_TARGETS` содержит `"/agents": "#agents-list-wrap"`, `describeSSEEvent` обрабатывает `agent_lease.updated` в тихом режиме (`silent: true`) и обрабатывает `action_page.created` / `action_page.responded`, `syncNavCountersFromHTML` обновляет `data-count` и `data-agents-state` у `#tg-nav-agents` на всех страницах и безопасно обновляет `#agents-filter-tabs` на `/agents` из того же `xhr.responseText` без `innerHTML` и без дополнительных HTTP-запросов.
