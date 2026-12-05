# Proposal: Командный Web UI для задач, контекста OpenViking, governance и мониторинга (`team-web-ui`)

## Why

Сейчас команда взаимодействует с `control-plane` и общим контекстом в OpenViking (`viking://`) через одноразовые CLI-команды `ctx`, локальный терминальный `ctx tui` или встроенный OpenViking Studio (`/studio` на `:1933`). Такой набор инструментов создает существенные пробелы в командной работе:

1. **Нет единого командного пространства задач и их контекста:** в PostgreSQL уже есть `task_material_pins` (`GET`/`PUT /api/v1/tasks/{task}/pins`) и `proposals.task_uuid`, но отсутствует сама серверная сущность задачи (`tasks`) с карточкой, статусом, SDD-фазой, исполнителем и привязкой к спецификации. Команда не видит в браузере, кто над какой задачей работает и какой именно `context/pack` собирается для агента.
2. **Нет браузерного проводника командного контекста с governance-границей:** OpenViking Studio работает напрямую с `viking://` и не знает про SDD-задачи, RBAC `control-plane`, маскирование PII, fail-closed проверку `gitleaks`, утверждение по SHA-256, `admissions` и аудит хуков. Прямой доступ браузера к OpenViking также раскрывал бы `OPENVIKING_API_KEY`.
3. **Нет командного веб-портала для governance и наблюдаемости:** утверждение и отклонение `specs` и `proposals` с проверкой SHA-256, запуск синхронизации `sources`, просмотр живого потока событий `events` (`recovery.v1`), `admissions`, очищенного `audit` и конфликтов `ownership` требуют локальной настройки CLI/TUI на каждой машине.

## Утвержденная область действия (расширение фронтенд-исключения)

В рамках данного изменения утверждается расширение фронтенд-исключения стека в `AGENTS.md`, `openspec/config.yaml` и `.agents/skills/sdd-verify/SKILL.md`: наряду с `ui/opentui/`, каталог `ui/web/` является утвержденным исключением для опционального веб-клиента представления на TypeScript + React + Vite (сборка и тесты через `bun`). Все собственные сервисы (`control-plane`, `harnessd`), CLI (`ctx`) и хуки (`harness-hook`) остаются на 100% Go; `cmd/harness-hook` сохраняет инвариант использования только стандартной библиотеки Go.

## What Changes

1. **Расширение `team-context-hub` (`internal/store`, `internal/api`, `internal/contracts`, `internal/openviking`, `cmd/control-plane`):**
   - **Командный реестр задач (PostgreSQL + Huma API + SSE):** новая миграция `00005_team_tasks_and_web_sessions.sql` с таблицей `tasks` (UUID, `ticket_key`, `title`, `description`, `status`, `phase`, `assignee_actor_id`, `created_by`, `spec_id`, `pinned_uris_json`, `revision`, временные метки), поддержка в `PGStore` и `MemoryStore`, эндпоинты `GET /api/v1/tasks`, `POST /api/v1/tasks`, `GET /api/v1/tasks/{id}`, `PATCH /api/v1/tasks/{id}` (с оптимистичной блокировкой по `expected_revision`), `GET /api/v1/actors` (только публичные поля без `token_hash`), публикация событий `task.created`, `task.updated` и `task.pins_updated` в поток `events`.
   - **Браузерные `HttpOnly`-cookie сессии и CSRF:** таблица `web_sessions` (хранение только `SHA-256` хеша сессионного токена + `csrf_token` + срок жизни), эндпоинты `POST /api/v1/auth/session` (обмен существующего bearer-токена `control-plane` на cookie `sdd_session` с `HttpOnly; SameSite=Lax; Path=/` и `Secure` для HTTPS) и `DELETE /api/v1/auth/session`, расширение `authenticateRequest` поддержкой cookie с обязательной проверкой `X-CSRF-Token` на изменяющих запросах и сохранением 100% обратной совместимости для `Authorization: Bearer` и `X-Workspace-Token`, расширение `GET /api/v1/me` возвратом `auth_mode` и `csrf_token` для cookie-сессий.
   - **Read-only проводник OpenViking в `control-plane`:** расширение `internal/openviking/client.go` методами чтения дерева (`fs/tree`, `fs/ls`) и слоев L0/L1/L2 (`content/abstract`, `content/overview`, `content/read`) строго в пределах белых префиксов `viking://resources` и `viking://agent/skills`; новые Huma-эндпоинты `GET /api/v1/context/tree`, `GET /api/v1/context/node` и `GET /api/v1/context/skills` с автоматической деградацией на проекцию PostgreSQL `materials`/`blobs` и `openviking.BuiltinSkills()` при недоступности OpenViking.
   - **Раздача Web SPA на одном origin:** опциональное обслуживание собранного бандла `ui/web/dist` из `control-plane` через `CONTROL_PLANE_WEB_DIST_DIR` с SPA fallback на `index.html` без перехвата `/api/*`, `/mcp`, `/health`, `/openapi*`, `/docs` и `/schemas/*`.

