# Design: web-ux-inbox-triage-and-agents

## Architecture

Изменение затрагивает presentation-слой Go SSR (`internal/api`) и встроенные статические ассеты (`internal/api/templates/*`), без изменения схемы БД и без изменения REST JSON-контрактов `/api/v1/*`. Добавляется новый Go SSR маршрут `GET /agents` и расширяется список разрешенных `return_to` в `POST /leases/release`.

### 1. Двухзонный `/inbox` и чистая шапка без бежевого блока агентов (`inbox_page.go`, `tasks_page.go`, `inbox.html`, `tasks.html`)

1. `buildUnifiedInbox` продолжает возвращать единый отсортированный срез `[]InboxItem` с соблюдением всех фильтров (`scope`, `gate`, `task_id`, `q`) и SQL/store ACL.
2. В `handleGetInboxHTML` при построении `[]inboxItemView` вычисляются дополнительные поля:
   - `NeedsAction bool` -- `true`, если элемент открыт (`!isAnswered && !isClosed` и `isInboxStatusOpen(it.Status)`), имеет уровень гейта `L3`, `L2` или `L1` и требует реакции человека (`action_page`, `review`, `handoff`, либо открытый `thread` с уровнем `L3`/`L2`/`L1`). Элементы с `L0`, отвеченные/закрытые/принятые/завершенные/отклоненные записи и треды без открытого гейта получают `NeedsAction = false`.
   - `WaitingDuration string` -- человекочитаемое время ожидания от `it.UpdatedAt` до `now` ("только что", "12 мин", "3 ч", "2 дн") с точным UTC в `title="..."`.
   - `ActionLabel string` -- контекстная подпись CTA-ссылки ("Ответить" для открытой `action_page`, "Согласовать" для `review`, "Открыть" для `handoff` и `thread`).
3. Разделение на две зоны в `inboxPageView`:
   - `ActionItems []inboxItemView` и `BackgroundItems []inboxItemView` заполняются в режимах `scope == "mine"` и `scope == "all"`.
   - `TwoZoneMode bool` равно `true` для `scope == "mine"` и `scope == "all"` (в `scope == "waiting"` сохраняется плоский список `Items`).
   - Поле `Items` сохраняется в `inboxPageView` для совместимости и проверки пустого состояния (`if not .Items`).
4. Разметка внутри `#inbox-list-wrap`:
   - При `TwoZoneMode`:
     - Если `len(.ActionItems) > 0`, рендерится `<section id="inbox-action-zone" class="tg-inbox-zone tg-inbox-zone-action" aria-label="Требуют действия сейчас">` с заголовком, счетчиком и `<ul class="tg-mail-list tg-mail-list-action">`.
     - Если `len(.BackgroundItems) > 0`, рендерится `<section id="inbox-background-zone" class="tg-inbox-zone tg-inbox-zone-background" aria-label="Фон и архив">` с заголовком, счетчиком и `<ul class="tg-mail-list tg-mail-list-background">`.
     - Все карточки в обеих зонах сохраняют структуру `.tg-mail-list > .tg-mail-item` для клавиатурной навигации `j`/`k`/`Enter` и совместимости с тестами.
     - Карточки в `#inbox-background-zone` получают классы `tg-compact tg-mail-item-muted` и спокойный текстовый мета-ряд вместо набора ярких пилюль, сохраняя бейдж устаревшей версии, статус ответа/закрытия, метку видимости и автора.
5. Удаление тяжелой карточки `ActiveAgents` из `/inbox` и `/tasks`:
   - Из `inbox.html` и `tasks.html` полностью удаляется секция `<section class="tg-agents-strip">...</section>` (и устаревший неиспользуемый `agents_strip.html` / `renderActiveAgentsStrip`).
   - На `/tasks` сохраняется загрузка `byTask` через `loadActiveAgentLeaseViews` для компактного бейджа активного агента внутри каждой карточки задачи.

### 2. Раздел `Агенты` (`/agents`) в верхнем меню и живой индикатор (`page_templates.go`, `ui_enhance.js`, `styles.css`)

