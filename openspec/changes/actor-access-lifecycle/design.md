# Design: actor-access-lifecycle

## Architecture

Изменение реализует полный жизненный цикл участников (`actors`) и их токенов доступа поверх существующей схемы PostgreSQL 17 (`actors` из `00001_initial.sql`, `web_sessions` с индексом `idx_web_sessions_actor` из `00005_team_tasks_and_web_sessions.sql`) -- новая миграция БД не требуется.

### 1. Безопасный Bootstrap (`ON CONFLICT DO NOTHING`)

- В `internal/store/queries/actors.sql` запрос `UpsertActor` изменяется с `ON CONFLICT (id) DO UPDATE ...` на:
  ```sql
  -- name: UpsertActor :exec
  INSERT INTO actors (id, name, role, token_hash, active)
  VALUES ($1, $2, $3, $4, $5)
  ON CONFLICT (id) DO NOTHING;
  ```
- В `internal/store/dbgen/actors.sql.go` константа `upsertActor` синхронизируется с `actors.sql`.
- В `internal/store/memory.go` метод `MemoryStore.UpsertActor` проверяет наличие `m.actors[actor.ID]` под `m.mu.Lock()`: если актор уже существует, запись не перезаписывается и возвращается `nil`.
- `cmd/control-plane/main.go` (`seedBootstrap`) продолжает вызывать `repo.UpsertActor(ctx, ...)`, поэтому при рестарте `control-plane` новые акторы из `BOOTSTRAP_ACTORS` добавляются, а существующие акторы сохраняют актуальные `name`, `role`, `active` и `token_hash` без модификации `cmd/control-plane/main.go`.

### 2. Контракт хранилища и сериализованная защита последнего активного администратора

В `internal/store/actors.go` определяются:
- Sentinel-ошибки:
  - `ErrLastActiveAdmin = errors.New("cannot demote or deactivate the last active admin")`
  - `ErrActorAlreadyExists = errors.New("actor already exists")`
  - `ErrInvalidActor = errors.New("invalid actor parameters")`
- Валидация параметров:
  - `id`: нормализованный (trim) непустой ASCII-идентификатор по строгому allowlist `^[a-z0-9][a-z0-9._-]{0,63}$`.
  - `name`: trimmed непустая строка длиной до 120 рун.
  - `role`: строго одно из `contracts.RoleAdmin` (`admin`), `contracts.RoleMember` (`member`), `contracts.RoleViewer` (`viewer`).
  - `tokenHash`: непустой 64-символьный hex SHA-256.
- Генератор токенов `GenerateActorToken() (raw string, tokenHash string, err error)`:
  - Читает 32 криптографически случайных байта из `crypto/rand` (256 бит энтропии), кодирует в hex с префиксом `sdd_` (68 символов), вычисляет `HashToken(raw)` (`SHA-256` hex).

Методы, добавляемые в `store.Repository` (`internal/store/interface.go`) и реализуемые с полным паритетом в `internal/store/actors_postgres.go` и `internal/store/actors_memory.go`:
- `ListAllActors(ctx context.Context) ([]Actor, error)` -- возвращает всех акторов (активных и деактивированных), отсортированных по `id ASC`, с очищенным полем `TokenHash` (`""`), чтобы хеши токенов не покидали слой хранилища. Существующий `ListActors(ctx)` сохраняет семантику возврата только `active = TRUE` для обратной совместимости (выбор исполнителя задач и существующие тесты).
- `CreateActor(ctx context.Context, id, name string, role contracts.Role, tokenHash string) (*Actor, error)` -- валидирует входные данные, вставляет нового активного актора (`active = TRUE`), при конфликте `id` (или уникального `token_hash`) возвращает `ErrActorAlreadyExists`.
- `UpdateActorRole(ctx context.Context, id string, role contracts.Role) (*Actor, error)` -- валидирует `role` и изменяет роль внутри транзакции (`PGStore`) или под `m.mu.Lock()` (`MemoryStore`):
  - **PostgreSQL сериализация (защита от race condition и deadlock):** в начале транзакции захватывается транзакционная консультативная блокировка `SELECT pg_advisory_xact_lock(7324019283)`, затем блокируются строки активных администраторов (`SELECT id FROM actors WHERE role = 'admin' AND active = TRUE ORDER BY id FOR UPDATE`) и целевая строка (`SELECT id, name, role, active, created_at FROM actors WHERE id = $1 FOR UPDATE`).
  - Такой порядок гарантирует строгую сериализацию даже при одновременных запросах на понижение/деактивацию двух разных администраторов (`admin-1` и `admin-2`): первая транзакция коммитится, оставляя 1 активного администратора; вторая видит ровно 1 активного администратора и безопасно откатывается с `ErrLastActiveAdmin`.
  - Если целевой актор не найден -- `ErrNotFound`.
  - Если текущий актор имеет `role == 'admin' && active == TRUE`, а новая роль != `'admin'`, и число активных администраторов `<= 1` -- возвращается `ErrLastActiveAdmin`.
  - Иначе выполняется `UPDATE actors SET role = $2 WHERE id = $1` и коммит. Поскольку `GetWebSessionByTokenHash` читает `actors.role` через `JOIN`, новая роль вступает в силу немедленно на следующем запросе.
