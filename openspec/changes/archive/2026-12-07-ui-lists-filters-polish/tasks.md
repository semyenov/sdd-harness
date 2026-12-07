# Tasks: ui-lists-filters-polish

## Phase 1: Базовые утилиты CSS, shared helper `activeAgentsStrip` и форматтеры статусов

- [x] **1.1 Добавить утилитарные CSS-классы и `.tg-status-inline.danger` в `styles.css`**
  - В `internal/api/templates/styles.css` добавить `.tg-status-inline.danger { color: var(--danger); }` и утилитарные классы (`.tg-btn-sm`, `.tg-btn-xs`, `.tg-btn-search`, `.tg-btn-block`, `.tg-inline-form`, `.tg-m-0`, `.tg-mb-0`, `.tg-mb-12`, `.tg-mt-4`, `.tg-mt-8`, `.tg-mt-10`, `.tg-mt-14`, `.tg-mt-24`, `.tg-muted`, `.tg-between`, `.tg-hidden`, `.tg-login-title`, `.tg-login-subtitle`, `.tg-sse-open`).
  - Проверить отсутствие внешних URL, `@import` и `data:image/` в `styles.css`.

- [x] **1.2 Вынести панель активных агентов в общий шаблон/helper `activeAgentsStrip`**
  - Создать `internal/api/templates/agents_strip.html` без inline-стилей.
  - В `internal/api/page_templates.go` распарсить `agents_strip.html` и зарегистрировать `activeAgentsStrip(agents []activeAgentLeaseView, csrfToken, returnTo string) template.HTML` в `baseTemplateFuncs`.
  - В `internal/api/page_templates.go` заменить inline-стили в `hubUIFooterHTML` на утилитарные CSS-классы (`.tg-sse-open`, `.tg-btn-sm`, `.tg-btn-xs`).

- [x] **1.3 Добавить локализацию статусов и типов в Go-хелперах**
  - В `internal/api/inbox_page.go` дополнить `taskStatusLabel` веткой `contracts.TaskStatusArchived -> "В архиве"` и добавить `specStatusLabel(contracts.SpecStatus) string`.
  - В `internal/api/decision_actions.go` добавить `proposalStatusLabel(contracts.ProposalStatus) string` и `proposalKindLabel(contracts.ProposalKind) string`.
  - В `internal/api/page_templates.go` обновить view-структуры (`tasksOverviewPageView`, `proposalsOverviewPageView`, `specsOverviewPageView`, `proposalOverviewItemView`, `specOverviewItemView`) для фильтров, поиска, пустых состояний и локализованных подписей.

## Phase 2: Фильтры, поиск и единый UX списков (`/tasks`, `/proposals`, `/specs`)

- [x] **2.1 Реализовать фильтры по статусу, поиск и пустое состояние на `/tasks`**
  - В `internal/api/inbox_page.go` обновить `handleGetTasksHTML`: нормализация `status` (`all|active|in_review|done|todo|in_progress|archived`), буквальный регистронезависимый поиск `q`, URL-билдер `buildTasksURL`, контекстные пустые состояния.
  - В `internal/api/templates/tasks.html` подключить `{{activeAgentsStrip .ActiveAgents .CSRFToken "/tasks"}}`, добавить `#tasks-region` / `#tasks-list-wrap` с `.tg-tabs` и `.tg-search-bar` (HTMX + no-JS fallback), убрать inline-стили.

- [x] **2.2 Реализовать фильтры по статусу, поиск и локализацию на `/proposals`**
  - В `internal/api/decision_actions.go` обновить `handleGetProposalsHTML`: подсчет `pendingCount` для шапки ДО фильтрации, нормализация `status` (`all|pending|approved|rejected`), буквальный регистронезависимый поиск `q`, заполнение `StatusLabel`/`KindLabel`/`IsRejected`, URL-билдер `buildProposalsURL`, контекстные пустые состояния.
  - В `internal/api/templates/proposals.html` добавить `#proposals-region` / `#proposals-list-wrap` с `.tg-tabs` и `.tg-search-bar` (HTMX + no-JS fallback), отображать `KindLabel` и `StatusLabel`, применить `.tg-status-inline.danger` / `.tg-dot-danger` для `rejected`, убрать inline-стили.

