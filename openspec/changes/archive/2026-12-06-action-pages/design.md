# Design: Одноразовые страницы действий в стиле Telegra.ph (`action-pages`)

## Architecture

### 1. Доменная модель и хранилище (`internal/store/`)

- **Миграция `00008_action_pages.sql`** (PostgreSQL 17, запускается автоматически через `store.RunMigrations`):
  - Таблица `action_pages`:
    - `id uuid PRIMARY KEY`
    - `idempotency_key text NOT NULL DEFAULT ''` (уникальный индекс по `(created_by, idempotency_key) WHERE idempotency_key <> ''`)
    - `task_id uuid NULL REFERENCES tasks(id) ON DELETE SET NULL`
    - `created_by text NOT NULL REFERENCES actors(id)`
    - `title text NOT NULL`
    - `subtitle text NOT NULL DEFAULT ''`
    - `body_markdown text NOT NULL`
    - `mode text NOT NULL CHECK (mode IN ('single', 'multi', 'confirm'))`
    - `options_json jsonb NOT NULL` (`[]ActionPageOption`: `id`, `label`, `description`, `style`)
    - `sources_json jsonb NOT NULL DEFAULT '[]'::jsonb` (`[]SourceReference`: `material_id`, `version`, `status`)
    - `allow_comment boolean NOT NULL DEFAULT true`
    - `content_sha256 text NOT NULL` (SHA-256 от канонического JSON снимка `{title, subtitle, body_markdown, mode, options, sources, allow_comment}`)
    - `status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'answered'))`
    - `response_json jsonb NULL` (`ActionPageResponse`: `actor_id`, `actor_name`, `selected_ids`, `comment`, `page_sha256`, `responded_at`)
    - `created_at timestamptz NOT NULL DEFAULT now()`
    - `responded_at timestamptz NULL`
- **Интерфейс `store.Repository` (`internal/store/interface.go`):**
  - `CreateActionPage(ctx, page ActionPage) (ActionPage, error)` — идемпотентный повтор при совпадении `(created_by, idempotency_key)` и `content_sha256`; `ErrConflict` при совпадении `idempotency_key` с другим `content_sha256`.
  - `GetActionPage(ctx, id string) (ActionPage, error)` (`ErrNotFound` при отсутствии).
  - `ListActionPages(ctx, filter ActionPageFilter) ([]ActionPage, error)` (фильтр по `task_id`, `status`, лимит).
  - `RecordActionPageResponse(ctx, id string, expectedSHA string, resp ActionPageResponse) (ActionPage, error)` — атомарный `UPDATE ... WHERE id = $1 AND status = 'open' AND content_sha256 = $2`; при уже записанном ответе или несовпадении SHA возвращает `ErrConflict`.
- Реализации: `internal/store/action_pages_memory.go` (для `MemoryStore`) и `internal/store/action_pages_postgres.go` (прямой `pgxpool` на `PGStore`, как в `workflow_storage.go`).

### 2. HTTP API (Huma v2) и серверный рендер на чистом Go (`internal/api/`)

- **Huma API (защищено стандартным Huma auth/CSRF/RBAC middleware в `server.go`):**
  - `POST /api/v1/pages` — публикация страницы (запрещено для `viewer`; `Scanner == nil -> 503`; fail-closed `Scanner.SanitizeForIngestion` по JSON-снимку контента -> `422` при секретах или несанитизированных PII; лимит размера 128 KiB -> `422`; проверка каждого `source` через `Repo.GetMaterial` на `ExposureActive`, `ZoneConfirmed|ZoneTeam` и точный `BlobSHA256 == source.Version` -> `404`/`409`; проверка `task_id` при наличии). Возвращает созданную `ActionPage` и относительный путь `page_path: "/p/" + id`.
  - `GET /api/v1/pages/{id}` — чтение страницы и ее ответа (для агента и участников).
  - `GET /api/v1/pages?task_id=...&status=...&limit=...` — компактный список страниц.
