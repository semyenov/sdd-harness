# Design: Командный Web UI (`team-web-ui`)

## Архитектура

Решение расширяет `control-plane` как единую точку входа (single-origin) для браузерного SPA-клиента `ui/web/`, сохраняя строгую границу безопасности между браузером, PostgreSQL 17 и немодифицированным контейнером OpenViking (AGPL-3.0, доступ исключительно по HTTP).

```text
Browser (ui/web SPA: React + TS + Vite)
   |
   |  Same-origin HTTP/JSON + Cookie (sdd_session, HttpOnly) + X-CSRF-Token
   |  + fetch ReadableStream SSE (Recovery-Version: recovery.v1)
   v
control-plane (Go 1.26, chi + Huma v2)
   |-- Static/SPA handler (CONTROL_PLANE_WEB_DIST_DIR -> index.html fallback)
   |-- Auth & CSRF middleware (X-Workspace-Token | Bearer | sdd_session cookie)
   |-- Huma v2 API:
   |     /api/v1/auth/session (POST, DELETE)
   |     /api/v1/actors (GET)
   |     /api/v1/tasks, /api/v1/tasks/{id} (GET, POST, PATCH)
   |     /api/v1/tasks/{task}/pins, /api/v1/tasks/{task}/pins/{id} (existing, now emits task.pins_updated)
   |     /api/v1/context/pack (extended with optional task_id)
   |     /api/v1/context/tree, /api/v1/context/node, /api/v1/context/skills (read-only OV + PG fallback)
   |     /api/v1/specs*, /api/v1/proposals*, /api/v1/sources*, /api/v1/admissions, /api/v1/audit, /api/v1/context/ownership*
   |-- Raw chi SSE: /api/v1/events (recovery.v1, now accepts cookie auth too)
   |
   +--> PostgreSQL 17 (goose 00005: tasks, web_sessions + existing tables)
   +--> OpenViking HTTP (:1933, X-API-Key stays server-side only)
          GET /api/v1/fs/tree, /api/v1/fs/ls
          GET /api/v1/content/abstract (L0), /overview (L1), /read (L2)
          POST /api/v1/search/find (existing)
          POST /api/v1/content/write (only via governed publication pipeline)
```

### 1. Владение данными и схема PostgreSQL (`00005_team_tasks_and_web_sessions.sql`)

Добавляется миграция `internal/store/migrations/00005_team_tasks_and_web_sessions.sql` (и синхронно обновляются `internal/store/schema/schema.sql`, `PGStore` и `MemoryStore`):

1. **`tasks`**:
   - `id UUID PRIMARY KEY`
   - `ticket_key TEXT NOT NULL DEFAULT ''` (индекс по `lower(ticket_key)` для фильтрации/поиска по тикетам, например `RISKINT-169`)
   - `title TEXT NOT NULL`
   - `description TEXT NOT NULL DEFAULT ''`
   - `status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo','in_progress','in_review','done','archived'))`
   - `phase TEXT NOT NULL DEFAULT 'spec' CHECK (phase IN ('spec','implement','review'))`
   - `assignee_actor_id TEXT REFERENCES actors(id)`
   - `created_by TEXT NOT NULL REFERENCES actors(id)`
   - `spec_id TEXT REFERENCES specs(id)`
   - `pinned_uris_json JSONB NOT NULL DEFAULT '[]'::jsonb` (список валидных URI `viking://resources/...`, включая каталоги/документы)
   - `revision BIGINT NOT NULL DEFAULT 1`
   - `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`
   - `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`
   - Существующая таблица `task_material_pins(task_id UUID, material_id, version_id)` и `proposals.task_uuid UUID` связываются с `tasks.id` на уровне запросов без разрушающей миграции существующих данных.

2. **`web_sessions`**:
   - `id TEXT PRIMARY KEY`
   - `session_token_hash TEXT NOT NULL UNIQUE` (`SHA-256` от 32-байтного случайного токена из `crypto/rand`)
   - `csrf_token TEXT NOT NULL` (32-байтный hex-токен из `crypto/rand`)
   - `actor_id TEXT NOT NULL REFERENCES actors(id)`
   - `expires_at TIMESTAMPTZ NOT NULL`
   - `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`
   - `last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()`
   - Индекс на `expires_at` для очистки просроченных сессий.

### 2. Wire-контракты и границы безопасности