- [x] **2.3 Реализовать фильтры по статусу, поиск и локализацию на `/specs`**
  - В `internal/api/inbox_page.go` обновить `handleGetSpecsHTML`: нормализация `status` (`all|approved|draft|superseded`), буквальный регистронезависимый поиск `q` (без утечки `revoked` материалов), заполнение `StatusLabel`, URL-билдер `buildSpecsURL`, контекстные пустые состояния.
  - В `internal/api/templates/specs.html` добавить `#specs-region` / `#specs-list-wrap` с `.tg-tabs` и `.tg-search-bar` (HTMX + no-JS fallback), отображать `StatusLabel`, сохранить секцию `MAINTAINERS` вне `#specs-list-wrap`, убрать inline-стили.

## Phase 3: Фиксы `/inbox`, `ui_enhance.js` и `login.html`

- [x] **3.1 Исправить индикацию `L3` и подключить `activeAgentsStrip` в `inbox.html`**
  - В `internal/api/templates/inbox.html` заменить дублированный блок `.tg-agents-strip` на `{{activeAgentsStrip .ActiveAgents .CSRFToken "/inbox"}}`.
  - В `internal/api/templates/inbox.html` исправить классы `gate-l3`, `.tg-status-inline` (добавить `danger` для открытых `L3`) и приоритет `.tg-dot` (чтобы отвеченные/закрытые `L3` не отображали `.tg-dot-danger`), убрать inline-стили.

- [x] **3.2 Исправить `Cmd/Ctrl+K` и сбор ссылок `/p/` в `ui_enhance.js`**
  - В `internal/api/templates/ui_enhance.js` изменить проверку `Cmd/Ctrl+K` на `(ev.code === "KeyK" || ev.key.toLowerCase() === "k")`.
  - В `collectCmdkItems()` расширить селектор на `.tg-mail-item a[href^='/p/']`.
  - Привести управление видимостью `#tg-sse-open` в соответствие с `.tg-sse-open` / `.is-visible` (или `classList`) без inline-стилей в HTML.

- [x] **3.3 Обновить `login.html` (theme boot, `<label>` и утилитарные классы)**
  - В `internal/api/templates/login.html` добавить `{{themeBootScript}}` в `<head>` и `<label class="tg-field-label" for="token-input">Токен участника</label>` перед `#token-input`.
  - Заменить inline-стили на CSS-классы (`.tg-login-title`, `.tg-login-subtitle`, `.tg-btn-block`, `.tg-hidden`) и использовать `errBox.classList` вместо `errBox.style.display`.

## Phase 4: Автоматизированные тесты и верификация

- [x] **4.1 Обновить и добавить тесты в `internal/api/editorial_ui_test.go`**
  - Обновить `TestEditorialUIReadingSplitLayoutAndLoginIsolation` для учета `themeBootScript` (запрет `localStorage.setItem` / `sessionStorage`, проверка `sdd_theme` и `<label for="token-input">`).
  - Добавить тесты `TestEditorialTasksFiltersSearchAndLocalization`, `TestEditorialProposalsFiltersSearchLocalizationAndNavCounter`, `TestEditorialSpecsFiltersSearchLocalizationAndRevokedSafety`, `TestEditorialInboxL3IndicatorsAndCmdKLayoutSupport`, `TestEditorialLoginThemeBootLabelAndNoInlineStyles`, покрывающие каждый `Scenario:` из `specs/action-pages/spec.md`.

- [x] **4.2 Провести полную проверку**
  - Запустить `go vet ./...`.
  - Запустить `go test -race ./internal/api -run "TestEditorial|TestAgentLeases|TestInbox|TestHandoffs"` и `go test -race ./...`.
  - Запустить `ctx agent spec validate --dir . --change ui-lists-filters-polish` и убедиться в `openspec validation OK`.
