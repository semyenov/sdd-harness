# Tasks: Командный Web UI (`team-web-ui`)

## Фаза 1: Правила стека, контракты и слой хранения (PostgreSQL + MemoryStore)

- [x] **1.1 Закрепить расширение фронтенд-исключения для `ui/web/` и обновить `.gitignore`**
  - Файлы: `AGENTS.md`, `openspec/config.yaml`, `.agents/skills/sdd-verify/SKILL.md`, `.gitignore`
  - Действие: добавить `ui/web/` рядом с `ui/opentui/` как утвержденное исключение для опционального веб-клиента представления; добавить `/ui/web/node_modules/` и `/ui/web/dist/` в `.gitignore`.
  - Проверка: `git diff AGENTS.md openspec/config.yaml .agents/skills/sdd-verify/SKILL.md .gitignore`

- [x] **1.2 Добавить контракты командных задач, сессий и событий в `internal/contracts`**
  - Файлы: `internal/contracts/contracts.go`
  - Действие: определить типы `TaskStatus` (`todo|in_progress|in_review|done|archived`), события `EventTaskCreated`, `EventTaskUpdated`, `EventTaskPinsUpdated`, структуры `Task`, `TaskPinDetail`, `PublicActor`, `WebSession`.
  - Проверка: `go test -race ./internal/contracts/...`

- [x] **1.3 Добавить миграцию `00005_team_tasks_and_web_sessions.sql` и реализовать методы `store.Repository` в `PGStore` и `MemoryStore`**
  - Файлы: `internal/store/migrations/00005_team_tasks_and_web_sessions.sql`, `internal/store/schema/schema.sql`, `internal/store/interface.go`, `internal/store/tasks_sessions_postgres.go`, `internal/store/tasks_sessions_memory.go`, `internal/store/tasks_sessions_test.go`
  - Действие: создать таблицы `tasks` и `web_sessions`, добавить в `Repository` методы `CreateTask`, `GetTask`, `ListTasks`, `UpdateTask` (с проверкой `expected_revision` -> `ErrConflict`), `ListActors`, `CreateWebSession`, `GetWebSessionByTokenHash`, `TouchWebSession`, `DeleteWebSession`, `DeleteExpiredWebSessions`; покрыть unit-тестами `MemoryStore` и интеграционным тестом PostgreSQL.
  - Проверка: `go test -race ./internal/store/...`

## Фаза 2: OpenViking Read-Only Browser и сборка Task Context Pack по `task_id`

- [x] **2.1 Реализовать read-only клиент OpenViking (`Tree`, `List`, `ReadLayer` L0/L1/L2) с белым списком URI**
  - Файлы: `internal/openviking/browser.go`, `internal/openviking/overviews.go`, `internal/openviking/browser_test.go`
  - Действие: добавить интерфейс `Browser` и реализацию на `*Client` (`GET /api/v1/fs/tree`, `GET /api/v1/fs/ls`, `GET /api/v1/content/abstract|overview|read`), строгую валидацию URI (`viking://resources` и `viking://agent/skills`), экспортируемые хелперы fallback-сводок L0/L1 и `httptest`-тесты.
  - Проверка: `go test -race ./internal/openviking/...`

- [x] **2.2 Расширить `contextpack.Assemble` поддержкой `task_id`**
  - Файлы: `internal/contextpack/pack.go`, `internal/contextpack/pack_test.go`
  - Действие: добавить опциональный `TaskID` в `contextpack.Request`; при его передаче автоматически подгружать `tasks` и `task_material_pins`, объединять закрепленные URI с `PinnedURIs`, подставлять связанную `SpecSlug` и резервный `Query`, сохраняя бюджет `max_bytes` и обратную совместимость.
  - Проверка: `go test -race ./internal/contextpack/...`

## Фаза 3: HTTP API `control-plane` (Auth/CSRF, Tasks, Context Explorer, Static SPA)

- [x] **3.1 Реализовать `HttpOnly`-cookie сессии, CSRF-защиту и `GET /api/v1/actors`**
  - Файлы: `internal/api/auth_session.go`, `internal/api/server.go`, `internal/api/reliability_recovery.go`, `internal/api/auth_session_test.go`
  - Действие: добавить `POST /api/v1/auth/session`, `DELETE /api/v1/auth/session`, расширить `GET /api/v1/me` (`auth_mode`, `csrf_token`), `GET /api/v1/actors` (без `token_hash`), поддержку cookie `sdd_session` в `authenticateRequest` (включая `GET /api/v1/events`) и проверку `X-CSRF-Token` для изменяющих запросов с cookie-аутентификацией; покрыть тестами RBAC, CSRF и cookie-флагов.
  - Проверка: `go test -race -run 'TestWebSession|TestActors|TestEventsCookie' ./internal/api/...`

- [x] **3.2 Реализовать Huma API командных задач и обновление события при изменении пинов**
  - Файлы: `internal/api/tasks.go`, `internal/api/task_pins.go`, `internal/api/server.go`, `internal/api/tasks_test.go`
  - Действие: зарегистрировать `GET /api/v1/tasks`, `POST /api/v1/tasks`, `GET /api/v1/tasks/{id}`, `PATCH /api/v1/tasks/{id}` (с `expected_revision` -> `409 Conflict`), расширить `POST /api/v1/context/pack` полем `task_id`, публиковать события `task.created`, `task.updated`, `task.pins_updated`; покрыть API-тестами.
  - Проверка: `go test -race -run 'TestTasksAPI|TestContextPackByTask' ./internal/api/...`