- `SetActorActive(ctx context.Context, id string, active bool) (*Actor, int64, error)` -- возвращает обновленного актора, число удаленных `web_sessions` и ошибку:
  - При `active == false` внутри той же сериализованной транзакции (`pg_advisory_xact_lock` + `FOR UPDATE` активных админов и целевой строки):
    - Если целевой актор не найден -- `ErrNotFound`.
    - Если `target.Role == 'admin' && target.Active` и число активных администраторов `<= 1` -- rollback и `ErrLastActiveAdmin`.
    - Выполняются `UPDATE actors SET active = FALSE WHERE id = $1` и `DELETE FROM web_sessions WHERE actor_id = $1` **атомарно в одной транзакции**.
  - При `active == true`: `UPDATE actors SET active = TRUE WHERE id = $1` (возвращает `ErrNotFound`, если актор не существует).
- `RotateActorToken(ctx context.Context, id, newTokenHash string) (*Actor, int64, error)` -- возвращает обновленного актора, число удаленных `web_sessions` и ошибку:
  - Валидирует непустой `newTokenHash`.
  - Внутри одной транзакции (`SELECT ... FROM actors WHERE id = $1 FOR UPDATE`): если актор не найден -- `ErrNotFound`; иначе атомарно выполняются `UPDATE actors SET token_hash = $2 WHERE id = $1` и `DELETE FROM web_sessions WHERE actor_id = $1`.

### 3. Немедленный отзыв SSE-потоков (`sseActorHub`)

- В `internal/api/actors_api.go` реализуется потокобезопасный `sseActorHub` (под `sync.Mutex`):
  - `Register(actorID string, parent context.Context) (context.Context, func())` -- создает дочерний `ctx, cancel := context.WithCancel(parent)`, регистрирует `cancel` под уникальным `connID` для `actorID`, возвращает `ctx` и идемпотентный `unregister()`.
  - `DisconnectActor(actorID string) int` -- атомарно извлекает и удаляет все зарегистрированные `cancel` для `actorID` и вызывает их вне мьютекса, возвращая число отключенных потоков.
- В `NewRouter` (`internal/api/server.go`) создается единый `sseHub := newSSEActorHub()` и передается в `registerRecoveryAndSSERoutes`, `registerActorLifecycleRoutes` и `registerTeamPageRoutes`.
- В `GET /api/v1/events` (`internal/api/reliability_recovery.go`):
  1. Выполняется `authenticateHTTPRequest`.
  2. Вызывается `streamCtx, unregisterStream := sseHub.Register(actor.ID, req.Context())` и `defer unregisterStream()`.
  3. **Закрытие race window (fail-closed re-check):** сразу ПОСЛЕ `sseHub.Register` выполняется повторная проверка валидности учетных данных (`authenticateHTTPRequest(streamCtx, deps.Repo, req)`). Если деактивация или ротация токена закоммитилась между шагом 1 и шагом 2, запрос немедленно завершается `401 Unauthorized` до отправки заголовков `200 text/event-stream`. Если коммит произошел позже, `sseHub.DisconnectActor(actor.ID)` гарантированно отменит `streamCtx`.
  4. `streamCtx` используется для `deps.Repo.SubscribeEvents(streamCtx)`, `sendPending()` и `case <-streamCtx.Done(): return` в цикле событий, обеспечивая немедленное закрытие соединения при вызове `DisconnectActor`.

### 4. Административный HTTP API (`internal/api/actors_api.go`)

Все маршруты регистрируются через Huma v2 с OpenAPI 3.1 и возвращают заголовок `Cache-Control: no-store`:

| Метод и путь | Доступ | Поведение и ответы |
|---|---|---|
| `GET /api/v1/actors` | Любой аутентифицированный актор (`admin`/`member`/`viewer`) | Query `include_inactive=true\|false` (по умолчанию `false` -> `ListActors`, `true` -> `ListAllActors`). `200 OK`, `{"actors":[PublicActor]}` без `token_hash`. Переносится сюда из `auth_session.go` во избежание дублирования маршрута. |
| `POST /api/v1/actors` | `admin` + `human` executor (`403` для `member`/`viewer`/агента) | Тело `{"id","name","role"}`. Генерирует токен через `GenerateActorToken()`, создает актора, пишет санитизированный аудит. `201 Created`, `{"actor":PublicActor,"token":"sdd_..."}` (plaintext-токен возвращается один раз). Дубликат -> `409 Conflict`, невалидные поля -> `422`. |
| `PATCH /api/v1/actors/{id}/role` | `admin` + `human` executor (`403` для остальных) | Тело `{"role"}`. Вызывает `UpdateActorRole`. `200 OK` `{"actor":PublicActor}`; `404` если не найден; `409 Conflict` при `ErrLastActiveAdmin`; `422` при невалидной роли. |
| `POST /api/v1/actors/{id}/deactivate` | `admin` + `human` executor (`403` для остальных) | Вызывает `SetActorActive(ctx, id, false)`, затем `sseHub.DisconnectActor(id)`. `200 OK` `{"actor":PublicActor,"sessions_revoked":N,"sse_disconnected":M}`; `404` если не найден; `409 Conflict` при `ErrLastActiveAdmin`. |
| `POST /api/v1/actors/{id}/activate` | `admin` + `human` executor (`403` для остальных) | Вызывает `SetActorActive(ctx, id, true)`. `200 OK` `{"actor":PublicActor}`; `404` если не найден. |
| `POST /api/v1/actors/{id}/rotate-token` | `admin` + `human` executor (`403` для остальных) | Генерирует новый токен, вызывает `RotateActorToken(ctx, id, newHash)`, затем `sseHub.DisconnectActor(id)`. `200 OK` `{"actor":PublicActor,"token":"sdd_...","sessions_revoked":N,"sse_disconnected":M}`; `404` если не найден. |

**Правила аудита (`audit_events`):**
- Каждая мутация (и отказ по `409`/`403` внутри доменного хелпера) фиксируется через `deps.Repo.InsertAuditEvents` с полями `ActorID` (вызывающий), `AgentKind`/`SessionID` из `auditAgentAndSession(ctx)`, `Phase: contracts.PhaseSpec`, `HookEvent` (`actor.created`, `actor.role_updated`, `actor.deactivated`, `actor.activated`, `actor.token_rotated`), `Decision` (`allow`/`deny`), `Audience: store.AudienceTeam`, `Reason` с метаданными (`target=<id>`, `role=<role>`, `sessions_revoked=<n>`, `sse_disconnected=<m>`, `outcome=<allow|conflict_last_admin|forbidden>`).
- Сырой токен и `token_hash` НИКОГДА не попадают в `audit_events`, ошибки HTTP и логи.

### 5. Чисто Go SSR-страница `/team` (`internal/api/team_page.go`, `internal/api/templates/team.html`, `internal/api/page_templates.go`)

- Навигация в `internal/api/page_templates.go`:
  - В `hubTopNavHTML` добавляется ссылка `<a href="/team"...>Команда</a>` с активным состоянием `"team"`.
  - В `page_templates.go` регистрируется `teamPageTmpl = mustParseEmbeddedTemplate("templates/team.html")`.
