# Tasks: web-ux-inbox-triage-and-agents

## Phase 1: Топбар `#tg-nav-agents` и очистка `/inbox` и `/tasks` от бежевого блока агентов

- [x] **1.1 Добавить живой индикатор `Агенты` (`#tg-nav-agents`) в `navShellView` и `hubTopNavHTML`**
  - Файлы: `internal/api/page_templates.go`, `internal/api/agent_leases.go`, `internal/api/templates/styles.css`.
  - Добавить поля `AgentsCount` и `AgentsState` (`working`/`warn`/`danger`) в `navShellView`/`navShellOpts`, вычислять их в `buildNavShell` (строго для авторизованных пользователей) и рендерить `<a id="tg-nav-agents" href="/agents" ...>Агенты</a>` с `data-count` и `data-agents-state`.
  - Обновить подсказку хоткеев в `hubUIFooterHTML` (`g i/t/a/p/s/e`) и добавить CSS-стили индикации состояний `#tg-nav-agents`.
  - Проверка: `go test -race ./internal/api -run "TestEditorialUI|TestAgents"`.

- [x] **1.2 Убрать тяжелую карточку `.tg-agents-strip` из `/inbox` и `/tasks` (с сохранением бейджа агента в карточках задач `/tasks`)**
  - Файлы: `internal/api/templates/inbox.html`, `internal/api/templates/tasks.html`, `internal/api/templates/agents_strip.html`, `internal/api/inbox_page.go`, `internal/api/tasks_page.go`, `internal/api/page_templates.go`.
  - Удалить секцию `.tg-agents-strip` из `inbox.html` и `tasks.html`, удалить неиспользуемый `agents_strip.html` и `renderActiveAgentsStrip`, сохранив загрузку `byTask` на `/tasks` для компактного бейджа активного агента в карточке задачи.
  - Проверка: `go test -race ./internal/api -run "TestInbox|TestTasks"`.

## Phase 2: Операторский пульт агентов `GET /agents`

- [x] **2.1 Расширить модель `activeAgentLeaseView` и поддержку `return_to=/agents` в `POST /leases/release`**
  - Файлы: `internal/api/agent_leases.go`, `internal/api/page_templates.go`.
  - Добавить парсинг `TaskProgress` (`N/M`, `M > 0`, `0 <= N <= M`) в `HasTaskProgressBar`, `TaskProgressDone`, `TaskProgressTotal`, флаги `HasConflict` и `IsStaleHeartbeat` (> 5 мин), поле `CopyWorktreeText` и поддержку безопасного `return_to=/agents` (с опциональным `filter=...`) в `POST /leases/release`.
  - Проверка: `go test -race ./internal/api -run "TestAgentLease"`.

- [x] **2.2 Реализовать Go SSR обработчик `GET /agents`, шаблон `agents.html` и стили карточек**
  - Файлы: `internal/api/agents_page.go`, `internal/api/templates/agents.html`, `internal/api/page_templates.go`, `internal/api/templates/styles.css`.
  - Реализовать `GET /agents` с проверкой `sdd_session` строго до чтения БД (минимальная форма входа для неавторизованных), `Cache-Control: no-store`, строгим CSP, нулем inline `style="..."` и строгим ACL для `restricted` `/p/{id}`, `status_note` и формы `Освободить`.
  - Добавить сводку-фильтры `#agents-filter-tabs` (`filter=all|waiting|working|conflicts` со счетчиками, HTMX boost и fallback на обычный GET) и полноценные карточки агентов `.tg-agent-card` внутри `#agents-list-wrap` (бейдж агента, фаза SDD, `<progress class="tg-agent-progress-bar">`, ссылка `/t/{id}`, копирование ветки/worktree, `activity_summary`, `status_note`, heartbeat с UTC и подсветкой > 5 мин, конфликты, кнопки `Ответить ->`, `Тред задачи`, `Освободить`).
  - Проверка: `go test -race ./internal/api -run "TestAgentsPage"`.

## Phase 3: Двухзонный `/inbox`

- [x] **3.1 Реализовать классификацию элементов, время ожидания и CTA в `inbox_page.go`**
  - Файлы: `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/agent_leases.go`.
  - Вычислить `NeedsAction`, `WaitingDuration`, `ActionLabel` и разделить элементы на `ActionItems` и `BackgroundItems` для `scope=mine` и `scope=all` без изменения логики `scope=waiting` и `buildUnifiedInbox`.
  - Проверка: `go test -race ./internal/api -run "TestInbox"`.

- [x] **3.2 Обновить шаблон `inbox.html` и стили `styles.css` для двух зон**
  - Файлы: `internal/api/templates/inbox.html`, `internal/api/templates/styles.css`.
  - Отрендерить `#inbox-action-zone` ("Требуют действия сейчас") и `#inbox-background-zone` ("Фон и архив") внутри `#inbox-list-wrap` с сохранением `.tg-mail-list > .tg-mail-item`, скрытием пустых зон, компактным видом фоновых карточек (сниженный шум пилюль) и сохранением `hx-select-oob` поисковой формы.
  - Проверка: `go test -race ./internal/api -run "TestInboxTriage|TestEditorialUI"`.

## Phase 4: Живое SSE-обновление, навигация `ui_enhance.js` и верификация

- [x] **4.1 Обновить `ui_enhance.js` для `/agents`, хоткея `g a`, `Cmd+K` и синхронизации `#tg-nav-agents`**
  - Файл: `internal/api/templates/ui_enhance.js`.
  - Добавить `g a` -> `/agents`, пункт `Агенты` в `collectCmdkItems()`, `SOFT_REFRESH_TARGETS["/agents"] = "#agents-list-wrap"`, тихую обработку `agent_lease.updated` и обработку `action_page.*` на `/agents` без спама тостами.
  - В `syncNavCountersFromHTML` синхронизировать `#tg-nav-agents` (`data-count` и `data-agents-state`) на всех страницах и `#agents-filter-tabs` на `/agents` из того же HTTP-ответа через `DOMParser` + `importNode` + `replaceChildren` без `innerHTML` и без дополнительных запросов.
  - Проверка: `go test -race ./internal/api -run "TestEditorialUI|TestAgentsPage|TestInboxTriage"`.

- [x] **4.2 Добавить и обновить автоматизированные тесты по всем сценариям OpenSpec и выполнить полную верификацию**
  - Файлы: `internal/api/agents_page_test.go`, `internal/api/inbox_triage_test.go`, `internal/api/agent_leases_test.go`, `internal/api/agent_lease_activity_test.go`, `internal/api/editorial_ui_test.go`.
  - Обновить существующие тесты, проверявшие `.tg-agents-strip` на `/inbox` и `/tasks`, и покрыть тестами все новые и измененные `Scenario:` из `specs/action-pages/spec.md` и `specs/agent-live-activity-ui/spec.md` (включая ACL, auth до БД, фильтры, `<progress>`, stale heartbeat > 5 мин, отсутствие inline `style="..."` и поведение `ui_enhance.js`).
  - Проверка: `go vet ./... && go test -race ./... && ctx agent spec validate --dir .`.
