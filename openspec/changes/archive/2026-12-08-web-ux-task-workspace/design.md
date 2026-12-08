# Design: web-ux-task-workspace

## Architecture

Изменение расширяет существующий Go SSR-обработчик страницы задачи `/t/{id}` (`internal/api/thread_page.go`), его шаблон (`internal/api/templates/thread.html`), стили (`internal/api/templates/styles.css`) и клиентский модуль прогрессивного улучшения (`internal/api/templates/ui_enhance.js`) без изменения схемы БД и без новых внешних зависимостей.

### 1. Пайплайн жизненного цикла задачи/SDD и живой бейдж активного агента (`#task-status-header`)

- В `buildTaskThreadView` добавляется загрузка активных unexpired `agent_leases` для конкретной задачи через существующий метод репозитория `deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{TaskID: task.ID, ActiveOnly: true, Limit: 10})`.
- Преобразование записей `store.AgentLease` в `[]activeAgentLeaseView` выполняется через общую ACL-проверенную логику (`internal/api/agent_leases.go`), передавая уже отфильтрованные SQL ACL открытые страницы `allPages` задачи, чтобы ссылка `WaitingPagePath` (`/p/{id}`) отображалась строго для видимых зрителю страниц. Сырой `ActivitySummary` экранируется стандартным `html/template`.
- Вычисление 4-шагового пайплайна `[]threadPipelineStepView` (`spec`: `"Спецификация"`, `implement`: `"Реализация"`, `review`: `"Ревью"`, `done`: `"Завершена"`) является чистой детерминированной функцией от `task.Status`, `wf.Pending != nil` и фазы первого активного lease задачи (если он есть):
  - `done` / `archived` -> все шаги `done` (бейдж `"В архиве"` сохраняется в `.tg-kicker` и `.tg-aside`).
  - `in_review` или `wf.Pending != nil` -> текущий шаг `review` (`spec` и `implement` = `done`, `done` = `upcoming`).
  - иначе, если есть активный lease -> текущий шаг определяется по `lease.Phase` (`spec`, `implement`, `review`), предшествующие шаги `done`, последующие `upcoming`.
  - иначе, если `task.Status == in_progress` -> текущий шаг `implement` (`spec` = `done`).
  - иначе (`todo` и прочие) -> текущий шаг `spec`.
- Разметка пайплайна (`<ol class="tg-pipeline" aria-label="Этапы жизненного цикла задачи">`) и живого бейджа активного агента (`#task-active-agent`) помещается в контейнер `<div id="task-status-header">` сразу под заголовком `<h1 class="tg-title">` (выше описания задачи `.tg-cover` и сворачиваемого контекста `TaskContextItems`).

### 2. Фильтр ленты задачи (`?view=all|docs|messages`)

- `handleGetTaskThreadHTML` читает query-параметр `view` и нормализует его через `normalizeThreadViewFilter(raw string) string`:
  - `"docs"` -> `"docs"` (`Документы и решения`)
  - `"messages"` -> `"messages"` (`Переписка`)
  - любое другое или пустое значение -> `"all"` (`Все`)
- Все выборки (`allPages`, `msgs`, `handoffs`) проходят существующую фильтрацию SQL/store ACL до вычисления счетчиков (`DocsCount`, `MessagesCount`) и отображения секций:
  - `DocsCount` = `len(taskPages) + len(handoffViews)` (+ 1 при наличии `wf.Pending` не требуется, считаются реальные карточки документов/handoffs или также `decision_note`; фиксируем простое и предсказуемое правило: `DocsCount = len(taskPages) + len(handoffViews) + len(decisionNoteMsgs)`, где `decisionNoteMsgs` -- ACL-видимые сообщения с `Kind == store.TaskMessageKindDecisionNote`).
  - `MessagesCount` = `len(msgViews)` (все ACL-видимые сообщения треда).
