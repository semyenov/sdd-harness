# Tasks: agent-live-activity-ui

## Phase 1: Хранилище и API `agent_leases`

- [x] **1.1 Добавить миграцию и обновить схему `agent_leases`**
  - Создать `internal/store/migrations/20261208010000_agent_lease_activity.sql` (`activity_summary`, `task_progress` с `DEFAULT ''`) и обновить `internal/store/schema/schema.sql`.
  - Проверка: `go test -race ./internal/store/...`
- [x] **1.2 Обновить `AgentLease`, `MemoryStore` и `PGStore`**
  - Добавить `ActivitySummary` и `TaskProgress` в `internal/store/agent_leases.go` с нормализацией (очистка управляющих символов, max 160 рун, строгий формат `N/M` max 32 руны) и реализовать сохранение, обратную совместимость при пустых полях и очистку при `ReleaseAgentLease` в `agent_leases_memory.go` и `agent_leases_postgres.go`.
  - Проверка: `go test -race ./internal/store/...`
- [x] **1.3 Обновить HTTP API `/api/v1/leases/heartbeat` и `/api/v1/leases/takeover`**
  - Добавить `activity_summary` и `task_progress` во входные структуры `internal/api/agent_leases.go` и прогнать их через fail-closed `scanLeaseTextFields`.
  - Проверка: `go test -race ./internal/api -run TestAgentLease`

## Phase 2: Безопасная телеметрия в `harnessd`

- [x] **2.1 Реализовать `formatSafeActivitySummary` и фиксацию активности в `Engine`**
  - Добавить `SessionBinding.LastActivitySummary` в `internal/harness/engine.go`, вычислять безопасную сводку на разрешенных `EventPreTool`/`EventPostTool` (относительный путь внутри worktree для file-инструментов, бинарник + безопасная подкоманда для shell, без сырых аргументов/флагов/секретов/путей хоста).
  - Проверка: `go test -race ./internal/harness/...`
- [x] **2.2 Передавать `activity_summary` и `task_progress` в `syncLeasesOnce`**
  - В `internal/harness/leases.go` вычислять `done/total` через `countChangeTasks`, добавлять `activity_summary` и `task_progress` в payload heartbeat и структуру `RemoteLease`.
  - Проверка: `go test -race ./internal/harness -run TestLease`

## Phase 3: Обогащение view и Go SSR UI (`/inbox`, `/tasks`)

- [x] **3.1 Обогатить `activeAgentLeaseView` и `taskOverviewItemView`**
  - В `internal/api/agent_leases.go`, `internal/api/page_templates.go` и `internal/api/tasks_page.go` подтягивать `TaskTitle`/`TicketKey`, последнюю видимую по `canAccessTaskMail` L0-заметку `status_note` (до 140 рун), локализованную фазу (`Спецификация`, `Реализация`, `Ревью`), относительное время heartbeat (`только что`, `N сек назад`, `N мин назад`, `N ч назад`) с точным UTC в `HeartbeatAt`, а также `ActivitySummary` и `TaskProgress`.
  - Проверка: `go test -race ./internal/api -run "TestInbox|TestTasks|TestAgentLease"`
- [x] **3.2 Обновить HTML-шаблоны и стили**
  - Обновить `internal/api/templates/inbox.html`, `internal/api/templates/tasks.html`, `internal/api/templates/agents_strip.html` и `internal/api/templates/styles.css` для отображения человекочитаемой активности в `tg-agents-strip` и компактных бейджей прогресса/активности в карточках `/tasks`.
  - Проверка: `go test -race ./internal/api/...`

## Phase 4: Автоматизированные тесты и верификация

- [x] **4.1 Покрыть тестами все OpenSpec `Scenario:` и проверить сборку**
  - Добавить unit/HTTP/SSR-тесты в `internal/harness/`, `internal/store/` и `internal/api/` на все сценарии `specs/remote-sdd-harness/spec.md` и `specs/action-pages/spec.md`.
  - Проверка: `go vet ./... && go test -race ./... && go run ./cmd/ctx spec validate --dir .`