2. **Расширение `task-context-assembly` (`internal/contextpack`, `internal/api`):**
   - Поддержка опционального `task_id` в `POST /api/v1/context/pack`: автоматическое включение закрепленных материалов задачи из `task_material_pins`, её `pinned_uris` и связанной спецификации (`spec_id`) с соблюдением бюджета `max_bytes` и обратной совместимостью для запросов без `task_id`.

3. **Новая возможность `team-web-ui` (`ui/web/`):**
   - Русскоязычный веб-клиент на TypeScript + React + Vite (управление зависимостями, сборка и тесты через `bun`), работающий строго через HTTP API и SSE `control-plane`:
     - **Экран входа и шапка:** вход по токену `control-plane` (cookie-сессия + CSRF), отображение актора/роли RBAC, статуса `control-plane`/PostgreSQL/OpenViking и статуса SSE-подключения.
     - **Раздел «Задачи»:** список задач с фильтрацией по статусу/фазе/исполнителю/поиску, создание и редактирование карточки задачи, смена статуса и SDD-фазы, управление `task_material_pins` и `pinned_uris`, интерактивный предпросмотр сборки `POST /api/v1/context/pack` с бюджетом `max_bytes`, список связанных `proposals` и `admissions`.
     - **Раздел «Контекст»:** иерархическое дерево `viking://resources/` с переключением слоев **L0 (Abstract) / L1 (Overview) / L2 (Markdown)**, индикация fallback-режима при деградации OpenViking, read-only просмотр `viking://agent/skills/`, гибридный поиск по зонам (`all`/`confirmed`/`team`) и безопасный рендеринг Markdown (без raw HTML / XSS).
     - **Раздел «Governance»:** просмотр и утверждение `specs` (модальное подтверждение `slug`, `revision`, полного `SHA-256`, обработка `409 Conflict`), очередь `proposals` с созданием новых предложений (fail-closed обработка `422` при секретах), `approve`/`reject` с подтверждением `SHA-256` (только `admin`), список и синхронизация `sources` (включая подтвержденный republish OpenViking).
     - **Раздел «Мониторинг»:** живая лента SSE `/api/v1/events` через `fetch` stream с заголовком `Recovery-Version: recovery.v1`, переподключением по `Last-Event-ID`/`Stream-Epoch` и авто-обновлением экранов, таблицы `admissions`, очищенного `audit` и `ownership` (просмотр владельцев URI, конфликтов и форма передачи владения для `admin`).

4. **Расширение `docker-runtime-and-proxy` и инфраструктура сборки (`deploy/docker/`, `Makefile`, `AGENTS.md`, `openspec/config.yaml`, `.agents/skills/sdd-verify/SKILL.md`, `.gitignore`):**
   - Multi-stage сборка `ui/web` в `deploy/docker/Dockerfile.control-plane` и передача `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`.
   - Цели `Makefile`: `web-install`, `web-build`, `web-test`, `web-dev` и включение `web-test` в `make check`.

## Non-Goals

- Никакой прямой записи из браузера в OpenViking `viking://resources/` (все изменения командного контекста проходят только через `POST /api/v1/proposals` -> `gitleaks` + маскирование PII -> SHA-256 approve от `admin`).
- Никакого раскрытия `OPENVIKING_API_KEY`, сырых bearer-токенов, `token_hash` или приватных путей `viking://user/...` / `viking://system/...` в браузер.
- Никакого запуска локальных git-операций, worktree или процессов агентов из браузера (`control-plane` не имеет доступа к локальным рабочим машинам разработчиков).
- Никаких сторонних интеграций почты, мессенджеров, календарей или внешних баг-трекеров (Jira/Linear/YouTrack) в v1.
- Никаких OIDC/SSO провайдеров в v1 (только обмен существующих токенов `control-plane` на `HttpOnly`-cookie сессии).
- Никаких изменений в зависимостях `cmd/harness-hook` (остается строго Go stdlib) и никаких поломок существующих CLI/TUI/MCP/SSE-клиентов.
