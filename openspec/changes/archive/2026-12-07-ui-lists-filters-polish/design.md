# Design: ui-lists-filters-polish

## Architecture

Изменение ограничено слоем Go SSR-обработчиков, встроенных `embed.FS` HTML-шаблонов, `styles.css` и `ui_enhance.js` в пакете `internal/api`. Внешних зависимостей, изменений схемы БД и новых REST API не требуется.

### 1. Унифицированный паттерн фильтров и поиска на `/tasks`, `/proposals`, `/specs`

Все три списочные страницы приводятся к единому визуальному и поведенческому паттерну, уже используемому на `/inbox` и `/events`:
- Контейнер региона `#<page>-region` оборачивает `.tg-filters-stack` (вкладки `.tg-tabs` + форма `.tg-search-bar`) и контейнер списка `#<page>-list-wrap`.
- Вкладки `.tg-tabs` используют `hx-boost="true" hx-target="#<page>-region" hx-select="#<page>-region" hx-swap="outerHTML"`, сохраняя текущий параметр `q` в URL.
- Форма поиска `.tg-search-bar` является стандартной HTML-формой `method="GET" action="/<page>"` с hidden-полем `<input type="hidden" name="status" value="{{.Status}}">` (когда `status != "all"`), полем `<input class="tg-input" type="search" name="q" ...>` с `hx-get="/<page>" hx-include="closest form" hx-trigger="input changed delay:250ms, search" hx-target="#<page>-list-wrap" hx-select="#<page>-list-wrap" hx-swap="outerHTML" hx-push-url="true"` и ссылкой сброса поиска (сохраняющей текущий `status`).
- На сервере нормализация параметров выполняется детерминированно до фильтрации среза:
  - `/tasks`: `normalizeTaskStatusFilter(raw)` поддерживает `all` (по умолчанию), `active` (`todo`, `in_progress`, `in_review`), `in_review`, `done` (`done`, `archived`), а также прямые значения `todo`, `in_progress`, `archived`; неизвестные значения приводятся к `all`. Поиск `q` -- буквальная регистронезависимая подстрока (`strings.Contains(strings.ToLower(...), needle)`) по `ticket_key`, `title`, `description`, `id`, имени/ID автора и исполнителя.
  - `/proposals`: `normalizeProposalStatusFilter(raw)` поддерживает `all` (по умолчанию), `pending` (`pending`, `publishing`), `approved`, `rejected`; неизвестные значения приводятся к `all`. Поиск `q` -- буквальная регистронезависимая подстрока по `title`, `body_text`, `kind`, локализованной подписи типа, `blob_sha256`, имени/ID автора и ревьюера. Счетчик `pendingCount` для `buildNavShell(..., navShellOpts{ProposalsCount: &pendingCount})` вычисляется по полному списку предложений ДО применения `status`/`q`.
  - `/specs`: `normalizeSpecStatusFilter(raw)` поддерживает `all` (по умолчанию), `approved`, `draft`, `superseded`; неизвестные значения приводятся к `all`. Поиск `q` -- буквальная регистронезависимая подстрока по `slug`, `title`, `excerpt`, `approved_by` (при этом `excerpt` берется только из активного `confirmed`/`team` материала, поэтому отозванные `revoked` материалы не индексируются и не раскрываются через поиск!). Секция `MAINTAINERS` остается вне `#specs-list-wrap`, чтобы поиск по спецификациям не перерисовывал форму управления мейнтейнерами.
- Пустые состояния: если в хранилище вообще нет записей и фильтры не заданы -- выводится базовый нейтральный баннер (`"Задачи еще не созданы."` / `"Предложений пока нет."` / `"Спецификации еще не синхронизированы."`); если применен `status != "all"` или `q != ""` и выборка пуста -- выводится `"Ничего не найдено"` со ссылкой сброса поиска или фильтра.

### 2. Локализация статусов и типов

