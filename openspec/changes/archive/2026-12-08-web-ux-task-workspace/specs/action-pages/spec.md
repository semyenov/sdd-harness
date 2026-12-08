# Capability: action-pages

## ADDED Requirements

### Requirement: Индикатор пайплайна задачи и живой бейдж активного агента в шапке `/t/{id}`
When an authenticated user opens `GET /t/{task_id}`, `control-plane` SHALL render inside `#task-status-header` in the page header a compact 4-step lifecycle/SDD pipeline (`Спецификация`, `Реализация`, `Ревью`, `Завершена`) derived deterministically from `task.Status`, pending workflow state (`workflow.Pending`), and the active lease's `SDDPhase` when present, and when one or more unexpired `agent_leases` are bound to `task_id`, it SHALL also render a live active agent strip (`#task-active-agent`) displaying the resolved actor name, executor badge, localized state, localized Russian SDD phase, logical `worktree_key`/branch, `task_progress`, HTML-escaped `activity_summary`, relative heartbeat time with exact UTC timestamp in `title="..."`, conflict summary when present, and a direct `/p/{id}` link ONLY when the viewer passes audience ACL for that open page.

#### Scenario: Шапка `/t/{id}` отображает пайплайн SDD и живой бейдж активного агента с экранированием
- **GIVEN** задача `T1` в статусе `in_progress` с активным unexpired lease `dev-1` (`agy`, `phase=implement`, `state=working`, `worktree_key="feat/task-ws"`, `task_progress="2/5"`, `activity_summary="edit <script>alert(1)</script> thread.html"`)
- **WHEN** авторизованный участник `dev-1` открывает `GET /t/T1` с валидной cookie-сессией `sdd_session`
- **THEN** `#task-status-header` содержит 4-шаговый пайплайн `<ol class="tg-pipeline">` со статусом `is-done` на `Спецификация`, `is-current` и `aria-current="step"` на `Реализация`, и `is-upcoming` на `Ревью` и `Завершена`, а блок `#task-active-agent` отображает имя участника, `Агент · agy`, локализованную фазу `Реализация`, `feat/task-ws`, прогресс `2/5`, относительное время heartbeat с точным UTC в `title="..."` и экранированный `activity_summary` без сырого `<script>`.

#### Scenario: Строгая ACL-фильтрация ссылки `/p/{id}` в бейдже активного агента на `/t/{id}`
- **GIVEN** задача `T1` с активным lease `dev-1` (`state=waiting_human`, `waiting_page_id=P_restr`), где `P_restr` -- открытая `restricted`-страница, видимая `dev-1` и `admin-1`, но недоступная `dev-2`
- **WHEN** `dev-1` и `dev-2` открывают `GET /t/T1`
- **THEN** `dev-1` видит в `#task-active-agent` прямую ссылку на `/p/P_restr`, а `dev-2` видит статус активного агента без ссылки на скрытую страницу `/p/P_restr` и без утечки ее заголовка или содержимого.

### Requirement: Фильтр ленты задачи `/t/{id}` через query-параметр `view` с HTMX boost, no-JS fallback и сохранением ACL
When an authenticated user requests `GET /t/{task_id}` with an optional query parameter `view` (`all`, `docs`, `messages`, defaulting to `all` for empty or unrecognized values), `control-plane` SHALL render filter tabs (`#task-view-tabs`: `"Все"`, `"Документы и решения"`, `"Переписка"`) with ACL-filtered item counts inside `#task-live-region` configured with `hx-boost="true"`, `hx-target="#task-live-region"`, `hx-select="#task-live-region"`, `hx-swap="outerHTML"`, and `hx-push-url="true"` alongside standard `<a href>` links for full no-JS GET fallback, SHALL show only the matching ACL-visible sections (`docs` displays pending review banner, `#task-handoffs`, `#task-docs`, and `decision_note` records or a clear empty state with a link to `view=all`; `messages` displays `#task-messages` only; `all` displays all sections), and SHALL keep `#reply-box` strictly outside `#task-live-region`.

#### Scenario: Переключение вкладок `view=docs` и `view=messages` работает через HTMX и обычный GET без перерисовки `#reply-box`
- **GIVEN** задача `T1` с одной командной страницей `ActionPage`, одной передачей `handoff`, двумя сообщениями в переписке (включая одно `decision_note` и одно обычное `question`) и авторизованный участник с правом ответа
- **WHEN** участник запрашивает `GET /t/T1`, `GET /t/T1?view=docs`, `GET /t/T1?view=messages` и `GET /t/T1?view=unknown`
- **THEN** `#task-view-tabs` содержит ссылки с `hx-target="#task-live-region"` и `hx-select="#task-live-region"`, `view=docs` рендерит `#task-handoffs`, `#task-docs` и `decision_note` без обычной переписки `question`, `view=messages` рендерит `#task-messages` без `#task-docs` и `#task-handoffs`, `view=unknown` откатывается к `view=all`, а секция `#reply-box` во всех режимах располагается вне `#task-live-region`.

#### Scenario: Фильтр `view` и счетчики вкладок не раскрывают `restricted`-записи чужому участнику
- **GIVEN** задача `T1` содержит 1 командный документ, 1 `restricted`-документ (только для `dev-1`) и 1 `restricted`-сообщение (только для `dev-1`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /t/T1?view=docs` и `GET /t/T1?view=messages`
- **THEN** для `dev-2` счетчики вкладок и отрендеренное содержимое учитывают только командный документ и не раскрывают существование или количество чужих `restricted`-документов и сообщений.

### Requirement: Живое SSE soft-refresh обновление `/t/{id}` (`#task-live-region` и `#task-status-header`) без перерисовки `#reply-box`
When a browser views `GET /t/{task_id}` and receives a relevant `recovery.v1` SSE event for that task (`task_message.posted`, `action_page.responded`, `action_page.closed`, `workflow.decision_recorded`, `task.updated`, `task_handoff_updated`, or `agent_lease.updated`), `ui_enhance.js` SHALL trigger a debounced HTMX soft-refresh targeting `#task-live-region` (preserving the current `view` query parameter and scroll position) and synchronize `#task-status-header` from the refreshed HTML response without replacing `#reply-box`, SHALL allow auto soft-refresh even while the user's focus is inside `#reply-box` (blocking auto-refresh only when an editable element is inside the swap target itself), SHALL NOT reset user-typed text, `parent_id`, recipient selection, or focus inside `#reply-box`, and SHALL NOT emit noisy global toast banners for background `agent_lease.updated` events on unrelated pages.

#### Scenario: SSE soft-refresh на `/t/{id}` обновляет `#task-live-region` и `#task-status-header`, сохраняя ввод и фокус в `#reply-box`
- **GIVEN** авторизованный участник открыл `GET /t/T1?view=all` и подключил версионированный скрипт `/assets/ui_enhance.<hash>.js`
- **WHEN** проверяется HTML-разметка `/t/T1` и код встроенного ассета `ui_enhance.js`
- **THEN** на странице `/t/T1` присутствуют `#task-status-header`, `#task-live-region` (с `data-task-id="T1"`) и `#reply-box` вне `#task-live-region`, а `ui_enhance.js` сопоставляет динамический маршрут `/t/` с целью `#task-live-region`, проверяет `!targetEl.contains(active)` в `canAutoSoftRefresh` (позволяя обновление при фокусе в `#reply-box`), синхронизирует `#task-status-header` из ответа soft-refresh, не переинициализирует `#reply-box` при swap `#task-live-region` и обрабатывает `agent_lease.updated`, `task_handoff_updated` и `action_page.closed` текущей задачи в silent-режиме без спама тостами на других страницах.