- Отображение секций внутри `<div id="task-live-region" data-task-id="{{.TaskID}}" data-view="{{.View}}">`:
  - Вкладки `<nav id="task-view-tabs" class="tg-tabs" aria-label="Фильтр ленты задачи" hx-boost="true" hx-target="#task-live-region" hx-select="#task-live-region" hx-swap="outerHTML" hx-push-url="true">` со ссылками `/t/{id}`, `/t/{id}?view=docs`, `/t/{id}?view=messages`.
  - В режиме `all`: баннер ожидающего согласования (если есть), `#task-handoffs` (если есть), `#task-docs` (если есть), `#task-messages`.
  - В режиме `docs`: баннер ожидающего согласования (если есть), `#task-handoffs` (если есть), `#task-docs` (если есть) и секция зафиксированных решений `decision_note` (если есть); если ничего из этого нет, показывается пустое состояние с прямой ссылкой `"Показать всю ленту"` на `/t/{id}`.
  - В режиме `messages`: только `#task-messages` (без `#task-handoffs` и `#task-docs`).
- Без JavaScript клики по вкладкам выполняют обычный `GET /t/{id}?view=...`, сервер рендерит полную HTML-страницу с активной вкладкой.
- Форма `#reply-box` располагается строго ПОСЛЕ закрывающего `</div>` контейнера `#task-live-region`, поэтому переключение вкладок через HTMX никогда не затрагивает форму ответа.

### 3. Живое обновление `/t/{id}` по SSE soft-refresh без потери черновика и фокуса

- В `internal/api/templates/ui_enhance.js`:
  - Расширяется `getSoftRefreshTarget()`: помимо точных маршрутов из `SOFT_REFRESH_TARGETS`, для динамического маршрута `/t/<task_id>` (когда в DOM присутствует `#task-live-region`) возвращается `"#task-live-region"`.
  - Уточняется `canAutoSoftRefresh(targetSelector)`: проверка `isEditable(active)` блокирует автообновление только тогда, когда активный редактируемый элемент находится ВНУТРИ `targetEl` (`targetEl.contains(active)`). Если фокус пользователя находится внутри `#reply-box` (который лежит вне `#task-live-region`), автообновление `#task-live-region` разрешено и не прерывает ввод, не сбрасывает `parent_id`, адресата, режим отправки или позицию курсора.
  - В `syncNavCountersFromHTML(htmlText)` (или отдельном helper `syncSoftRefreshFragmentsFromHTML(htmlText)`) при завершении soft-refresh для `#task-live-region` из того же HTML-ответа обновляется `#task-status-header` (пайплайн и живой бейдж активного агента), без дополнительного HTTP-запроса и без перерисовки `.tg-cover`, `TaskContextItems` и `#reply-box`.
  - В `reinitEnhancedUI(ev)` вызов `initThreadComposer()` выполняется только если замененный фрагмент содержит `form[data-thread-composer]` (или при полной загрузке/восстановлении истории), чтобы при swap `#task-live-region` состояние `#reply-box` оставалось полностью нетронутым.
  - Расширяется `describeSSEEvent(rawData)` и фильтрация по текущей задаче на `/t/{id}`:
    - Из payload извлекается `taskID` (`payload.task_id` или `entity_id` для `task.*` / `workflow.decision_recorded`).
    - Для событий `action_page.closed`, `task_handoff_updated` и `agent_lease.updated` добавляется silent-режим обновления: на других страницах они по-прежнему не показывают toast-баннер (возвращают `silent: true` или `null`), но если открыта страница `/t/<taskID>`, совпадающая с `taskID` события, запускается дебаунсированный `scheduleSoftRefresh("#task-live-region", ...)` без показа тоста при отложенном обновлении.
    - Если на `/t/<currentTaskID>` приходит task-scoped событие с явным `taskID`, отличным от `<currentTaskID>`, оно не вызывает лишний soft-refresh текущей задачи.
- Откат: все изменения изолированы в Go SSR шаблонах, CSS и `ui_enhance.js`; удаление блока `#task-status-header`, параметра `view` и ветки `/t/` в `ui_enhance.js` мгновенно возвращает прежнее поведение без миграций БД.

## Code Map