- Маршруты в `registerTeamPageRoutes(r, deps, sseHub)`:
  - `GET /team`: аутентификация строго ДО чтения из БД (`authenticateHTTPRequest`). Неаутентифицированным отдается `loginPageTmpl` (`200 OK`, `Cache-Control: no-store`, `Content-Security-Policy: actionPageCSP`). Аутентифицированным (`admin`/`member`/`viewer`) отображается полный список участников (`ListAllActors`) с ролью, ID, датой создания и бейджем `Активен` / `Деактивирован`.
  - Административные формы отображаются и принимаются ТОЛЬКО для `admin` с активной браузерной cookie-сессией (`res.AuthMode == "cookie" && res.Session != nil`) и валидным `csrf_token` (сравнение через `constantTimeEqual`):
    - `POST /team/actors` -- создание участника; при успехе немедленно рендерит `/team` (`200 OK`, `Cache-Control: no-store`, `actionPageCSP`) с одноразовым баннером токена (`hx-history="false"`).
    - `POST /team/actors/{id}/role` -- смена роли; при успехе `303 See Other -> /team`; при `ErrLastActiveAdmin` рендерит `/team` со статусом `409 Conflict` и баннером ошибки.
    - `POST /team/actors/{id}/deactivate` -- деактивация + отзыв `web_sessions` + `sseHub.DisconnectActor(id)`; при успехе `303 See Other -> /team`; при `ErrLastActiveAdmin` рендерит `/team` со статусом `409 Conflict` и баннером ошибки.
    - `POST /team/actors/{id}/activate` -- активация; `303 See Other -> /team`.
    - `POST /team/actors/{id}/rotate-token` -- ротация токена + отзыв `web_sessions` + `sseHub.DisconnectActor(id)`; при успехе немедленно рендерит `/team` (`200 OK`, `Cache-Control: no-store`, `actionPageCSP`) с одноразовым баннером токена (`hx-history="false"`).
