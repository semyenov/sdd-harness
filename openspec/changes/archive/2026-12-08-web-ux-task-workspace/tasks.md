# Tasks: web-ux-task-workspace

## Phase 1: View-модели, пайплайн и живой статус агента в Go SSR

- [x] **1.1 Расширить структуры представления `/t/{id}` и helper активных leases**
  - Добавить `threadPipelineStepView` и поля пайплайна, активных агентов и фильтра `view` в `threadPageView` (`internal/api/page_templates.go`).
  - Выделить в `internal/api/agent_leases.go` переиспользуемый helper для сборки `[]activeAgentLeaseView` по переданному списку `[]store.AgentLease` и ACL-видимых открытых `ActionPage` (без N+1 и без утечки `restricted`-ссылок и `status_note`).
  - Проверка: `go test -race ./internal/api -run TestBuildActiveAgent`

- [x] **1.2 Реализовать пайплайн задачи, загрузку активного lease и фильтр `view` в `thread_page.go`**
  - Добавить `normalizeThreadViewFilter` (`all`, `docs`, `messages`) и `buildThreadPipelineSteps(task.Status, wf.Pending != nil, activeAgents)`.
  - В `buildTaskThreadView` загрузить активные leases задачи через `ListAgentLeases(TaskID: task.ID, ActiveOnly: true)`, вычислить ACL-безопасные счетчики `DocsCount` и `MessagesCount`, сформировать `DecisionNotes` для режима `view=docs` и URL вкладок `/t/{id}`, `/t/{id}?view=docs`, `/t/{id}?view=messages`.
  - Проверка: `go test -race ./internal/api -run TestTaskThread`

## Phase 2: Шаблон `thread.html`, стили и SSE soft-refresh в `ui_enhance.js`

- [x] **2.1 Обновить `internal/api/templates/thread.html` и `internal/api/templates/styles.css`**
  - Добавить `#task-status-header` с компактным `<ol class="tg-pipeline">` и полосой активного агента `#task-active-agent` (с фазой, `worktree_key`/веткой, прогрессом, активностью, относительным heartbeat и ACL-проверенной ссылкой на `/p/{id}`).
  - Обернуть вкладки `#task-view-tabs` (`hx-boost="true" hx-target="#task-live-region" hx-select="#task-live-region" hx-swap="outerHTML" hx-push-url="true"`), баннер согласования, `#task-handoffs`, `#task-docs` и `#task-messages` в `<div id="task-live-region" data-task-id="{{.TaskID}}">`, оставив `#reply-box` строго вне `#task-live-region`.
  - Добавить в `styles.css` стили `.tg-pipeline`, `.tg-pipeline-step`, `.tg-task-agent-strip` с поддержкой светлой/темной тем и мобильной адаптацией (`<640px`).
  - Проверка: `go test -race ./internal/api -run TestThread`

- [x] **2.2 Подключить `/t/{id}` к SSE soft-refresh в `internal/api/templates/ui_enhance.js`**
  - Расширить `getSoftRefreshTarget()` для динамического пути `/t/{id}` -> `#task-live-region`.
  - Обновить `canAutoSoftRefresh(targetSelector)` так, чтобы фокус внутри `#reply-box` (вне `targetEl`) не блокировал soft-refresh `#task-live-region` и не терялся при swap.
  - Синхронизировать `#task-status-header` из HTML-ответа soft-refresh, защитить `initThreadComposer()` от переинициализации при swap вне `#reply-box`, и добавить task-scoped silent soft-refresh для `agent_lease.updated`, `task_handoff_updated` и `action_page.closed`.
  - Проверка: `go test -race ./internal/api -run TestThreadLiveRefresh`

## Phase 3: Автоматизированные тесты и верификация

- [x] **3.1 Покрыть тестами все сценарии OpenSpec и выполнить полную проверку**
  - Добавить автоматизированные тесты в `internal/api/` для всех `Scenario:` из `specs/action-pages/spec.md` (пайплайн и живой бейдж агента с ACL и экранированием HTML, фильтр `view` с HTMX/no-JS fallback и ACL-счетчиками, SSE soft-refresh `#task-live-region` + `#task-status-header` с изоляцией `#reply-box`).
  - Выполнить `go vet ./...`, `go test -race ./internal/api/...`, `go test -race ./...` и `ctx agent spec validate`.