1. **Аутентификация и CSRF (`internal/api/auth_session.go`, `internal/api/server.go`):**
   - `POST /api/v1/auth/session`: принимает `{"token": "<actor_token>"}`. Проверяет токен через `GetActorByTokenHash(HashToken(token))` и `actor.Active`. Создает запись в `web_sessions` (TTL по умолчанию 12 часов, настраивается `WEB_SESSION_TTL`, default `12h`). Возвращает `Set-Cookie: sdd_session=<raw>; Path=/; HttpOnly; SameSite=Lax; Max-Age=<sec>` (+ `Secure`, если `r.TLS != nil` или `X-Forwarded-Proto == "https"`). Тело ответа: `{actor: {id, name, role}, csrf_token, expires_at}`. Сырой токен актора и сырой токен сессии никогда не пишутся в логи и `audit_events`.
   - `DELETE /api/v1/auth/session`: требует валидной cookie-сессии и заголовка `X-CSRF-Token`, удаляет запись из `web_sessions` и выставляет `Set-Cookie: sdd_session=; Path=/; HttpOnly; SameSite=Lax; Max-Age=-1`.
   - `GET /api/v1/me`: при аутентификации через cookie дополнительно возвращает `auth_mode: "cookie"` и `csrf_token` (при Bearer/Header -- `auth_mode: "token"`, `csrf_token: ""`).
   - **Порядок аутентификации в `authenticateRequest`:** `X-Workspace-Token` -> `Authorization: Bearer` -> cookie `sdd_session` (валидация `expires_at > now` и `actor.Active`).
   - **CSRF-защита:** для любого запроса, аутентифицированного через `sdd_session` cookie (и не передавшего явный Bearer/`X-Workspace-Token`), с методом `POST`, `PUT`, `PATCH` или `DELETE` (кроме публичного `POST /api/v1/auth/session`), сервер MUST сравнить заголовок `X-CSRF-Token` с `session.CSRFToken` через `subtle.ConstantTimeCompare`. При несовпадении возвращается `403 Forbidden`.
   - **RBAC:** сохраняется без исключений -- `viewer` может вызывать только `GET`/`HEAD` и `POST /api/v1/context/pack` (и `DELETE /api/v1/auth/session` для выхода из собственной сессии); `member` может создавать/редактировать задачи, пины, предложения, admissions и запускать `sources/sync`; только `admin` может `specs/{slug}/approve`, `proposals/{id}/approve|reject`, `POST /api/v1/sources`, `POST /api/v1/context/ownership/transfer`.
   - **`GET /api/v1/actors`:** возвращает активных акторов `{id, name, role, active}` для всех аутентифицированных ролей (`token_hash` никогда не сериализуется).

2. **Командные задачи (`internal/api/tasks.go`, `internal/contracts/contracts.go`):**
   - `GET /api/v1/tasks?status=&phase=&assignee=&q=&spec_id=&limit=`: список задач с фильтрацией, сортировкой по `updated_at DESC`, с вычисляемыми счетчиками `pins_count` и `proposals_count` + `spec_slug`.
   - `POST /api/v1/tasks` (`member`/`admin`): создает задачу (`title` обязателен, `ticket_key`, `description`, `status`, `phase`, `assignee_actor_id`, `spec_id`, `pinned_uris`), валидирует `pinned_uris` (только префикс `viking://resources/`), пишет событие `task.created` в `events`.
   - `GET /api/v1/tasks/{id}`: возвращает полную карточку задачи, список `pins` (с обогащением `title`, `viking_uri`, `zone`, `current_sha256`, `pinned_sha256`, `outdated`), `pinned_uris`, связанную спеку (`spec_slug`, `spec_status`, `spec_revision`) и список связанных `proposals` (`task_uuid = id`).
   - `PATCH /api/v1/tasks/{id}` (`member`/`admin`): частичное обновление полей задачи с обязательным `expected_revision`; при несовпадении возвращает `409 Conflict` с текущей `revision`; при успехе инкрементирует `revision` и пишет событие `task.updated`.
   - `PUT /api/v1/tasks/{task}/pins/{id}`: существующий CAS-контракт сохраняется 100%, дополнительно записывает событие `task.pins_updated` в `events`, чтобы Web UI обновлял карточку задачи в реальном времени.
   - `POST /api/v1/context/pack`: добавляется опциональное поле `task_id` (UUID). Если `task_id` задан, `contextpack.Assemble` загружает задачу и её `task_material_pins`, добавляет URI закрепленных материалов и `task.PinnedURIs` в начало списка `PinnedURIs`, подставляет `SpecSlug` связанной спеки (если `spec_slug` не передан явно) и использует `ticket_key + title` как резервный `query` при пустом `query`.