В `internal/api` вводятся чистые функции-форматтеры:
- `taskStatusLabel(contracts.TaskStatus) string`: добавляется `contracts.TaskStatusArchived -> "В архиве"` (существующие: `todo -> "Новая"`, `in_progress -> "В работе"`, `in_review -> "На ревью"`, `done -> "Завершена"`).
- `proposalStatusLabel(contracts.ProposalStatus) string`: `pending -> "Ожидает"`, `publishing -> "Публикуется"`, `approved -> "Утверждено"`, `rejected -> "Отклонено"`.
- `proposalKindLabel(contracts.ProposalKind) string`: `decision -> "Решение"`, `note -> "Заметка"`, `spec_delta -> "Дельта спецификации"`.
- `specStatusLabel(contracts.SpecStatus) string`: `draft -> "Черновик"`, `approved -> "Утверждена"`, `superseded -> "Заменена"`.

Во view-структурах (`proposalOverviewItemView`, `specOverviewItemView`) сохраняется сырое поле `Status` (для проверок стилей/флагов в шаблоне) и добавляется `StatusLabel` (и `KindLabel` для предложений). Для отклоненных предложений (`rejected`) в `proposals.html` используется `.tg-status-inline.danger` и `.tg-dot-danger`.

### 3. Исправление `Ctrl+K` и индикации `L3` в `/inbox`

- **Клавиатурная раскладка для `Cmd/Ctrl+K` (`ui_enhance.js`):** условие перехвата нажатия изменяется с `ev.key.toLowerCase() === "k"` на `(ev.code === "KeyK" || ev.key.toLowerCase() === "k")`, чтобы сочетание работало на русской и любой другой раскладке, а также сохраняло совместимость с синтетическими событиями без `code`.
- **Индексация ссылок в `collectCmdkItems()` (`ui_enhance.js`):** селектор расширяется с `.tg-mail-item .tg-task-links a[href^='/p/']` до `.tg-mail-item a[href^='/p/']`, чтобы ссылки на страницы согласования из карточек `/proposals` (находящиеся в `.tg-card-footer-right`) попадали в палитру команд с заголовком из `.tg-mail-title-plain`.
- **Индикация `L3` (`inbox.html` + `styles.css`):**
  - В `styles.css` добавляется `.tg-status-inline.danger { color: var(--danger); }`.
  - В `inbox.html`:
    - Класс рамки `gate-l3` применяется к открытым `L3`-карточкам (`{{if and .IsL3 (not .IsAnswered) (not .IsClosed)}} gate-l3{{end}}`).
    - Класс `.tg-status-inline` вычисляется в порядке `IsAnswered -> ok`, `IsClosed -> ""`, `IsL3 -> danger`, иначе `warn`.
    - Класс точки `.tg-dot` вычисляется в том же приоритете (`IsAnswered -> tg-dot-ok`, `IsClosed -> ""`, `IsL3 -> tg-dot-danger`, иначе `tg-dot-warn`), чтобы отвеченные/закрытые `L3`-страницы в `/inbox?scope=all` не отображали красную аварийную точку.

### 4. Страница входа `login.html`

- В `<head>` добавляется `{{themeBootScript}}`, синхронно выставляющий `data-theme` из `localStorage.getItem("sdd_theme")` до первой отрисовки, без сохранения токенов или сессий в `localStorage`/`sessionStorage`.
- Перед `<input id="token-input">` добавляется `<label class="tg-field-label" for="token-input">Токен участника</label>`.
- Inline-стили заменяются на классы `.tg-login-title`, `.tg-login-subtitle`, `.tg-btn-block`, `.tg-hidden` (в скрипте переключение ошибки использует `errBox.classList.toggle("tg-hidden", ...)` вместо `errBox.style.display`).
- В `TestEditorialUIReadingSplitLayoutAndLoginIsolation` проверка запрета `localStorage` уточняется на запрет записи токенов (`localStorage.setItem`, `sessionStorage`), одновременно проверяя наличие `sdd_theme` boot-скрипта и `<label for="token-input">`.

### 5. Общий helper `activeAgentsStrip` и утилитарные CSS-классы