- **Серверные HTML-маршруты на `chi.Router` (регистрируются ДО `registerWebStaticRoutes`):**
  - `GET /p/{id}`:
    - Вызывает `authenticateHTTPRequest`. Если не авторизован — рендерит чистую страницу входа в стиле `telegra.ph` (форма токена -> `POST /api/v1/auth/session` через `fetch` + перезагрузка, без `localStorage`/`sessionStorage`).
    - Если авторизован — рендерит `ActionPage` через `html/template` + встроенный CSS (`max-width: 720px`, editorial-типографика, темная/светлая схема через `prefers-color-scheme`, без сайдбара и дашборда).
    - Markdown (`body_markdown`) рендерится через `github.com/yuin/goldmark` с дефолтным безопасным HTML-рендерером (без `html.WithUnsafe()`, сырой HTML экранируется).
    - Отображает привязанные `sources` (название/URI при наличии, `material_id`, короткий SHA, статус), `content_sha256` и форму выбора (`radio` для `single`, `checkbox` для `multi`, кнопки для `confirm`, опциональный `textarea` комментария и скрытое поле `_csrf` + `page_sha256`). Если страница уже отвечена (`status == 'answered'`) — показывает квитанцию ответа (кто, когда, выбранные варианты, комментарий, SHA). Для `viewer` форма выбора скрыта с пометкой «только чтение».
  - `POST /p/{id}/respond`:
    - Вызывает `authenticateHTTPRequest`.
    - **Защита от подделки агентом:** отклоняет `AuthMode != "cookie"` с `403 Forbidden` (Bearer-only токен агента не может отправлять человеческий ответ).
    - Отклоняет `RoleViewer` с `403 Forbidden`.
    - Проверяет CSRF (`X-CSRF-Token` или поле формы `_csrf` через `constantTimeEqual` с `res.Session.CSRFToken`) -> `403 Forbidden`.
    - Проверяет `page_sha256 == page.ContentSHA256`, валидность `option_ids` относительно `page.Options` и `page.Mode` (`single`: ровно 1; `multi`: `>= 1`; `confirm`: ровно 1), прогоняет `comment` через `Scanner.SanitizeForIngestion` fail-closed (`422` при секретах/PII).
    - Вызывает `Repo.RecordActionPageResponse` (`409` при повторной отправке или расхождении SHA) и пишет метаданные события в `audit_events` (только ID страницы, ID актора, хэш и выбранные ключи — без сырого контента и комментариев).
    - При `Accept: application/json` возвращает JSON-квитанцию, при обычной отправке HTML-формы — редирект `303 See Other` на `/p/{id}` (PRG) с отображением записанной квитанции.
  - `GET /review/{id}` (с query `?snapshot=<sha256>`):
    - Заменяет SPA-зависимость для `DecisionPage`: рендерит на том же чистом Go `telegra.ph`-шаблоне сводку ожидающего командного решения (`approve`/`accept`/`return`, дифф требований, сдача, ревизия, статус закрытого запроса) и подключает минимальный встроенный vanilla JS (~45 строк) с `IndexedDB("sdd-reviewer-keys", 1)` + WebCrypto `Ed25519`, который подписывает `"sdd-harness/chat-confirmation/v1\n" + id + "\n" + snapshot` и отправляет `POST /api/v1/tasks/{id}/workflow/decision/confirm` с `X-CSRF-Token`.
  - В `internal/api/web_static.go` добавить `"/p"` и `"/review"` в `isReservedBackendPath`, чтобы при неизвестном пути под `/p/...` или `/review/...` отдавался чистый 404, а не fallback на SPA.

### 3. CLI (`cmd/ctx/`)

- Добавить `Page AgentPageCmd` в `AgentCmd` (`cmd/ctx/agent_cmd.go`) и реализовать `cmd/ctx/agent_page.go`:
  - `ctx agent page create [--title ...] [--subtitle ...] [--body ...] [--mode single|multi|confirm] [--option id:label[:description]...] [--task-id <uuid>] [--key <idempotency>] [--no-comment] [--input <JSON>] [--input-file <path>]`:
    - Вызывает `POST /api/v1/pages`, строит полный `page_url` из `cli.effectiveURL()` + `page_path` (аналогично `review_url` в `cmd/ctx/team_decision.go`) и печатает JSON `{id, content_sha256, status, page_url}`.
  - `ctx agent page get --id <uuid>` — вызывает `GET /api/v1/pages/{id}` и печатает JSON страницы с `page_url` и блоком `response` (если человек уже ответил).
  - `ctx agent page list [--task-id <uuid>] [--status open|answered] [--limit 20]` — вызывает `GET /api/v1/pages` и печатает JSON списка.
- Команда `ctx agent page ...` автоматически проходит через `isPureCtxAgentCommand` во всех фазах SDD без изменения `PolicyEngine` (`--input-file` позволяет передавать многострочный Markdown без нарушений однострочной политики).

## Code Map

- `internal/store/migrations/00008_action_pages.sql` — новая миграция таблицы `action_pages` и индексов.
- `internal/store/action_pages.go` — типы `ActionPage`, `ActionPageOption`, `ActionPageResponse`, `ActionPageFilter`, каноническое хэширование `ContentSHA256` и валидация опций/режимов.
- `internal/store/action_pages_memory.go` — реализация методов `ActionPage` для `MemoryStore`.
- `internal/store/action_pages_postgres.go` — реализация методов `ActionPage` для `PGStore`.
- `internal/store/interface.go` — добавление 4 методов `ActionPage` в `Repository`.
- `internal/store/memory.go` — инициализация карты `actionPages` в `NewMemoryStore`.
- `internal/api/action_pages.go` — Huma-маршруты `/api/v1/pages` и chi HTML-маршруты `GET /p/{id}`, `POST /p/{id}/respond`.
- `internal/api/review_page.go` — чистый Go HTML-маршрут `GET /review/{id}` на том же Telegra.ph-шаблоне с WebCrypto `Ed25519`.
- `internal/api/page_templates.go` — встроенные `html/template`, Telegra.ph CSS, безопасный `goldmark`-рендерер Markdown и минимальный JS входа / Ed25519.
- `internal/api/server.go` — регистрация `registerActionPageRoutes` и `registerReviewPageRoute` до `registerWebStaticRoutes`.
- `internal/api/web_static.go` — добавление `/p` и `/review` в `isReservedBackendPath`.
- `cmd/ctx/agent_cmd.go` — регистрация подкоманды `Page AgentPageCmd`.
- `cmd/ctx/agent_page.go` — реализация `ctx agent page create|get|list`.
- `internal/store/action_pages_test.go` — unit-тесты модели, идемпотентности и атомарной записи ответа (`MemoryStore`).
- `internal/api/action_pages_test.go` — API/HTML/XSS/CSRF/cookie-only/RBAC/Scanner/sources тесты и тесты `GET /review/{id}` без `ui/web/dist`.
- `cmd/ctx/agent_page_test.go` — интеграционные тесты CLI `ctx agent page create|get|list` с `httptest.NewServer`.