- `internal/api/page_templates.go` -- расширение `threadPageView` полями `PipelineSteps []threadPipelineStepView`, `ActiveAgents []activeAgentLeaseView`, `View string`, `ViewAllURL`, `ViewDocsURL`, `ViewMessagesURL`, `DocsCount`, `MessagesCount`, `DecisionNotes []threadMessageView`.
- `internal/api/agent_leases.go` -- выделение/переиспользование helper для построения `[]activeAgentLeaseView` по срезу `[]store.AgentLease` (включая ACL-проверку `WaitingPagePath` и `StatusNote`) без дублирования кода.
- `internal/api/thread_page.go` -- нормализация `view`, вычисление пайплайна `buildThreadPipelineSteps`, загрузка активных leases задачи `TaskID`, подсчет ACL-видимых счетчиков и фильтрация секций в `buildTaskThreadView` и `handleGetTaskThreadHTML`.
- `internal/api/templates/thread.html` -- добавление `#task-status-header` (пайплайн + бейдж активного агента), контейнера `#task-live-region` с вкладками `#task-view-tabs` и условным рендером секций, сохранение `#reply-box` строго вне `#task-live-region`.
- `internal/api/templates/styles.css` -- стили `.tg-pipeline`, `.tg-pipeline-step`, `.tg-task-agent-strip` (в светлой/темной темах и на узких экранах `<640px`).
- `internal/api/templates/ui_enhance.js` -- поддержка `/t/{id}` -> `#task-live-region` в `getSoftRefreshTarget`, безопасный `canAutoSoftRefresh(targetSelector)` при фокусе в `#reply-box`, синхронизация `#task-status-header` из ответа soft-refresh, защита `initThreadComposer()` при частичном swap и silent soft-refresh для `agent_lease.updated`, `task_handoff_updated`, `action_page.closed` текущей задачи.
- `internal/api/thread_page_test.go` (или `internal/api/action_pages_test.go`) -- модульные и HTTP-тесты для всех сценариев OpenSpec.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=6, defer=0, reject=0`.
  - `ui_enhance.js`: moved `syncNavCountersFromHTML` into `htmx:afterSwap` before resetting `softRefreshPending` (with `200..299` status check) and guarded `#task-status-header` replacement with matching `data-task-id`.
  - `ui_enhance.js`: enforced strict `eventTaskID === currentTaskID` check on `#task-live-region` so non-task/other-task events show toast instead of refreshing the current thread.
  - `ui_enhance.js`: scoped `isEditable(active)` outside `targetEl` relaxation in `canAutoSoftRefresh` strictly to `targetSelector === "#task-live-region"`.
  - `ui_enhance.js`: handled `forceToast || epochMismatch` before `isSilent` in `notifyUpdate`, and prevented `silent` events from overwriting queued non-silent toast/callback in `scheduleSoftRefresh`.
  - `thread.html`: moved `.ErrorMessage` banner to `#reply-box` (visible across all `view` modes) and made kicker/sidebar `#task-messages` and `#task-docs` anchor links view-aware.

## Verification Strategy

- Модульные Go-тесты `buildThreadPipelineSteps` и `normalizeThreadViewFilter` для всех комбинаций `TaskStatus`, `SDDPhase`, `wf.Pending` и значений `view`.
- HTTP-тесты `GET /t/{id}` (с `sdd_session` и без него):
  - проверка рендера пайплайна и живого бейджа активного агента (включая локализованную фазу, `worktree_key`, прогресс `N/M`, экранирование HTML в `activity_summary` и строгую ACL-фильтрацию `restricted` `/p/{id}` ссылки);
  - проверка фильтра `?view=all`, `?view=docs`, `?view=messages` и fallback на неизвестный `view`, проверка `hx-target="#task-live-region"`, проверка сохранения ACL в содержимом и счетчиках вкладок;
  - проверка структуры DOM: `#task-status-header` и `#task-live-region` присутствуют, `#reply-box` находится строго вне `#task-live-region`;
  - проверка наличия в `/assets/ui_enhance.<hash>.js` логики сопоставления `/t/` -> `#task-live-region`, проверки `!targetEl.contains(active)` для сохранения фокуса в `#reply-box`, синхронизации `#task-status-header` и silent-обновления для `agent_lease.updated` / `task_handoff_updated` / `action_page.closed`.
- Полный прогон: `go vet ./...`, `go test -race ./internal/api/...`, `go test -race ./...` и `ctx agent spec validate`.