1. В `navShellView` и `navShellOpts` добавляются поля:
   - `AgentsCount int` -- общее число активных неистекших lease.
   - `AgentsState string` -- агрегированное состояние для визуального индикатора:
     - `""` -- активных агентов нет (`AgentsCount == 0`);
     - `"danger"` -- есть хотя бы один lease с непустым `ConflictSummary` (приоритет выше);
     - `"warn"` -- конфликтов нет, но есть хотя бы один lease в состоянии `waiting_human` (или привязанный к открытой странице ожидания);
     - `"working"` -- есть активные агенты без конфликтов и без ожидания ответа.
2. В `buildNavShell` (вызывается строго после аутентификации и никогда не вызывается на `login.html`):
   - Если в `navShellOpts` не переданы готовые `AgentsCount`/`AgentsState`, выполняется легкий запрос активных lease через `repo.ListActiveAgentLeases` (без раскрытия `restricted` страниц и `status_note`, так как в топбар попадают только счетчик и общее состояние).
3. В `hubTopNavHTML(active, shell)`:
   - В `.tg-topnav-links` добавляется пункт меню:
     `<a id="tg-nav-agents" href="/agents" ...>Агенты</a>`
     с `class="active"` при `active == "agents"`, `data-count="N"` при `AgentsCount > 0` и `data-agents-state="working|warn|danger"` при `AgentsState != ""`.
   - В `styles.css` оформляется цветная индикация счетчика/точки `#tg-nav-agents`:
     - `[data-agents-state="working"]` -- синий акцентный индикатор;
     - `[data-agents-state="warn"]` -- желтый предупреждающий индикатор;
     - `[data-agents-state="danger"]` -- красный индикатор конфликта.
4. Навигация с клавиатуры и `Cmd+K` (`ui_enhance.js`, `hubUIFooterHTML`):
   - В `collectCmdkItems()` добавляется пункт `{ title: "Агенты", meta: "g a · /agents", href: "/agents" }`.
   - В обработчике последовательности `g` + клавиша добавляется `a: "/agents"`.
   - В `hubUIFooterHTML()` обновляется подсказка хоткеев (`g i/t/a/p/s/e`).

### 3. Операторский пульт агентов `GET /agents` (`agents_page.go`, `templates/agents.html`, `agent_leases.go`)

1. Маршрут `GET /agents` регистрируется в `registerAgentLeaseRoutes` (или в отдельном файле `internal/api/agents_page.go`, вызываемом из роутера).
2. Безопасность и заголовки:
   - Первым шагом вызывается `authenticateHTTPRequest`. При отсутствии валидной сессии возвращается `renderLoginPage` (минимальная форма входа `login.html`) с `Cache-Control: no-store` и `actionPageCSP`, строго до любых чтений из БД (`ListActiveAgentLeases`, `GetTask`, `ListTaskMessages`).
   - Авторизованный ответ также всегда выставляет `Cache-Control: no-store` и `Content-Security-Policy: actionPageCSP`, не содержит inline-атрибутов `style="..."`.
3. Расширение `activeAgentLeaseView` в `agent_leases.go`:
   - `HasTaskProgressBar bool`, `TaskProgressDone int`, `TaskProgressTotal int` -- парсинг `TaskProgress` формата `N/M` (`M > 0`, `0 <= N <= M`). При пустом или нечисловом значении `HasTaskProgressBar = false`.
   - `HasConflict bool` -- `strings.TrimSpace(l.ConflictSummary) != ""`.
   - `IsStaleHeartbeat bool` -- `true`, если `!l.HeartbeatAt.IsZero() && now.Sub(l.HeartbeatAt) > 5*time.Minute`.
   - `CopyWorktreeText string` -- значение для кнопки копирования ветки/worktree (`Branch` или `WorktreeKey`).
   - `WaitingPagePath`, `StatusNote`, `CanRelease` формируются через существующую строгую ACL-логику `loadActiveAgentLeaseViews` (`EnforceACL: true`, `canAccessTaskMail`, owner/admin + cookie session).