- Разметка `<section class="tg-agents-strip">` выносится в отдельный встроенный шаблон `internal/api/templates/agents_strip.html` (парсится через `html/template` с автоматическим контекстным экранированием) и экспонируется через функцию `activeAgentsStrip(agents []activeAgentLeaseView, csrfToken, returnTo string) template.HTML` в `baseTemplateFuncs`.
- `inbox.html` и `tasks.html` заменяют 35-строчные копии блока на `{{activeAgentsStrip .ActiveAgents .CSRFToken "/inbox"}}` и `{{activeAgentsStrip .ActiveAgents .CSRFToken "/tasks"}}`.
- В `styles.css` добавляются компактные утилитарные классы (`.tg-btn-sm`, `.tg-btn-xs`, `.tg-btn-search`, `.tg-btn-block`, `.tg-inline-form`, `.tg-m-0`, `.tg-mb-0`, `.tg-mb-12`, `.tg-mt-4`, `.tg-mt-8`, `.tg-mt-10`, `.tg-mt-14`, `.tg-mt-24`, `.tg-muted`, `.tg-between`, `.tg-hidden`, `.tg-status-inline.danger`, `.tg-login-title`, `.tg-login-subtitle`, `.tg-sse-open`), полностью заменяющие inline-атрибуты `style="..."` в `inbox.html`, `tasks.html`, `proposals.html`, `specs.html`, `login.html`, `agents_strip.html` и `hubUIFooterHTML`.

## Code Map

- `internal/api/page_templates.go` -- регистрация `agentsStripTmpl` и helper `activeAgentsStrip` в `baseTemplateFuncs`; расширение view-структур (`tasksOverviewPageView`, `proposalsOverviewPageView`, `specsOverviewPageView`, `proposalOverviewItemView`, `specOverviewItemView`) полями фильтров, поиска, пустого состояния и локализованных подписей; замена inline-стилей в `hubUIFooterHTML`.
- `internal/api/templates/agents_strip.html` -- новый встроенный шаблон панели активных агентов (`tg-agents-strip`) без inline-стилей.
- `internal/api/inbox_page.go` -- фильтрация и поиск в `handleGetTasksHTML` и `handleGetSpecsHTML`; добавление `archived` в `taskStatusLabel`, добавление `specStatusLabel`, URL-билдеров и хелперов нормализации/пустых состояний.
- `internal/api/decision_actions.go` -- фильтрация и поиск в `handleGetProposalsHTML`; добавление `proposalStatusLabel`, `proposalKindLabel`, URL-билдера и сохранения `pendingCount` в шапке до фильтрации.
- `internal/api/templates/tasks.html` -- подключение `activeAgentsStrip`, добавление `#tasks-region` / `#tasks-list-wrap` с вкладками статусов и поиском, локализация и пустое состояние, удаление inline-стилей.
- `internal/api/templates/proposals.html` -- добавление `#proposals-region` / `#proposals-list-wrap` с вкладками статусов и поиском, отображение `KindLabel`/`StatusLabel`, стиль `danger` для `rejected`, удаление inline-стилей.
- `internal/api/templates/specs.html` -- добавление `#specs-region` / `#specs-list-wrap` с вкладками статусов и поиском, отображение `StatusLabel`, сохранение секции `MAINTAINERS`, удаление inline-стилей.
- `internal/api/templates/inbox.html` -- подключение `activeAgentsStrip`, исправление приоритета классов для открытых и закрытых/отвеченных `L3`-карточек, удаление inline-стилей.
- `internal/api/templates/login.html` -- добавление `{{themeBootScript}}`, `<label for="token-input">`, замена inline-стилей на утилитарные классы и `classList`.
- `internal/api/templates/ui_enhance.js` -- поддержка `ev.code === "KeyK"` для `Cmd/Ctrl+K` на нелатинской раскладке, расширение `collectCmdkItems()` на `.tg-mail-item a[href^='/p/']`, переключение видимости `#tg-sse-open` без inline-стилей (или через класс).
- `internal/api/templates/styles.css` -- добавление `.tg-status-inline.danger` и утилитарных классов (`.tg-btn-sm`, `.tg-btn-xs`, `.tg-btn-search`, `.tg-btn-block`, `.tg-inline-form`, `.tg-m-0`, `.tg-mb-0`, `.tg-mb-12`, `.tg-mt-*`, `.tg-muted`, `.tg-between`, `.tg-hidden`, `.tg-login-title`, `.tg-login-subtitle`, `.tg-sse-open`).
- `internal/api/editorial_ui_test.go` -- обновление `TestEditorialUIReadingSplitLayoutAndLoginIsolation` и добавление автоматизированных тестов на все сценарии дельта-спецификации.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-07 (pass 1): `intent_gap=0, bad_spec=0, patch=4 (high=2, medium=1, low=1), defer=0, reject=0`.
  - addressed_findings:
    1. Расширены базовые стили `button.tg-btn` на `a.tg-btn` (включая hover/secondary/danger) и повышена специфичность утилит до `.tg-btn.tg-btn-sm`, `.tg-btn.tg-btn-xs`, `.tg-btn.tg-btn-search`, `.tg-btn.tg-btn-block`, `.tg-btn.tg-sse-open` в `styles.css`.
    2. Добавлены `id="<page>-tabs"`, `id="<page>-clear-search"` и `hx-select-oob="#<page>-tabs,#<page>-clear-search"` на форму и поле поиска в `tasks.html`, `proposals.html`, `specs.html`.
    3. В `handleGetSpecsHTML` добавлен поиск по полному безопасному `bodyText` (очищенному для отозванных/неактивных материалов) вместе с `excerpt`.
    4. Добавлены автоматизированные тесты на `a.tg-btn`, `.tg-btn.tg-btn-sm`, `hx-select-oob` и поиск по тексту спецификации за пределами 190 символов в `editorial_ui_test.go`.