- [x] **3.3 Реализовать read-only эндпоинты OpenViking Explorer с PostgreSQL fallback и раздачу статики SPA**
  - Файлы: `internal/api/context_explorer.go`, `internal/api/web_static.go`, `internal/api/server.go`, `cmd/control-plane/main.go`, `internal/api/context_explorer_test.go`, `internal/api/web_static_test.go`
  - Действие: добавить `GET /api/v1/context/tree`, `GET /api/v1/context/node`, `GET /api/v1/context/skills` (с fallback на PostgreSQL `materials`/`blobs` и `BuiltinSkills` при сбое OpenViking), добавить `CONTROL_PLANE_WEB_DIST_DIR` и `WEB_SESSION_TTL` в `cmd/control-plane/main.go`, реализовать `web_static.go` с SPA fallback и заголовками безопасности без перехвата `/api/*`, `/mcp`, `/health`, `/openapi*`, `/docs`, `/schemas/*`.
  - Проверка: `go test -race ./internal/api/... ./cmd/control-plane/...`

## Фаза 4: Web SPA `ui/web/` (TypeScript + React + Vite + Bun)

- [x] **4.1 Инициализировать проект `ui/web/` (React + TypeScript + Vite + Bun), API-клиент, SSE `recovery.v1` и базовые компоненты**
  - Файлы: `ui/web/package.json`, `ui/web/tsconfig.json`, `ui/web/vite.config.ts`, `ui/web/index.html`, `ui/web/src/main.tsx`, `ui/web/src/styles/app.css`, `ui/web/src/api/types.ts`, `ui/web/src/api/client.ts`, `ui/web/src/api/sse.ts`, `ui/web/src/components/MarkdownView.tsx`, `ui/web/src/components/ShaConfirmModal.tsx`, `ui/web/src/App.tsx`, `ui/web/src/pages/LoginPage.tsx`
  - Действие: настроить сборку Vite с dev-прокси на `control-plane`, реализовать cookie/CSRF клиент, потоковый `fetch` SSE клиент с `Recovery-Version: recovery.v1` и `Last-Event-ID`, безопасный рендерер Markdown без raw HTML, модальное подтверждение SHA-256, экран входа и оболочку навигации со статусной шапкой.
  - Проверка: `cd ui/web && bun install && bun run typecheck && bun run build`

- [x] **4.2 Реализовать разделы «Задачи» и «Контекст» (`viking://` L0/L1/L2 + гибридный поиск)**
  - Файлы: `ui/web/src/pages/TasksPage.tsx`, `ui/web/src/pages/ContextPage.tsx`
  - Действие: реализовать список/фильтры/создание/редактирование карточки задач, смену статуса/фазы с обработкой `409 Conflict`, управление `task_material_pins` и `pinned_uris`, интерактивную сборку `context/pack` с бюджетом `max_bytes`, список связанных proposals/admissions; реализовать проводник дерева `viking://resources/` с переключением L0/L1/L2, вкладку `skills`, баннер fallback-режима, гибридный поиск по зонам и быструю привязку материала к задаче.
  - Проверка: `cd ui/web && bun run typecheck && bun run build`

- [x] **4.3 Реализовать разделы «Governance» и «Мониторинг» и написать тесты `ui/web`**
  - Файлы: `ui/web/src/pages/GovernancePage.tsx`, `ui/web/src/pages/MonitoringPage.tsx`, `ui/web/src/api/client.test.ts`, `ui/web/src/api/sse.test.ts`, `ui/web/src/components/MarkdownView.test.tsx`, `ui/web/src/pages/GovernancePage.test.tsx`
  - Действие: реализовать `specs` approve, `proposals` create/approve/reject (SHA-256 модал, обработка `409`/`422`, RBAC-скрытие/блокировка для non-admin), `sources` sync/republish; реализовать живую SSE-ленту с авто-обновлением разделов, таблицы `admissions`, `audit`, `ownership` (+ конфликты и transfer для `admin`); покрыть критическую логику и компоненты тестами `bun test`.
  - Проверка: `cd ui/web && bun run typecheck && bun test && bun run build`

## Фаза 5: Docker, Makefile и сквозная верификация

- [x] **5.1 Обновить `deploy/docker/Dockerfile.control-plane` и `Makefile`**
  - Файлы: `deploy/docker/Dockerfile.control-plane`, `Makefile`
  - Действие: добавить multi-stage сборку `ui/web` в `Dockerfile.control-plane` (`oven/bun:1-alpine` -> `/var/lib/sdd/web`, `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`); добавить в `Makefile` цели `web-install`, `web-build`, `web-test`, `web-dev` и включить `web-test` в `make check`.
  - Проверка: `make web-build && make check`

- [x] **5.2 Выполнить полную верификацию, guard-тесты и PostgreSQL-интеграцию**
  - Файлы: все затронутые пакеты
  - Действие: запустить `go vet ./...`, `go test -race ./...`, `go test -race ./cmd/harness-hook/...`, `make web-test`, `make web-build`, `make opentui-test`, `ctx spec validate --dir . --change team-web-ui` и интеграционные тесты PostgreSQL (при доступной локальной БД).
  - Проверка: `make check && make web-build && go test -race ./cmd/harness-hook/...`