## Spec Change Log

- **2026-12-07 (Review pass #1 hardening):**
  - *Триггер:* находки `blind+edge` по обходу `Scanner` через `json.Marshal`-экранирование, existence oracle до `authenticateHTTPRequest`, отсутствию `Cache-Control: no-store`/CSP, утечке нового тела на устаревшем `/review/{id}`, нормализации `Option.ID` и потерянным полям `DecisionSummary` (`questions`/`sources`/`editorial`/`coverage`).
  - *Исправлено:* декодированные поля сканируются напрямую без JSON-экранирования; `/p/{id}` и `/review/{id}` выполняют аутентификацию до запросов в БД; `renderHTML` выставляет `Cache-Control: no-store`, строгий CSP (`img-src 'none'`, `frame-ancestors 'none'`) и `X-Frame-Options: DENY`; `ActionPage.Normalize()` триммит опции и включает `TaskID` в `ContentSHA256`; `CreateActionPage` проверяет идемпотентность до проверки `sources` и пишет аудит только на создание; `/review/{id}` проверяет `wf.Events` до `decisionBody`, не раскрывает тело при расхождении SHA и рендерит все поля `DecisionSummary`.
  - *Избегаемое плохое состояние:* пропуск секретов в кавычках/переносах, утечка существования UUID без сессии, кеширование CSRF-токенов, регрессия полей ревью относительно `DecisionSummary.tsx`.
  - *KEEP:* чистый Go рендер без SPA/Node, cookie+CSRF защита на `POST /p/{id}/respond`, совместимость с `IndexedDB("sdd-reviewer-keys", 1)` + WebCrypto `Ed25519`, fail-closed `Scanner`.

## Review Triage Log

- **2026-12-07 (Pass #1 — Blind Hunter + Edge Case Hunter):**
  - `intent_gap`: 0
  - `bad_spec`: 0 (уточнения отражены в инженерном `Spec Change Log`, контракт `proposal.md`/`specs/*/spec.md` не менялся)
  - `patch`: 10 (5 high, 5 medium) — все исправлены и покрыты тестами (`addressed_findings`: scanner-json-escape, unauth-uuid-oracle, whitespace-option-id, review-closed-receipt-and-summary-parity, cache-control-and-csp, idempotency-taskid-and-replay, retracted-source-metadata, respond-error-contract-and-confirm-desc, cli-option-colons-and-baseurl-path, expanded-tests)
  - `defer`: 1 (low: интеграционный прогон `PGStore` для `00008_action_pages.sql` требует живой `TEST_POSTGRES_DSN` в CI/локальном PG; синтаксис и паритет проверены вручную, юнит-тесты проходят на `MemoryStore`)
  - `reject`: 0

## Verification Strategy

- **Unit & Store (`go test -race ./internal/store/...`):** идемпотентность `CreateActionPage`, `ErrConflict` на другой `content_sha256`, атомарный `RecordActionPageResponse`, валидация режимов `single`/`multi`/`confirm`.
- **API & Security & Pure-Go HTML (`go test -race ./internal/api/...`):**
  - fail-closed `Scanner` на секреты/PII при создании страницы и в комментарии ответа;
  - проверка `sources` по `material_id` + `blob_sha256` (`404`/`409`);
  - безопасный рендер Markdown (экранирование `<script>` / сырого HTML);
  - форма входа при отсутствии `sdd_session` cookie (без `localStorage`);
  - `POST /p/{id}/respond`: `403` для Bearer-only агента, `403` без CSRF, `403` для `viewer`, `409` при неверном `page_sha256` или повторной отправке, успешная запись + квитанция при cookie + CSRF;
  - `GET /review/{id}?snapshot=<sha>` работает с `deps.WebUI.DistDir == ""` (без SPA), отображает ожидающее решение/закрытый статус и включает WebCrypto Ed25519 клиент с `sdd-reviewer-keys`.
- **CLI & Harness Policy (`go test -race ./cmd/ctx/... ./internal/harness/...`):** `ctx agent page create` (флаги + `--input-file`), `get`, `list`, генерация `page_url`, прохождение `isPureCtxAgentCommand` в `phase=spec`/`implement`/`review`.
- **PostgreSQL & Полный прогон:** `ctx agent spec validate --dir .worktrees/feat-action-pages --change action-pages`, `go vet ./...`, `go test -race ./...`, `make check`.