- **Безопасность одноразового баннера токена:**
  - Контейнер баннера (и `<main>` при наличии одноразового токена) снабжены атрибутом `hx-history="false"`, чтобы HTMX не сохранял HTML с секретом в историю навигации.
  - Все ответы `/team` и `POST /team/...` используют `renderHTML` (`Cache-Control: no-store`, `Content-Security-Policy: actionPageCSP`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`).
  - Повторный `GET /team` (перезагрузка страницы) никогда не содержит ранее показанный plaintext-токен.
  - Формы `POST /team/actors` и `POST /team/actors/{id}/rotate-token` не используют редирект с секретом и не передают токен в query-параметрах или cookie.

## Code Map

- `internal/store/queries/actors.sql` -- перевод `UpsertActor` на `ON CONFLICT (id) DO NOTHING`.
- `internal/store/dbgen/actors.sql.go` -- синхронизация сгенерированного SQL-запроса `UpsertActor`.
- `internal/store/interface.go` -- добавление `ListAllActors`, `CreateActor`, `UpdateActorRole`, `SetActorActive`, `RotateActorToken` в `Repository`.
- `internal/store/actors.go` -- sentinel-ошибки (`ErrLastActiveAdmin`, `ErrActorAlreadyExists`, `ErrInvalidActor`), валидация `id`/`name`/`role`, `GenerateActorToken()`.
- `internal/store/actors_postgres.go` -- реализация методов жизненного цикла акторов в `PGStore` с `pg_advisory_xact_lock`, `FOR UPDATE` и транзакционным удалением `web_sessions`.
- `internal/store/actors_memory.go` -- паритетная реализация в `MemoryStore` под `m.mu.Lock()`.
- `internal/store/memory.go` -- обновление `MemoryStore.UpsertActor` для сохранения уже существующих акторов (`DO NOTHING`).
- `internal/store/actors_test.go` и `internal/store/actors_pg_test.go` -- контрактные и конкурентные тесты хранилища (`MemoryStore` и `PGStore`).
- `internal/api/sse_hub.go` -- потокобезопасный реестр активных SSE-потоков `sseActorHub` (`Register`, `DisconnectActor`, `ActiveCount`).
- `internal/api/actors_api.go` -- общие доменные операции жизненного цикла акторов, Huma v2 JSON API (`/api/v1/actors*`), санитизированный аудит.
- `internal/api/auth_session.go` -- удаление дублирующей регистрации `GET /api/v1/actors` (перенесено в `actors_api.go`).
- `internal/api/reliability_recovery.go` -- подключение `sseActorHub` к `GET /api/v1/events` с пост-регистрационной перепроверкой учетных данных.
- `internal/api/team_page.go` -- SSR-обработчики `GET /team` и `POST /team/actors...` с cookie+CSRF+admin-проверками.
- `internal/api/templates/team.html` -- HTML-шаблон страницы `/team` с одноразовым баннером токена (`hx-history="false"`).
- `internal/api/page_templates.go` -- загрузка `teamPageTmpl` и пункт меню `Команда` (`/team`) в `hubTopNavHTML`.
- `internal/api/server.go` -- создание `sseHub`, регистрация `registerActorLifecycleRoutes`, `registerTeamPageRoutes` и передача `sseHub` в `registerRecoveryAndSSERoutes`.
- `internal/api/actor_access_lifecycle_test.go` -- сквозные тесты API, RBAC, 409 last-active-admin (включая конкурентные вызовы), ротации/отзыва `web_sessions` + SSE disconnect и SSR `/team`.

## Failure Modes & Rollback

- **Конкурентная попытка удалить права у двух последних админов:** сериализуется через `pg_advisory_xact_lock` + `FOR UPDATE` (PG) / `sync.Mutex` (Memory); ровно один запрос проходит, второй получает `409 Conflict`.
- **Гонка между открытием SSE и деактивацией/ротацией:** закрывается порядком `sseHub.Register` -> повторная проверка учетных данных в БД -> отправка заголовков SSE; после коммита в БД вызывается `sseHub.DisconnectActor`.
- **Администратор ротирует собственный токен:** старый токен и текущая cookie-сессия отзываются немедленно в той же транзакции, а новый plaintext-токен отображается один раз в ответе POST; UI предупреждает о необходимости повторного входа.
- **Сбой `crypto/rand`:** операция завершается fail-closed с `500 Internal Server Error` без изменения БД.
- **Откат:** миграция схемы БД не вносится, поэтому откат сводится к откату коммита/бинарника; существующие записи `actors` и `web_sessions` полностью совместимы.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

### Review Pass 1

- **Counts:** `intent_gap=0`, `bad_spec=0`, `patch=2`, `defer=0`, `reject=0`.
- **Addressed findings:**
  1. `patch`: В `TestActorLastActiveAdminGuardAndConcurrencyAPI` скорректирована модель конкурентной гонки (каждый из двух админов одновременно пытается снять права с самого себя, чтобы победившая транзакция не отзывала аутентификацию второго вызывающего до проверки инварианта `ErrLastActiveAdmin`), подтверждено 5 последовательными прогонами `go test -race -count=5`.
  2. `patch`: В `internal/api/workflow_decision_test.go` (единственный тест в репозитории, использовавший `UpsertActor` для смены роли существующего `dev-1`) заменены 2 вызова `UpsertActor` на явный `UpdateActorRole`, так как `UpsertActor` теперь работает строго в режиме безопасного bootstrap `ON CONFLICT (id) DO NOTHING`.
  2. Вынесен `sseActorHub` в отдельный `internal/api/sse_hub.go` для чистой модульности; `owned_paths` и `Code Map` синхронизированы.
  3. Проверены инварианты безопасности: `ON CONFLICT (id) DO NOTHING` в `UpsertActor`, `pg_advisory_xact_lock` + `FOR UPDATE ORDER BY id`, атомарный `DELETE FROM web_sessions` в транзакции, пост-регистрационная проверка учетных данных в SSE `GET /api/v1/events`, `Cache-Control: no-store` на всех ответах `/api/v1/actors*` и `/team`, `actionPageCSP`, `hx-history="false"` на одноразовом баннере токена, отсутствие plaintext-токенов и `token_hash` в `audit_events` и повторном `GET /team`.
  4. Проверено отсутствие изменений в `internal/api/inbox_page.go`, `internal/api/inbox_triage_test.go` и `cmd/control-plane/main.go`.

## Verification Strategy

- `go test -race ./internal/store/...` -- проверка safe bootstrap (`ON CONFLICT DO NOTHING`), CRUD акторов, `ListAllActors`, сериализованной защиты последнего активного `admin` (включая горутинную конкурентность) и транзакционного удаления `web_sessions` (для `MemoryStore`, а при наличии `TEST_DATABASE_URL` -- для `PGStore`).
- `go test -race ./internal/api/...` -- проверка всех Huma JSON-эндпоинтов `/api/v1/actors*`, RBAC (`403` для `member`/`viewer`/агента), `Cache-Control: no-store`, аудита без секретов/хешей, одноразового показа токена, отклонения старого токена (`401`), отзыва `web_sessions`, немедленного отключения активных SSE-потоков `/api/v1/events` и SSR-страницы `/team` (CSRF, `actionPageCSP`, `hx-history="false"`, перезагрузка без повтора секрета).
- `go vet ./...` и `go test -race ./...` -- полная регрессионная проверка репозитория, включая существующие тесты `auth_session_test.go`, `wave4_cleanup_test.go`, `editorial_ui_test.go`.
- `ctx agent spec validate --dir . --change actor-access-lifecycle` -- валидация OpenSpec.