4. Фильтрация по query-параметру `filter`:
   - Поддерживаемые значения: `all` (по умолчанию), `waiting` (`ag.IsWaiting`), `working` (`!ag.IsWaiting && ag.State != "idle"` или все не-ожидающие активные: `!ag.IsWaiting`), `conflicts` (`ag.HasConflict`). Неизвестные значения безопасно приводятся к `all`.
   - Счетчики `AllCount`, `WaitingCount`, `WorkingCount`, `ConflictCount` вычисляются по полному списку активных агентов до применения фильтра.
   - В шапке страницы рендерится панель фильтров `<nav id="agents-filter-tabs" class="tg-tabs" aria-label="Фильтр агентов">` со ссылками `Все`, `Ждут ответа`, `В работе`, `Конфликты` и счетчиками. Ссылки используют `href="/agents?filter=..."` (полный fallback без JS) и HTMX-атрибуты `hx-get="/agents?filter=..."`, `hx-target="#agents-list-wrap"`, `hx-select="#agents-list-wrap"`, `hx-swap="outerHTML"`, `hx-push-url="true"`, `hx-select-oob="#agents-filter-tabs"`.
5. Карточки агентов внутри `<div id="agents-list-wrap">`:
   - Вместо свернутого `<details>` рендерится сетка/список полноценных карточек `<ul class="tg-agents-cards">` с элементами `<li class="tg-agent-card ...">` (с модификаторами `.is-conflict`, `.is-waiting`, `.is-stale`).
   - Каждая карточка отображает:
     - Шапку: имя участника (`ActorName`), бейдж агента (`AgentBadge`, например `Агент · agy`), статус (`StateLabel`), локализованную фазу SDD (`PhaseLabel`: `Спецификация`, `Реализация`, `Ревью`).
     - Привязанную задачу: ссылку на `/t/{id}` с `TicketKey` и `TaskTitle` (если `TaskPath != ""`).
     - Прогресс `tasks.md`: текстовый бейдж `TaskProgress` и нативный `<progress class="tg-agent-progress-bar" value="N" max="M" aria-label="Прогресс задач: N/M"></progress>` при `HasTaskProgressBar`, без inline `style="..."`.
     - Ветку / `worktree_key` в `<code>` с кнопкой копирования `<button type="button" class="tg-btn secondary tg-btn-xs" data-copy-text="...">Копировать</button>`.
     - Текущую активность (`ActivitySummary`) и последнюю ACL-проверенную L0-заметку (`StatusNote`).
     - Относительный heartbeat (`HeartbeatRelative`) с точным UTC в `title="..."` и бейджем/подсветкой подвисшего heartbeat при `IsStaleHeartbeat` (> 5 мин).
     - Выделенный блок предупреждения при `HasConflict` с текстом `ConflictSummary`.
     - Панель действий:
       - `Ответить ->` (ссылка на `WaitingPagePath`, если не пуст -- с `return_to` или прямой переход на `/p/{id}`, без суффикса `(/p)`),
       - `Тред задачи` (ссылка на `TaskPath`, если не пуст, без суффикса `(/t)`),
       - Форма `POST /leases/release` с `csrf_token`, `worktree_key`, `return_to=/agents` (или текущий `/agents?filter=...`) и кнопкой `Освободить`, если `CanRelease`.
   - При 0 агентов (или 0 по выбранному фильтру) рендерится аккуратное пустое состояние внутри `#agents-list-wrap`.
6. Обновление `POST /leases/release` в `agent_leases.go`:
   - Разрешить `return_to` на `/agents` (включая безопасный query `?filter=all|waiting|working|conflicts`), а также сохранить `/inbox` и `/tasks`.

### 4. Живое SSE soft-refresh обновление `/agents` и синхронизация `#tg-nav-agents` (`ui_enhance.js`)

1. В `SOFT_REFRESH_TARGETS` добавляется `"/agents": "#agents-list-wrap"`.
2. В `describeSSEEvent(rawData)`:
   - `case "agent_lease.updated"`: возвращает `{ silent: true, kind: "agent_lease.updated", href: "/agents" }`.
   - `case "action_page.created"`: возвращает `{ label: "Новый запрос агента", href: entityID ? "/p/" + encodeURIComponent(entityID) : "/inbox", kind: "action_page.created" }`.
   - `case "action_page.responded"`: сохраняется и также обновляет `/agents` через soft-refresh (так как агент выходит из состояния ожидания).