3. **OpenViking Read-Only Explorer и поведение при сбоях (`internal/openviking/browser.go`, `internal/api/context_explorer.go`):**
   - Граница OpenViking (AGPL-3.0): только HTTP-вызовы к немодифицированному контейнеру `:1933`; никаких прямых записей из браузера; строгий белый список URI:
     - `viking://resources` и `viking://resources/...`
     - `viking://agent/skills` и `viking://agent/skills/...`
     - Запросы к `viking://user/...`, `viking://system/...`, `..` или иным схемам отклоняются с `400 Bad Request` / `403 Forbidden`.
   - Новый интерфейс `openviking.Browser`:
     - `Tree(ctx, uri string, levelLimit int) ([]TreeNode, error)` (`GET /api/v1/fs/tree`)
     - `ReadLayer(ctx, uri string, layer string) (string, error)` (`GET /api/v1/content/abstract` для `l0`, `GET /api/v1/content/overview` для `l1`, `GET /api/v1/content/read` для `l2`)
   - Эндпоинты `control-plane`:
     - `GET /api/v1/context/tree?uri=viking://resources&depth=3` -> `{root_uri, source: "openviking"|"postgres_fallback", degraded, warning?, nodes: [...]}` (узлы обогащаются `material_id`, `zone`, `source_version`, `blob_sha256` из PostgreSQL, чтобы UI мог сразу пинить материал к задаче).
     - `GET /api/v1/context/node?uri=viking://...&layer=l0|l1|l2` -> `{uri, is_dir, layer, source, degraded, content, material?: {id, title, zone, revision, source_version, blob_sha256, toc, provenance}}`.
     - `GET /api/v1/context/skills` -> `{source, degraded, skills: [{uri, name, description, content}]}`.
   - **Поведение при недоступности OpenViking:** если `OPENVIKING_URL` не настроен или OpenViking отвечает ошибкой/таймаутом (таймаут чтения 4s), `control-plane` НЕ возвращает 500, а строит дерево `viking://resources/` из активных материалов PostgreSQL (`confirmed`, `team`), вычисляет детерминированные L0/L1 сводки каталогов через хелперы `internal/openviking/overviews.go`, отдает L2 из `blobs` и `BuiltinSkills()` для навыков, выставляя `source: "postgres_fallback"` и `degraded: true`.