## Verification Strategy

- **Юнит- и HTTP-интеграционные тесты в `internal/api/editorial_ui_test.go`:**
  - `TestEditorialTasksFiltersSearchAndLocalization` -- покрывает сценарий фильтрации (`status=all|active|in_review|done`), регистронезависимого поиска (`q`), сохранения параметров при переключении вкладок/сбросе, локализации всех статусов включая `archived -> "В архиве"`, пустого состояния и no-JS/HTMX-атрибутов на `/tasks`.
  - `TestEditorialProposalsFiltersSearchLocalizationAndNavCounter` -- покрывает фильтрацию (`status=all|pending|approved|rejected`), поиск (`q`), локализацию статусов и типов (`Ожидает`, `Утверждено`, `Отклонено`, `Решение`, `Заметка`), класс `danger` для `rejected` и неизменность счетчика `data-count` в `.tg-topnav` при фильтрации на `/proposals`.
  - `TestEditorialSpecsFiltersSearchLocalizationAndRevokedSafety` -- покрывает фильтрацию (`status=all|approved|draft|superseded`), поиск (`q`), локализацию статусов (`Утверждена`, `Черновик`, `Заменена`), сохранность секции `MAINTAINERS` и нераскрытие содержимого `revoked` материала через поиск на `/specs`.
  - `TestEditorialInboxL3IndicatorsAndCmdKLayoutSupport` -- покрывает `.tg-status-inline.danger` и `.tg-dot-danger` на открытой `L3`-карточке, `.tg-dot-ok` / нейтральную точку на отвеченной и закрытой `L3`-карточке в `/inbox?scope=all`, а также наличие `ev.code === "KeyK"` и индексации `.tg-mail-item a[href^='/p/']` в встроенном `ui_enhance.js`.
  - `TestEditorialLoginThemeBootLabelAndNoInlineStyles` (и обновленный `TestEditorialUIReadingSplitLayoutAndLoginIsolation`) -- покрывает `{{themeBootScript}}`, `<label for="token-input">`, отсутствие утечки данных и записи токенов в `localStorage`/`sessionStorage`, рендер `activeAgentsStrip` в `/inbox` и `/tasks` с ACL и `return_to`, а также отсутствие атрибутов `style="` в целевых шаблонах и `hubUIFooterHTML`.
- **Команды верификации:**
  - `go test -race ./internal/api -run "TestEditorial|TestAgentLeases|TestInbox|TestHandoffs"`
  - `go vet ./...`
  - `go test -race ./...`
  - `ctx agent spec validate --dir . --change ui-lists-filters-polish`