3. В `notifyUpdate`:
   - Для `info.silent === true` (событие `agent_lease.updated`):
     - На `/agents` (и других страницах со списком из `SOFT_REFRESH_TARGETS`, когда `canAutoSoftRefresh()` возвращает `true`) запускается debounced (450 ms) `scheduleSoftRefresh(target, null, null)` без показа `#tg-sse-toast` (и без отложенного тоста при занятом фокусе).
     - На детальных страницах вне `SOFT_REFRESH_TARGETS` баннер `#tg-sse-toast` также не показывается, чтобы фоновые heartbeat-события не спамили пользователя.
   - На `/agents` события `action_page.created` и `action_page.responded` запускают тихий/стандартный soft-refresh `#agents-list-wrap` без спама тостами.
4. В `syncNavCountersFromHTML(htmlText)`:
   - Из того же HTML-ответа (один `DOMParser().parseFromString`) синхронизируются:
     - `tg-nav-inbox` (`data-count`),
     - `tg-nav-proposals` (`data-count`),
     - `tg-nav-agents` (`data-count` и `data-agents-state`),
     - на `/agents`: также обновляется `#agents-filter-tabs` (счетчики вкладок фильтров) через `importNode` + `replaceChildren` (без `innerHTML`) и `htmx.process`, если оба элемента присутствуют в DOM и ответе.

## Code Map

- `internal/api/agents_page.go` (новый) -- обработчик `GET /agents`, фильтрация `filter=all|waiting|working|conflicts`, подсчет сводки, передача `navShellOpts` с готовыми `AgentsCount`/`AgentsState`.
- `internal/api/templates/agents.html` (новый) -- pure-Go SSR шаблон операторского пульта `/agents` (шапка, `#agents-filter-tabs`, `#agents-list-wrap`, полноценные карточки `.tg-agent-card`, нативный `<progress>`, кнопки действий).
- `internal/api/agent_leases.go` -- парсинг `TaskProgress` (`N/M`), `HasConflict`, `IsStaleHeartbeat` (> 5 мин), helper форматирования длительности ожидания, поддержка `return_to=/agents` в `POST /leases/release`, регистрация маршрута `GET /agents`.
- `internal/api/page_templates.go` -- расширение `navShellView`/`navShellOpts` (`AgentsCount`, `AgentsState`), обновление `buildNavShell` и `hubTopNavHTML` (`#tg-nav-agents`), удаление `renderActiveAgentsStrip`, расширение `inboxItemView`/`inboxPageView`/`activeAgentLeaseView`, добавление `agentsPageView` и `agentsTemplate`, обновление `hubUIFooterHTML`.
- `internal/api/inbox_page.go` -- вычисление `NeedsAction`, `WaitingDuration`, `ActionLabel`, разделение на `ActionItems`/`BackgroundItems` для `scope=mine|all`, удаление загрузки полосы агентов в теле `/inbox`.
- `internal/api/tasks_page.go` -- удаление передачи полосы агентов в тело `/tasks` (с сохранением `byTask` для бейджа активного агента в карточках задач).
- `internal/api/templates/inbox.html` -- удаление секции `.tg-agents-strip`, двухзонная разметка `#inbox-action-zone` и `#inbox-background-zone` внутри `#inbox-list-wrap`.
- `internal/api/templates/tasks.html` -- удаление секции `.tg-agents-strip`.
- `internal/api/templates/agents_strip.html` -- удаление устаревшего неиспользуемого шаблона.
- `internal/api/templates/ui_enhance.js` -- `SOFT_REFRESH_TARGETS["/agents"]`, хоткей `g a`, пункт `Агенты` в `Cmd+K`, синхронизация `#tg-nav-agents` (`data-count` + `data-agents-state`) и `#agents-filter-tabs` из ответа soft-refresh, тихая обработка `agent_lease.updated` и обработка `action_page.*`.
- `internal/api/templates/styles.css` -- стили зон `.tg-inbox-zone`, компактных фоновых карточек `.tg-mail-item-muted`, индикатора `#tg-nav-agents[data-agents-state=...]`, карточек `.tg-agent-card` (`.is-waiting`, `.is-conflict`, `.is-stale`), нативного `.tg-agent-progress-bar`.
- `internal/api/agents_page_test.go`, `internal/api/inbox_triage_test.go`, `internal/api/agent_leases_test.go`, `internal/api/agent_lease_activity_test.go`, `internal/api/editorial_ui_test.go` -- автоматизированные тесты всех новых и измененных сценариев OpenSpec.