4. **Раздача Web SPA (`internal/api/web_static.go`, `cmd/control-plane/main.go`):**
   - Новая переменная окружения `CONTROL_PLANE_WEB_DIST_DIR` (опциональная, default `""`). Если задана и содержит `index.html`, `api.Dependencies.WebUI` получает `os.DirFS(dir)`.
   - Хендлер регистрируется на `r.NotFound` (или fallback-маршруте `chi`) и обрабатывает только `GET`/`HEAD` для путей, НЕ начинающихся с `/api/`, `/mcp`, `/health`, `/openapi`, `/docs`, `/schemas/`.
   - Существующие файлы (ассеты `/assets/*`) отдаются напрямую с `Cache-Control: public, max-age=31536000, immutable` для хешированных ассетов, остальные SPA-маршруты (`/tasks`, `/tasks/:id`, `/context`, `/governance`, `/monitoring`) отдают `index.html` с `Cache-Control: no-cache` и заголовками безопасности (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`).

5. **Фронтенд SPA `ui/web/` (TypeScript + React + Vite + Bun):**
   - Структура каталога:
     - `ui/web/package.json`, `ui/web/tsconfig.json`, `ui/web/vite.config.ts`, `ui/web/index.html`, `ui/web/bun.lock`
     - `ui/web/src/api/client.ts` (типизированный HTTP-клиент с `credentials: 'same-origin'`, автоподстановкой `X-CSRF-Token`, обработкой `401`/`403`/`409`/`422`)
     - `ui/web/src/api/sse.ts` (`fetch` + `ReadableStream` парсер SSE-фреймов с заголовком `Recovery-Version: recovery.v1`, хранением `Last-Event-ID` и `Stream-Epoch`, экспоненциальным backoff при разрыве)
     - `ui/web/src/components/MarkdownView.tsx` (безопасный рендер Markdown через `react-markdown` + `remark-gfm` без `rehype-raw`, чтобы исключить XSS из синхронизированных документов)
     - `ui/web/src/components/ShaConfirmModal.tsx` (модальное подтверждение `slug`/`id`, `revision`, полного `SHA-256` и опциональной причины отклонения)
     - `ui/web/src/pages/LoginPage.tsx`
     - `ui/web/src/pages/TasksPage.tsx` (список, фильтры, создание, карточка задачи, смена статуса/фазы с `expected_revision`, управление `task_material_pins` + `pinned_uris`, интерактивный `context/pack` с бюджетом `max_bytes`, связанные `proposals` и `admissions`)
     - `ui/web/src/pages/ContextPage.tsx` (дерево `viking://resources/`, переключатель L0/L1/L2, вкладка `skills`, гибридный поиск с фильтрами зоны, кнопка быстрого закрепления материала к выбранной задаче)
     - `ui/web/src/pages/GovernancePage.tsx` (`specs` + approve по SHA-256, `proposals` + create/approve/reject по SHA-256 с обработкой `409`/`422`, `sources` + sync / republish OpenViking)
     - `ui/web/src/pages/MonitoringPage.tsx` (живая лента SSE `events`, фильтруемые таблицы `admissions`, `audit` без утечки секретов, `ownership` + конфликты + передача владения для `admin`)
   - Все пользовательские подписи, заголовки, статусы и сообщения об ошибках -- на русском языке; технические идентификаторы (`viking://`, SHA-256, slug, API-статусы) -- в исходном виде.
   - В dev-режиме (`vite.config.ts`) настроен прокси `/api`, `/health`, `/mcp` на `http://127.0.0.1:8799` (переопределяется `VITE_API_TARGET`).

### 3. Затрагиваемые файлы и пакеты

- `AGENTS.md`, `openspec/config.yaml`, `.agents/skills/sdd-verify/SKILL.md`, `.gitignore`
- `internal/contracts/contracts.go`
- `internal/store/migrations/00005_team_tasks_and_web_sessions.sql`, `internal/store/schema/schema.sql`, `internal/store/interface.go`, `internal/store/postgres.go`, `internal/store/memory.go`, `internal/store/tasks_sessions_postgres.go`, `internal/store/tasks_sessions_memory.go`
- `internal/openviking/browser.go`, `internal/openviking/overviews.go`, `internal/openviking/client_test.go`
- `internal/contextpack/pack.go`, `internal/contextpack/pack_test.go`
- `internal/api/server.go`, `internal/api/auth_session.go`, `internal/api/tasks.go`, `internal/api/task_pins.go`, `internal/api/context_explorer.go`, `internal/api/web_static.go`, `internal/api/reliability_recovery.go`
- `cmd/control-plane/main.go`
- `ui/web/**`
- `deploy/docker/Dockerfile.control-plane`, `Makefile`

## Стратегия верификации

1. **Go unit и API тесты (`go test -race ./...`):**
   - `internal/store`: тесты `MemoryStore` на CRUD задач, `expected_revision` конфликты, фильтрацию, создание/поиск/удаление/истечение `web_sessions`.
   - `internal/openviking`: `httptest`-тесты для `Tree`, `List`, `ReadLayer` (L0/L1/L2), блокировки запрещенных URI (`viking://user/...`, `..`) и обработки ошибок OpenViking.
   - `internal/contextpack`: тесты `Assemble` с `task_id` (приоритет `task_material_pins` + `pinned_uris` + `spec_id`, соблюдение `max_bytes` и обратная совместимость без `task_id`).
   - `internal/api`: тесты `POST`/`DELETE /api/v1/auth/session`, cookie-флагов (`HttpOnly`, `SameSite=Lax`, `Secure` при HTTPS), CSRF-проверки (`403` без/с неверным `X-CSRF-Token`), RBAC для `viewer`/`member`/`admin`, CRUD задач + `409 Conflict`, `GET /api/v1/actors` (без утечки `token_hash`), `GET /api/v1/context/{tree,node,skills}` с живым mock OpenViking и с Postgres fallback, `GET /api/v1/events` по cookie с `Recovery-Version: recovery.v1`, раздачи SPA статики и отсутствия перехвата `/api/*`.
   - `cmd/harness-hook`: `go test -race ./cmd/harness-hook/...` (подтверждение сохранения stdlib-only инварианта).
2. **PostgreSQL 17 интеграционные тесты (`SDD_TEST_POSTGRES_DSN=... go test -count=1 ./internal/store`):**
   - Проверка миграции `00005_team_tasks_and_web_sessions.sql` на реальном PostgreSQL, CRUD задач, уникальности и истечения `web_sessions`, связки с `task_material_pins` и `proposals.task_uuid`.
3. **Frontend TypeScript / React / Vite верификация (`make web-test` и `make web-build`):**
   - `cd ui/web && bun install --frozen-lockfile && bun run typecheck && bun test && bun run build`
   - Модульные и компонентные тесты в `ui/web/src/**/*.test.ts(x)`: парсер SSE `recovery.v1` + `Last-Event-ID`, API-клиент с `X-CSRF-Token` и обработкой `401`/`409`/`422`, безопасный рендер Markdown (защита от `<script>`/raw HTML), RBAC-ограничения в Governance и сценарии ключевых экранов (Задачи, Контекст L0/L1/L2, Governance SHA-256, Мониторинг).
4. **Сквозная проверка стека:**
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx spec validate`, `opentui-test`, `web-test`).
   - Проверка `make build` и сборки `ui/web/dist` с локальным запуском проверки раздачи SPA через `control-plane` (в интеграционном тесте `httptest.Server`).