## Spec Change Log

- 2026-12-08: По запросу пользователя (Вариант 1 по скриншоту `/inbox`) спецификация пересмотрена: тяжелый блок `ActiveAgents` переносится из тела `/inbox` и `/tasks` на выделенный операторский пульт `GET /agents` с живым индикатором `#tg-nav-agents` в верхнем меню, фильтрами, полноценными карточками и подсветкой подвисшего heartbeat (> 5 мин). Двухзонный `/inbox` сохранен в полном объеме с чистой шапкой. KEEP: двухзонная модель `/inbox`, компактный бейдж агента на карточках задач `/tasks`, строгий ACL до БД и без inline `style="..."`.

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (2026-12-08, Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=5, defer=0, reject=0`. Addressed: (1) replaced undefined `var(--warn)` in `styles.css` with `var(--warn-dot)` / `var(--warn-text)`; (2) removed raw `WaitingPageID` check in `summarizeAgentsNavStateFromLeases` and unified `/agents` nav state calculation to prevent ACL oracle / mismatch; (3) reused `rawLeases` via `buildActiveAgentLeaseViewsFromLeases` in `handleGetAgentsHTML` to remove duplicate DB query and TOCTOU; (4) changed `formatWaitingDuration` `< 1 min` label to `"< 1 мин"` so UI reads `"Ждет < 1 мин"`; (5) added HTTP edge-case tests (`0` agents, `?filter=foo`, empty `?filter=conflicts`, `POST /leases/release` `return_to` validation, `var(--warn)` regression check) and removed dead stale-time assignment in `agents_page_test.go`.

## Verification Strategy

- Unit и HTTP-интеграционные тесты в `internal/api` (`go test -race ./internal/api/...`) для каждого `#### Scenario:` из `specs/action-pages/spec.md` и `specs/agent-live-activity-ui/spec.md`:
  - Проверка двухзонного рендера `/inbox` в `scope=mine` и `scope=all` (приоритетная зона с временем ожидания и CTA vs компактная фоновая зона), скрытие пустых зон, сохранность `scope=waiting`, фильтров `gate`/`q`/`task_id`, `hx-select-oob`, ACL и отсутствие `.tg-agents-strip` в `/inbox` и `/tasks` (с сохранением бейджа агента внутри карточки задачи на `/tasks`).
  - Проверка пункта меню `#tg-nav-agents` в `hubTopNavHTML` на всех авторизованных SSR-страницах: `data-count`, `data-agents-state` (`working` / `warn` / `danger`), отсутствие на неавторизованной `login.html`.
  - Проверка `GET /agents`: аутентификация до чтения БД (минимальная форма входа), `Cache-Control: no-store`, CSP, отсутствие inline `style="..."`, фильтры `filter=all|waiting|working|conflicts` со счетчиками и HTMX boost, карточки агентов с `<progress>`, копированием ветки/worktree, `activity_summary`, `status_note`, подсветкой подвисшего heartbeat (> 5 мин) и конфликтов, строгий ACL для `restricted` `/p/{id}` и `status_note`, и `POST /leases/release` с CSRF и `return_to=/agents`.
  - Проверка встроенного `ui_enhance.js` и `styles.css`: хоткей `g a`, пункт `Агенты` в `Cmd+K`, `SOFT_REFRESH_TARGETS["/agents"]`, синхронизация `#tg-nav-agents` (`data-count` и `data-agents-state`) и `#agents-filter-tabs` из ответа soft-refresh без `innerHTML`, тихая обработка `agent_lease.updated` и обработка `action_page.*` без спама тостами.
- Обновление существующих тестов, проверявших `.tg-agents-strip` на `/inbox` и `/tasks` (`agent_leases_test.go`, `agent_lease_activity_test.go`, `editorial_ui_test.go`, `inbox_triage_test.go`), в соответствии с `## MODIFIED Requirements`.
- Полная проверка репозитория перед финализацией: `go vet ./...`, `go test -race ./...`, `ctx agent spec validate`.
