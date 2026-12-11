# Capability: team-hub-and-auth

Центральный командный хаб CTX (`cmd/ctx-serve`) объединяет Huma v2 REST API, серверный Web UI на чистом Go, Streamable HTTP MCP, фоновые воркеры River и раздачу клиентских бинарников поверх единого хранилища PostgreSQL 17. Спецификация фиксирует инварианты аутентификации, ролевой модели RBAC, жизненного цикла акторов, fail-closed ACL и контейнерной изоляции OpenViking.

## Requirements

### Requirement: Единый серверный бинарник `cmd/ctx-serve`, Huma v2 OpenAPI и типизированный `hubclient`
Серверный бинарник `cmd/ctx-serve` SHALL объединять в одном процессе Huma v2 REST API (`humachi` + `huma/v2/sse` с OpenAPI 3.1), чистые Go SSR-страницы, Streamable HTTP MCP (`/mcp`), фоновые воркеры River и маршруты дистрибуции клиентского бинарника (`/api/v1/version`, `/install.sh`, `/downloads/{file}`). Загрузка из `/downloads/{file}` MUST ограничиваться строгим allowlist имен артефактов (`checksums.txt`, `ctx-<os>-<arch>`, `ctx-serve-<os>-<arch>`) без path traversal, а скрипт `/install.sh` MUST выполнять fail-closed проверку `SHA-256` перед установкой. Флаг `cmd/ctx-serve --dump-openapi` SHALL детерминированно экспортировать OpenAPI 3.0.3 без подключения к БД или OpenViking для генерации leaf-клиента `internal/hubclient` (`oapi-codegen/v2`) с Bearer-аутентификацией, политикой `http.ErrUseLastResponse`, отсутствием секретов в ошибках и сырой отправкой `audit.v1`.

#### Scenario: Детерминированный экспорт OpenAPI и вызов через `hubclient`
- **GIVEN** в окружении не заданы `DATABASE_URL` и `OPENVIKING_URL`, а `internal/hubclient` сгенерирован из `api/openapi.json`
- **WHEN** выполняется `cmd/ctx-serve --dump-openapi`, а клиент `hubclient.New` вызывает `GetMeWithResponse` и `PostAuditV1BatchRaw` с Bearer-токеном против тестового сервера
- **THEN** `--dump-openapi` завершается с кодом `0` и валидным JSON `"openapi": "3.0.3"`, а `hubclient` передает `Authorization: Bearer <token>`, не следует редиректам и не включает сырой токен в текст ошибок

#### Scenario: Безопасная раздача установщика `/install.sh` и бинарников `/downloads/{file}`
- **GIVEN** `cmd/ctx-serve` запущен с `CTX_DOWNLOADS_DIR`, содержащим `checksums.txt` и `ctx-linux-amd64`
- **WHEN** клиент запрашивает `GET /install.sh`, `GET /downloads/ctx-linux-amd64` и `GET /downloads/../secret.txt`
- **THEN** `/install.sh` возвращает shell-скрипт с проверкой `sha256sum`/`shasum`, `/downloads/ctx-linux-amd64` отдает бинарник со статусом `200 OK`, а запрос с недопустимым именем файла отклоняется со статусом `400 Bad Request`

### Requirement: Хранилище PostgreSQL 17, пул `pgxpool`, миграции Goose, `sqlc`, `LISTEN/NOTIFY` и гибридный поиск
`cmd/ctx-serve` SHALL подключаться к PostgreSQL 17 через `pgxpool.NewWithConfig` с конфигурируемыми лимитами `DB_MAX_CONNS` (по умолчанию `32`), `DB_MIN_CONNS` (по умолчанию `4`, ограничивается `<= MaxConns`), `MaxConnIdleTime=5m` и `HealthCheckPeriod=30s`, никогда не логируя сырой `DATABASE_URL`. При старте `store.RunMigrations` MUST применять SQL-миграции Goose с `goose.WithAllowMissing()` (поддерживая параллельные timestamp-миграции поверх `00001`--`00013`) и миграции River, а доступ к таблицам SHALL использовать типизированные запросы `sqlc` (`internal/store/dbgen`). Постоянный SSE-поток `recovery.v1` (`/api/v1/events`) SHALL использовать `LISTEN/NOTIFY` по каналу `sdd_events` с воспроизведением пропущенных событий по `Last-Event-ID`, а поиск по активным материалам зон `confirmed` и `team` SHALL сочетать PostgreSQL Russian FTS (`plainto_tsquery('russian', ...)`) и `pg_trgm` для точных идентификаторов, исключая материалы со статусами `revoked` и `private`.

#### Scenario: Конфигурация пула, несмежные миграции и гибридный поиск с Russian FTS и `pg_trgm`
- **GIVEN** база PostgreSQL 17 с примененными миграциями `00001`--`00013` и новой timestamp-миграцией, содержащая активные материалы с `RISKINT-168` и русскоязычным текстом, а также отозванный материал `revoked` с тем же ID
- **WHEN** вызываются `buildPoolConfig` (`minConns > maxConns`), `store.RunMigrations` и `GET /api/v1/search?q=RISKINT-168`
- **THEN** `buildPoolConfig` клампит `MinConns <= MaxConns`, `RunMigrations` успешно применяет timestamp-миграцию без ошибки `missing migration`, а поиск возвращает активные материалы с приоритетом точного совпадения ID и исключает `revoked`

#### Scenario: Воспроизведение событий SSE по `Last-Event-ID` и `LISTEN/NOTIFY`
- **GIVEN** в таблице `events` сохранены события `seq 1..12` текущей эпохи потока
- **WHEN** аутентифицированный клиент подключается к `GET /api/v1/events` с заголовками `Recovery-Version: recovery.v1`, `Last-Event-ID: 10` и актуальным `Stream-Epoch`
- **THEN** сервер воспроизводит события `11` и `12` по порядку до перехода в режим живой подписки `LISTEN sdd_events`, а при устаревшем курсоре или чужой эпохе возвращает HTTP `409 Conflict` с `replay_gap`

### Requirement: Ролевая модель RBAC, разделение Principal/Executor и fail-closed ACL до чтения БД
`control-plane` SHALL поддерживать роли акторов `admin`, `member` и `viewer`, запрещая роли `viewer` любые изменяющие запросы (`POST`, `PUT`, `PATCH`, `DELETE`) под `/api/v1/` с HTTP `403 Forbidden`, за исключением `POST /api/v1/context/pack` и `DELETE /api/v1/auth/session`. На каждом запросе к `/api/` и `/mcp` middleware MUST вычислять `ExecutorIdentity` (`human`, `agent`, `system`) отдельно от `Principal`: маршруты `/mcp` и любые Bearer-запросы с непустым `X-Agent-Kind`/`X-Agent-Session` или `X-Executor-Kind != human` MUST трактоваться fail-closed как `agent` (даже при конфликтном `X-Executor-Kind: human`), а cookie-сессии MUST всегда трактоваться как `human`. Все SSR-маршруты MUST проверять аутентификацию строго до чтения данных из БД, все списочные выборки с `EnforceACL=true` MUST применять фильтрацию аудитории (`team`/`restricted`) на уровне SQL до `LIMIT` (отклоняя `restricted` при пустом `ViewerActorID`), а любые клиентские заголовки `X-OpenViking-*` MUST удаляться на входе и заменяться серверной идентичностью проверенного актора.

#### Scenario: Блокировка `viewer` и агентского исполнителя на административных мутациях
- **GIVEN** активные акторы с ролью `viewer` и ролью `admin`, а также запрос с токеном `admin` и конфликтными заголовками `X-Executor-Kind: human` и `X-Agent-Kind: codex`
- **WHEN** `viewer` отправляет `POST /api/v1/tasks`, а агент с токеном `admin` вызывает `POST /api/v1/actors` или `POST /api/v1/specs/{slug}/approve`
- **THEN** оба запроса отклоняются с HTTP `403 Forbidden` без изменения состояния БД

#### Scenario: Fail-closed ACL до чтения БД и защита от спуфинга `X-OpenViking-*`
- **GIVEN** неавторизованный клиент, активный `member` `dev-1` с поддельным заголовком `X-OpenViking-Role: admin` и более 200 новых `restricted`-событий другого актора в `audit_events`
- **WHEN** неавторизованный клиент открывает `/team` или `/pages/{id}`, `dev-1` вызывает `GET /api/v1/audit?limit=10` и поиск в OpenViking, а также выполняется `ListAuditEvents` с `EnforceACL=true` и пустым `ViewerActorID`
- **THEN** SSR-маршруты возвращают форму входа без чтения таблиц, `GET /api/v1/audit` фильтрует чужие `restricted`-записи до `LIMIT`, пустой `ViewerActorID` скрывает все `restricted`-записи, а в OpenViking передаются только серверные `X-OpenViking-User: dev-1` и `X-OpenViking-Role: user`

### Requirement: Браузерные HttpOnly cookie-сессии с защитой от CSRF и Bearer API-аутентификация
`control-plane` SHALL поддерживать два режима аутентификации: заголовки `Authorization: Bearer <token>` / `X-Workspace-Token` для CLI, демона и MCP (с проверкой по `SHA-256` хешу токена активного актора) и серверные браузерные сессии `web_sessions` для Web UI. Эндпоинт `POST /api/v1/auth/session` SHALL принимать токен активного актора только от человеческого исполнителя (`403 Forbidden` для агентов), сохранять в `web_sessions` исключительно `SHA-256` хеш сессионного токена и устанавливать cookie `sdd_session` с флагами `HttpOnly`, `SameSite=Lax`, `Path=/` (и `Secure` при HTTPS или `WEB_SECURE_COOKIES=true`), возвращая `{actor, csrf_token, expires_at}`. Любой изменяющий запрос, аутентифицированный через cookie `sdd_session` (кроме `POST /api/v1/auth/session`), MUST проверять `X-CSRF-Token` (или поле формы `csrf_token`/`_csrf`) константным по времени сравнением и возвращать `403 Forbidden` при ошибке, а `DELETE /api/v1/auth/session` MUST удалять сессию из БД и сбрасывать cookie (`Max-Age=-1`).

#### Scenario: Обмен токена на cookie-сессию, проверка CSRF и отзыв при выходе
- **GIVEN** активный актор `dev-1` с валидным Bearer-токеном
- **WHEN** браузер выполняет `POST /api/v1/auth/session`, затем отправляет `POST /api/v1/tasks` по cookie без `X-CSRF-Token`, затем вызывает `DELETE /api/v1/auth/session` с валидным `X-CSRF-Token` и повторяет `GET /api/v1/me` со старой cookie
- **THEN** вход возвращает `200 OK` с `Set-Cookie: sdd_session=...; HttpOnly; SameSite=Lax`, мутация без CSRF отклоняется с `403 Forbidden`, а после выхода сессия удаляется и повторный `GET /api/v1/me` возвращает `401 Unauthorized`

#### Scenario: Агент не может создать человеческую браузерную сессию
- **GIVEN** валидный Bearer-токен активного актора и заголовок `X-Agent-Kind: agy`
- **WHEN** выполняется `POST /api/v1/auth/session`
- **THEN** сервер отклоняет запрос со статусом `403 Forbidden` и не создает запись в `web_sessions`

### Requirement: Жизненный цикл акторов, одноразовые онбординг-токены и защита последнего администратора
Стартовая инициализация `BOOTSTRAP_ACTORS` (`UpsertActor`) MUST вставлять только отсутствующих акторов (`ON CONFLICT (id) DO NOTHING`) и MUST NOT перезаписывать рантаймовые `name`, `role`, `active` или `token_hash`. Административные маршруты управления акторами (`POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `/{id}/activate`, `/{id}/rotate-token` и HTML-формы `/team/actors/*`) MUST быть доступны только человеку с ролью `admin`, отдаваться с `Cache-Control: no-store` и генерировать токены через `crypto/rand` (256 бит энтропии) с хранением только `SHA-256` хеша. Plaintext-токен (и однострочная команда онбординга на `/team` с `hx-history="false"`) MUST показываться ровно один раз в немедленном ответе создания или ротации и MUST NOT попадать в `GET /api/v1/actors`, последующий `GET /team`, логи или `audit_events`. Понижение роли или деактивация последнего активного администратора MUST отклоняться с `409 Conflict` (`ErrLastActiveAdmin`) с сериализацией конкурентных транзакций (`pg_advisory_xact_lock` + `FOR UPDATE`), а деактивация или ротация токена MUST атомарно удалять все `web_sessions` актора и немедленно разрывать его активные SSE-потоки (`DisconnectActor`).

#### Scenario: Одноразовый показ онбординг-токена на `/team` и отсутствие утечки хешей
- **GIVEN** человек-администратор в браузерной cookie-сессии с валидным `csrf_token`
- **WHEN** администратор создает участника через `POST /team/actors`, а затем перезагружает `GET /team` и запрашивает `GET /api/v1/actors?include_inactive=true`
- **THEN** немедленный POST-ответ содержит `Cache-Control: no-store`, `Content-Security-Policy`, `hx-history="false"` и одноразовый баннер с plaintext-токеном и командой установки, а повторный `GET /team` и `GET /api/v1/actors` не содержат ни сырого токена, ни `token_hash`

#### Scenario: Защита последнего администратора и немедленный отзыв сессий и SSE
- **GIVEN** в системе два активных администратора (`admin-1`, `admin-2`) и участник `dev-1` с активной `web_sessions` и открытым SSE-соединением `/api/v1/events`
- **WHEN** одновременно запускаются два запроса на деактивацию `admin-1` и `admin-2`, а затем администратор деактивирует или ротирует токен `dev-1`
- **THEN** ровно одна деактивация администратора проходит успешно, а вторая получает `409 Conflict` (`ErrLastActiveAdmin`), а при деактивации или ротации токена `dev-1` все его `web_sessions` удаляются в той же транзакции и открытый SSE-поток `dev-1` немедленно закрывается

### Requirement: Топология Docker Compose, сетевая изоляция OpenViking и health-gated публикация встроенных навыков
Контейнерная топология (`deploy/docker/docker-compose.yml`) SHALL разворачивать стек из пяти сервисов (`postgres:17`, `llm-proxy`/Bifrost, `openviking`, `control-plane`, `agent-host`) с именованными постоянными томами (`postgres_data`, `openviking_data`, `worktrees_data`). Сервис `openviking` MUST быть изолирован во внутренней сети `cp-internal` без прямого сетевого доступа и без `OPENVIKING_API_KEY` из `agent-host` (работающего в `sdd-net`), а ключи вышестоящих LLM-провайдеров MUST храниться только в `llm-proxy`, выдавая `agent-host` и `openviking` исключительно виртуальные ключи. При старте `cmd/ctx-serve` с настроенным `OPENVIKING_URL` фоновая публикация встроенных навыков MUST проверять готовность OpenViking через `ovClient.Health(ctx)` с экспоненциальным backoff (`cenkalti/backoff/v5`, до 8 попыток) строго до вызова `PublishBuiltinSkills` (`PutSkill`) и немедленно прерываться при отмене контекста shutdown, чтобы стартовая неготовность OpenViking не открывала глобальный circuit breaker.

#### Scenario: Стартовая публикация навыков ждет готовности OpenViking через `Health`
- **GIVEN** `cmd/ctx-serve` запускается с `OPENVIKING_URL`, а OpenViking возвращает ошибку на первые две проверки `Health(ctx)` и `nil` на третьей
- **WHEN** выполняется фоновая функция `publishBuiltinSkillsWithHealthGate`
- **THEN** `PublishBuiltinSkills` (`PutSkill`) не вызывается во время первых двух неудачных проверок `Health`, а после успешного `Health` вызывается ровно один раз и завершается без ошибки

#### Scenario: Сетевая и секретная изоляция `agent-host` от `openviking` и провайдерских ключей
- **GIVEN** конфигурация `deploy/docker/docker-compose.yml` для сервисов `agent-host`, `control-plane`, `openviking` и `llm-proxy`
- **WHEN** проверяются сети и переменные окружения `agent-host` и `openviking`
- **THEN** `openviking` подключен только к `cp-internal` без `sdd-net`, `agent-host` не имеет `OPENVIKING_API_KEY` и мастер-ключей LLM-провайдеров и работает с контекстом исключительно через `control-plane:8080`

### Requirement: MCP proposal submission delegates to ProposalService
The MCP `sdd_propose_note` tool handler SHALL delegate proposal validation, RBAC enforcement, fail-closed secret scanning, PII redaction, persistence, audit logging, and event publication to `internal/service.ProposalService` while preserving MCP response fields and executor context.

#### Scenario: MCP proposal submission succeeds via ProposalService
- **WHEN** an authenticated member invokes `sdd_propose_note` with a valid title, body, and optional `repo_id`
- **THEN** `ProposalService.CreateProposal` validates, redacts PII, persists the pending proposal, records an audit event, and appends a `proposal.created` event
- **AND** the MCP tool returns the proposal ID, repo ID, pending status, and SHA-256 digest

#### Scenario: MCP proposal submission rejects secrets fail-closed via ProposalService
- **WHEN** an authenticated member invokes `sdd_propose_note` with a secret in title or body, or with a nil scanner
- **THEN** `ProposalService.CreateProposal` rejects the request fail-closed and no proposal is persisted

### Requirement: Project task ensure endpoint accepts optional repo_id
`PUT /api/v1/projects/{project}/tickets/{ticket}` SHALL accept an optional `repo_id` string in its JSON request body without failing schema validation.

#### Scenario: Team task ensure request includes repo_id in body
- **WHEN** a client sends `PUT /api/v1/projects/{project}/tickets/{ticket}` with `title` and `repo_id` in the JSON body
- **THEN** the API accepts the request with HTTP 200 and returns the resolved task identity instead of HTTP 422

### Requirement: Proposal creation via HTTP API delegates to ProposalService
`POST /api/v1/proposals` SHALL delegate proposal validation, fail-closed secret scanning, PII redaction, persistence, audit logging, and event publication to `service.ProposalService.CreateProposal`, while preserving repository scoping resolution and HTTP status code contracts.

#### Scenario: Developer submits a valid proposal via HTTP
- **WHEN** an authenticated non-viewer actor sends `POST /api/v1/proposals` with valid title, body, and repository/spec/task scope
- **THEN** the handler resolves the repository scope via `resolveProposalRepoName` and delegates creation to `service.ProposalService.CreateProposal`
- **AND** returns HTTP 200 with the created `ProposalRecord`

#### Scenario: Proposal containing a secret is rejected fail-closed
- **WHEN** an actor sends `POST /api/v1/proposals` with a secret in the title or body
- **THEN** `ProposalService.CreateProposal` returns `service.ErrSecretDetected`
- **AND** the HTTP handler responds with HTTP 422 Unprocessable Entity

#### Scenario: Unauthorized actor or unavailable scanner is rejected
- **WHEN** a viewer actor sends `POST /api/v1/proposals` or the secret scanner is unavailable
- **THEN** `ProposalService.CreateProposal` returns `service.ErrForbidden` (mapped to HTTP 403) or `service.ErrScannerUnavailable` (mapped to HTTP 503)

### Requirement: Single-Connection PG LISTEN/NOTIFY Fan-Out Broker
`PGStore.SubscribeEvents(ctx)` SHALL multiplex PostgreSQL `LISTEN sdd_events` notifications through a single dedicated connection per `PGStore` instead of acquiring a `pgxpool` connection per subscriber. The broker SHALL start lazily on the first subscriber, reconnect with exponential backoff on connection failure, deliver notifications without blocking on slow subscribers, unsubscribe on context cancellation, and shut down cleanly on `PGStore.Close()`.

#### Scenario: Multiple subscribers share one fan-out broker
- **WHEN** multiple callers invoke `SubscribeEvents(ctx)` on the same `PGStore`
- **THEN** all active subscribers receive broadcast event sequence numbers through their buffered channels without acquiring additional `pgxpool` connections

#### Scenario: Slow subscriber does not block fast subscribers
- **WHEN** one subscriber's buffered channel is full and a new notification arrives
- **THEN** the broker drops the notification for the full subscriber and delivers it to other subscribers without blocking

#### Scenario: Context cancellation unsubscribes and closes channel
- **WHEN** a subscriber's context is cancelled or its cancel function is invoked
- **THEN** the subscriber is removed from the broker and its channel is closed

#### Scenario: Broker close shuts down listener and subscribers
- **WHEN** `PGStore.Close()` is called
- **THEN** the background listener stops and all active subscriber channels are closed

### Requirement: Incremental Publication Reconciliation
`ReconcileAuthoritativeProjections` SHALL operate incrementally by default, skipping owned URIs that are already `confirmed` and unchanged, while supporting an optional full sweep mode (`ReconcileOptions{FullSweep: true}`) for full convergence.

#### Scenario: Incremental reconciliation skips confirmed unchanged URIs
- **WHEN** `ReconcileAuthoritativeProjections` runs and an owned URI is already `confirmed` with matching revision
- **THEN** `PutResource` is not called for that URI and `summary.Skipped` is incremented

#### Scenario: Full sweep re-publishes confirmed URIs
- **WHEN** `ReconcileAuthoritativeProjectionsWithOptions` runs with `FullSweep: true`
- **THEN** confirmed URIs are re-published to converge delayed remote writes

### Requirement: River Worker Error Cause Preservation
`SyncSourceWorker.Work` and `ReconcilePublicationsWorker.Work` SHALL preserve the underlying error cause in the returned error chain (`errors.Is`/`errors.As`) while keeping emitted error messages sanitized.

#### Scenario: Worker preserves error cause for inspection
- **WHEN** `SyncSourceWorker.Work` or `ReconcilePublicationsWorker.Work` fails
- **THEN** the returned error wraps the underlying cause so `errors.Is` matches the root error while `Error()` does not leak raw credentials

### Requirement: Доменный сервисный слой `internal/service` для создания предложений
Пакет `internal/service` SHALL предоставлять `ProposalService`, принимающий узкие зависимости (`store.SpecProposalStore`, `store.EventStreamStore`, интерфейс записи аудита и `*security.Scanner`) без зависимости от полного `store.Repository`. Метод `ProposalService.CreateProposal` MUST обеспечивать единую доменную логику создания предложений: запрещать роль `viewer` (RBAC), выполнять fail-closed сканирование секретов и маскирование PII через `SanitizeForIngestion`, валидировать `ProposalKind` (`decision`, `note`, `spec_delta`, по умолчанию `note`), сохранять `repo_id` через `CreateProposalForRepo`, записывать `AuditEvent` (`proposal.created`) и публиковать событие `proposal_created` через `AppendEvent`. Компонент `service` SHALL быть зарегистрирован в `openspec/architecture.yaml` с разрешенным импортом из `api` и `mcp`.

#### Scenario: Создание предложения через `ProposalService` с маскированием PII, `repo_id`, аудитом и событием
- **GIVEN** `ProposalService` инициализирован с узкими интерфейсами хранилища и рабочим `security.Scanner`
- **WHEN** актор с ролью `member` вызывает `CreateProposal` с `repo_id = "org/app"`, пустым `Kind` и текстом, содержащим email-адрес
- **THEN** предложение сохраняется с `kind = "note"`, `repo_name = "org/app"` и замаскированным `[REDACTED:EMAIL]`, записывается `AuditEvent` с `HookEvent = "proposal.created"` и публикуется `contracts.EventProposalCreated`

#### Scenario: Отказ `ProposalService` для `viewer`, секретов и невалидного `ProposalKind`
- **GIVEN** `ProposalService` с `security.Scanner`
- **WHEN** `CreateProposal` вызывается актором с ролью `viewer`, или с секретом в заголовке/теле, или с неподдерживаемым `ProposalKind`
- **THEN** вызов завершается соответствующей доменной ошибкой (`ErrForbidden`, `ErrSecretDetected`, `ErrInvalidInput`) без создания записи в хранилище

### Requirement: Периодические River-воркеры watchdog и backup для многорепличного `ctx-serve`
Пакет `internal/jobs` SHALL предоставлять River-воркеры `WatchdogPeriodicWorker` и `BackupPeriodicWorker` с аргументами `WatchdogPeriodicArgs` и `BackupPeriodicArgs`, реализующими `river.JobArgs` и уникальность `UniqueOpts`, а также конструкторы `river.NewPeriodicJob` (`NewWatchdogPeriodicJob`, `NewBackupPeriodicJob`) для безопасного исполнения периодических проверок OpenViking watchdog и резервного копирования PostgreSQL при запуске более одной реплики `ctx-serve`.

#### Scenario: Регистрация и выполнение `WatchdogPeriodicWorker` и `BackupPeriodicWorker`
- **GIVEN** `WatchdogPeriodicWorker` и `BackupPeriodicWorker` сконфигурированы с функциями выполнения `Run` и зарегистрированы в `river.Workers`
- **WHEN** выполняются `Work(ctx, job)` для обоих воркеров и создаются периодические задачи через `NewWatchdogPeriodicJob` и `NewBackupPeriodicJob`
- **THEN** оба воркера вызывают свои `Run`-обработчики и возвращают ошибку при отсутствии `Run`, а аргументы задач имеют непустые `Kind()` и дедупликацию `UniqueOpts.ByPeriod > 0`

### Requirement: Isolated PostgreSQL 17 Test Harness in internal/store

Пакет `internal/store` MUST предоставлять единый тестовый хелпер `openIsolatedPostgresStore(t *testing.T) *PostgresStore` для запуска тестов хранилища против реального PostgreSQL 17 в изолированной схеме на каждый тест.

- Хелпер MUST создавать уникальную схему PostgreSQL 17 с валидным идентификатором (не более 63 байт) и настраивать `search_path=<schema>,public`.
- Хелпер MUST применять все миграции `goose` внутри изолированной схемы.
- Хелпер MUST гарантированно закрывать пул соединений и удалять созданную схему (`DROP SCHEMA IF EXISTS ... CASCADE`) в `t.Cleanup`.
- При отсутствии переменной окружения `SDD_TEST_POSTGRES_DSN` хелпер MUST пропускать тест через `t.Skip`.
- При заданном, но недоступном или невалидном `SDD_TEST_POSTGRES_DSN` хелпер MUST завершать тест с ошибкой (`t.Fatalf`) и MUST NOT откатываться на `MemoryStore`.

#### Scenario: Parallel tests run in isolated PG17 schemas without state leakage
- **GIVEN** запущенный экземпляр PostgreSQL 17 и заданная переменная `SDD_TEST_POSTGRES_DSN`
- **WHEN** два параллельных теста вызывают `openIsolatedPostgresStore(t)` и создают сущности с одинаковыми ключами
- **THEN** каждый тест получает собственную схему `test_*`, операции не конфликтуют между собой, а после завершения тестов обе схемы удаляются через `t.Cleanup`

#### Scenario: Missing SDD_TEST_POSTGRES_DSN skips PG17 store test cleanly
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` не задана (пустая строка)
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест корректно пропускается через `t.Skip` без падения и без обращения к хостовым ресурсам

#### Scenario: Unreachable SDD_TEST_POSTGRES_DSN fails closed without fallback
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` указывает на недоступный или невалидный адрес PostgreSQL
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест завершается с ошибкой (`t.Fatalf`) и не выполняет fallback на `MemoryStore`

### Requirement: Wave 1 Store Test Migration and MemoryStore Growth Guardrail

Первая волна миграции в `internal/store/` MUST перевести целевые тесты хранилища (`adrs`, `core_integrity`, `tiered_gates`, `peer_session_consult`, `events_before`, `audit_export`, `task_subscriptions`, `agent_sessions`) на `openIsolatedPostgresStore` и MUST предотвратить появление новых зависимостей на `MemoryStore` внутри `internal/store/`.

- Дублирующий файл `internal/store/adrs_memory_test.go` MUST быть удален.
- Целевые тестовые файлы Wave 1 MUST NOT вызывать `NewMemoryStore()`.
- Автоматический guardrail-тест `memory_store_guard_test.go` MUST проверять, что в `internal/store/*_test.go` не добавляются новые вызовы `NewMemoryStore(` сверх зафиксированного allowlist для Wave 2/3, и что число файлов `*_memory.go` не растет.
- Существующий публичный конструктор `NewMemoryStore()` MUST оставаться работоспособным для внешних пакетов (`internal/api/`, `internal/sources/`, `internal/mcp/` и др.) в рамках Wave 1.

#### Scenario: Guardrail passes for Wave 1 migrated store package
- **GIVEN** целевые тесты Wave 1 переведены на `openIsolatedPostgresStore`, а `adrs_memory_test.go` удален
- **WHEN** выполняется `go test -race ./internal/store -run TestMemoryStoreGuardrail`
- **THEN** тест проходит успешно, подтверждая отсутствие новых вызовов `NewMemoryStore(` и новых `*_memory.go` файлов

#### Scenario: Guardrail rejects unauthorized NewMemoryStore usage in internal/store tests
- **GIVEN** в `internal/store/` добавлен новый тестовый файл или возвращен вызов `NewMemoryStore(` в мигрированный файл Wave 1
- **WHEN** выполняется `TestMemoryStoreGuardrail` (или внутренняя функция проверки allowlist на тестовом каталоге `t.TempDir()`)
- **THEN** проверка возвращает ошибку с указанием имени файла-нарушителя

### Requirement: Configurable Base Image for Fast Local ctx-serve Build

`deploy/docker/Dockerfile.control-plane.fast` and `deploy/docker/docker-compose.fast.yml` MUST allow overriding the base Alpine image via the `ALPINE_IMAGE` build argument while defaulting to `alpine:3.21`.

#### Scenario: Default base image when ALPINE_IMAGE is unset

- **GIVEN** the host environment does not define `ALPINE_IMAGE`
- **WHEN** `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` is rendered
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL resolve to `alpine:3.21`

#### Scenario: Custom base image override via ALPINE_IMAGE

- **GIVEN** the host environment sets `ALPINE_IMAGE=alpine:latest` (or a corporate registry mirror)
- **WHEN** `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` is rendered
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL resolve to `alpine:latest` and `Dockerfile.control-plane.fast` SHALL use `FROM ${ALPINE_IMAGE}`

### Requirement: Transactional L0/L1 Tier Persistence in `material_versions`
`PGStore.UpsertMaterial` (`writeMaterial`) and `PGStore.CommitSourceVersion` MUST persist deterministic or caller-provided `abstract_l0` and `overview_l1` tier values into `material_versions` inside the same database transaction `tx` that inserts the version row, MUST check and propagate any SQL error, and MUST NOT issue an out-of-transaction `s.pool.Exec` update on the uncommitted row.

#### Scenario: `UpsertMaterial` and `CommitSourceVersion` persist L0/L1 columns atomically inside `tx`
- **GIVEN** an isolated PostgreSQL 17 database and a `PGStore` configured with a `pgxpool`
- **WHEN** `UpsertMaterial` and `CommitSourceVersion` insert new material versions with markdown content
- **THEN** the committed `material_versions` rows contain non-empty `abstract_l0` and `overview_l1` values immediately after commit
- **AND** no out-of-transaction `s.pool.Exec` call is executed while `tx` is open

### Requirement: Restored Material Reactivation and `pending_delete` Intent Superseding
When `PGStore.CommitSourceVersion` ingests a material whose `blob_sha256` matches the previously stored version (`curSHA == sha`), it MUST reset `materials.exposure = 'active'` and update `materials.viking_uri` inside `tx` so files restored via `git revert` become active again. Supersede updates on `publication_intents` in `PGStore.CommitSourceVersion`, `PGStore.TransferURIOwnership`, `MemoryStore.CommitSourceVersion`, and `MemoryStore.TransferURIOwnership` MUST transition intents in statuses `('pending', 'degraded', 'pending_delete')` to `'superseded'`.

#### Scenario: Revoked material restored with identical SHA-256 reactivates and supersedes `pending_delete`
- **GIVEN** an active material was revoked via `RevokeMaterial`, leaving `materials.exposure = 'revoked'` and a `publication_intents` row with `status = 'pending_delete'`
- **WHEN** `CommitSourceVersion` is called for the same `(source_id, external_key, viking_uri)` with the exact same content SHA-256
- **THEN** `materials.exposure` returns to `'active'` and the material appears in `ListActiveMaterials`
- **AND** the prior `'pending_delete'` intent is marked `'superseded'` while only the new `'pending'` intent remains pending

### Requirement: Multirepo-Unique Spec URIs in Recovery Snapshots
`CreateRecoverySnapshot` in `PGStore` and `MemoryStore` SHALL select `repo_name` for every `specs` row and construct the snapshot item URI as `spec://<repo_name>/<slug>` whenever `strings.TrimSpace(repo_name) != ""`, falling back to `spec://<slug>` only when `repo_name` is empty, so multiple repositories sharing a capability slug never violate `UNIQUE (snapshot_id, kind, uri)` (`23505`).

#### Scenario: Recovery snapshot succeeds with duplicate spec slugs across repositories
- **GIVEN** PostgreSQL 17 contains specs `(repo-a, auth)` and `(repo-b, auth)` alongside a repo-less spec `("", legacy)`
- **WHEN** an active actor invokes `CreateRecoverySnapshot` with `scope = "all"`
- **THEN** snapshot creation succeeds without PostgreSQL error `23505`
- **AND** `GetRecoveryPage` returns distinct spec items with URIs `spec://repo-a/auth`, `spec://repo-b/auth`, and `spec://legacy`

### Requirement: Atomic Agent Session Upsert and Assignee ACL Subscription in `AcceptTaskHandoff`
When `PGStore.AcceptTaskHandoff` transfers a worktree lease to `h.ToActorID` with a non-empty sanitized `SessionID`, it MUST upsert the session into `agent_sessions` inside the same transaction `tx` prior to `UPDATE agent_leases` (returning `ErrConflict` if `SessionID` is already owned by a different actor) so foreign key `fk_agent_leases_session` (`23503`) is never violated. Regardless of whether a lease is transferred, `AcceptTaskHandoff` MUST atomically add `h.ToActorID` to `task_subscriptions` (`<to_actor_id>@human`, `source = 'auto'`) so the new assignee retains ACL access to restricted task messages and action pages.

#### Scenario: Accepting a handoff with a new session transfers the lease and grants task ACL
- **GIVEN** an open task handoff with `transfer_lease = true` from `dev-1` to `dev-2` on a task with restricted mail, and a brand-new `session_id` not yet present in `agent_sessions`
- **WHEN** `dev-2` invokes `AcceptTaskHandoff` with that new `session_id`
- **THEN** `agent_sessions` is upserted and `agent_leases` is transferred to `dev-2` without FK error `23503`
- **AND** `dev-2` is subscribed in `task_subscriptions` and can read restricted task messages for that task

#### Scenario: Accepting a handoff with a session owned by another actor fails with conflict
- **GIVEN** `agent_sessions` already contains `session_id = "sess-other"` owned by `dev-1`
- **WHEN** `dev-2` invokes `AcceptTaskHandoff` with `transfer_lease = true` and `session_id = "sess-other"`
- **THEN** `AcceptTaskHandoff` returns `ErrConflict` and rolls back the handoff acceptance and task reassignment

### Requirement: Actor Identity Enforcement in `PGStore.InsertAuditV1Batch`
`PGStore.InsertAuditV1Batch` MUST verify that every event item in the batch has `ev.ActorID == actorID` (matching the authenticated actor bound to `producerID`). If any event carries a different `ActorID`, `PGStore.InsertAuditV1Batch` MUST reject the entire batch with `ErrProducerForbidden` and roll back the transaction without persisting any event from that batch.

#### Scenario: Audit batch with spoofed `ev.ActorID` is rejected atomically
- **GIVEN** active producer `prod-1` bound to member actor `dev-1` in PostgreSQL 17
- **WHEN** `PGStore.InsertAuditV1Batch` is called for `(prod-1, dev-1)` with one valid event (`ActorID = "dev-1"`) and one spoofed event (`ActorID = "admin-1"`)
- **THEN** the call returns `ErrProducerForbidden`
- **AND** neither event is persisted in `audit_events`

### Requirement: Pool Self-Deadlock Avoidance in `PGStore` Transactions
`PGStore.CommitSourceVersion` (on `transition_key` deduplication), `PGStore.AcquireOrHeartbeatAgentLease` (on lease conflict/forbidden fallback), and `PGStore.ReleaseAgentLease` (on not-found/forbidden fallback) MUST close, commit, or roll back the open transaction `tx` before issuing follow-up queries against `s.pool` (or execute those reads through `tx`), so operations cannot self-deadlock on a saturated or single-connection pool (`MaxConns=1`).

#### Scenario: Conflict, release, and dedup paths complete without deadlock on `MaxConns=1`
- **GIVEN** a `PGStore` backed by a `pgxpool` configured with `MaxConns = 1`
- **WHEN** callers execute a deduplicated `CommitSourceVersion`, a conflicting `AcquireOrHeartbeatAgentLease`, and an unauthorized `ReleaseAgentLease` with a bounded context timeout
- **THEN** each call returns its expected result or domain error (`Deduplicated = true`, `ErrLeaseConflict`, `ErrLeaseForbidden`) without blocking or timing out

### Requirement: Concurrency-Safe Goose Migrations and Graceful `PGStore` Shutdown
`store.RunMigrations` MUST apply embedded SQL migrations without mutating unsynchronized package-global Goose state (using an instance-scoped `goose.NewProvider` with `WithAllowOutofOrder(true)` and `WithDisableGlobalRegistry(true)` or equivalent synchronization), remaining data-race-free when invoked concurrently across isolated schemas under `go test -race`. `cmd/ctx-serve` MUST register `defer pgStore.Close()` immediately after `store.NewPGStore(pool)` so the `LISTEN/NOTIFY` fan-out broker stops cleanly before `pool.Close()`.

#### Scenario: Concurrent `RunMigrations` runs race-free across isolated PostgreSQL schemas
- **GIVEN** two isolated PostgreSQL 17 schemas opened concurrently under `go test -race`
- **WHEN** both goroutines invoke `store.RunMigrations` in parallel
- **THEN** both migration runs succeed without errors and the Go race detector reports zero data races

### Requirement: Поддержка Windows `.exe` артефактов в `GET /downloads/{file}`

Регулярное выражение allowlist `validDownloadFilePattern` в `cmd/ctx-serve/downloads.go` MUST допускать клиентские и серверные бинарники Windows: `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe` наряду с существующими `checksums.txt`, `ctx-(darwin|linux)-(amd64|arm64)` и `ctx-serve-(linux|darwin)-(amd64|arm64)`, продолжая отклонять path traversal и неразрешенные имена со статусом HTTP `400 Bad Request`.

#### Scenario: Скачивание разрешенных Windows .exe бинарников через /downloads/{file}
- **GIVEN** `CTX_DOWNLOADS_DIR` содержит файлы `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe` и `ctx-serve-windows-amd64.exe`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-amd64.exe`, `GET /downloads/ctx-windows-arm64.exe` и `GET /downloads/ctx-serve-windows-amd64.exe`
- **THEN** сервер возвращает HTTP `200 OK` с `Content-Type: application/octet-stream` и заголовком `Content-Disposition: attachment`

#### Scenario: Неразрешенное имя Windows-артефакта отклоняется с HTTP 400
- **GIVEN** настроенный маршрут `/downloads/{file}`
- **WHEN** клиент запрашивает `GET /downloads/ctx-windows-386.exe` или `GET /downloads/ctx-serve-windows-arm64.exe`
- **THEN** сервер отвечает HTTP `400 Bad Request`

### Requirement: Запрет автоутверждения спецификаций в `POST /api/v1/repos/register`

Обработчик `POST /api/v1/repos/register` (`internal/api/repos_api.go`) MUST NOT автоматически вызывать `deps.Repo.ApproveSpecForRepo` при синхронизации массива `in.Body.Specs`. Спецификации MUST сохраняться через `UpsertSpecForRepo` без обхода процедуры утверждения спецификаций человеком-`admin` по SHA-256.

#### Scenario: Синхронизация спецификации через /api/v1/repos/register сохраняет статус draft без автоутверждения
- **GIVEN** аутентифицированный участник с ролью `member` (или агент)
- **WHEN** он вызывает `POST /api/v1/repos/register` с новой спецификацией в `specs[]`
- **THEN** спецификация сохраняется в хранилище со статусом `draft` (`ApprovedSHA256 == ""`) и не переводится автоматически в `approved`

### Requirement: Строгий RBAC и проверка человека-исполнителя в `POST /api/v1/adrs/{id}/approve`

Обработчик `POST /api/v1/adrs/{id}/approve` (`internal/api/routes_adrs.go`) MUST вызывать `requireHumanExecutor(ctx)` и проверять, что аутентифицированный актор имеет роль `contracts.RoleAdmin`, отклоняя с HTTP `403 Forbidden` любые запросы от `member`, `viewer` или `agent`-исполнителя (включая агента с токеном `admin`).

#### Scenario: Агент с токеном admin и обычный участник не могут утвердить ADR
- **GIVEN** существующий ADR в статусе `proposed`
- **WHEN** запрос `POST /api/v1/adrs/{id}/approve` отправляется от участника `member`, а затем от `agent`-исполнителя (`X-Agent-Kind: codex`) с Bearer-токеном `admin`
- **THEN** оба запроса отклоняются со статусом HTTP `403 Forbidden`, а ADR остается неутвержденным

#### Scenario: Человек с ролью admin успешно утверждает ADR
- **GIVEN** существующий ADR в статусе `proposed` и активный человек-`admin`
- **WHEN** человек-`admin` отправляет `POST /api/v1/adrs/{id}/approve`
- **THEN** сервер возвращает HTTP `200 OK` с утвержденным `ApprovedSHA256 == CurrentSHA256`

### Requirement: Изоляция скоупа репозитория и проекта в `approveProposalCore`

Функция `approveProposalCore` (`internal/api/decision_actions.go`) MUST сохранять и пробрасывать `repo_name`, `repo_id` и `project_id` из утверждаемого `ProposalRecord`:
- Формировать скоупированный OpenViking URI (`viking://resources/projects/<project_id>/repos/<repo_id>/decisions/...`, `viking://resources/projects/<project_id>/platform/decisions/...` или `viking://resources/repos/<repo_id>/decisions/...` при наличии `project_id`/`repo_name`, сохраняя `viking://resources/team/decisions/...` только при отсутствии обоих) и валидировать его через `openviking.ValidateResourceURI`.
- Записывать `repo_name`, `repo_id` и `project_id` в `Provenance` публикуемого материала и в `Payload` событий `CommitSourceVersion` и `EventProposalApproved`.
- При автоматическом создании задачи для предложений видов `spec_delta` и `decision` и непустом `repo_name` MUST привязывать созданную задачу к репозиторию через `deps.Repo.SetTaskRepositories(ctx, createdTask.ID, []store.TaskRepositoryLink{{TaskID: createdTask.ID, RepoID: repoName, Role: "primary"}})`.

#### Scenario: Утверждение скоупированного предложения изолирует URI, provenance, события и автосозданную задачу
- **GIVEN** предложение вида `decision` в статусе `pending` с `ProjectID = "payments"` и `RepoName = "acme/billing-api"`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется по скоупированному URI под `viking://resources/projects/payments/repos/acme/billing-api/decisions/`, `Provenance` и `Payload` событий содержат `project_id`, `repo_id` и `repo_name`, а автосозданная задача связана с `"acme/billing-api"` через `SetTaskRepositories`

#### Scenario: Утверждение глобального предложения без project_id и repo_name сохраняет обратную совместимость
- **GIVEN** предложение вида `note` без `ProjectID` и `RepoName`
- **WHEN** человек-`admin` утверждает предложение через `approveProposalCore`
- **THEN** ресурс публикуется под `viking://resources/team/decisions/` без ошибок и с корректным `Provenance`

### Requirement: Защита от OOM DoS в блокировках Action Pages и кэше прочтения UI-уведомлений

Функция `lockActionPageRespond` (`internal/api/action_pages.go`) MUST использовать фиксированный массив striped mutexes `[256]sync.Mutex`, индексируемый хэшем от `pageID`, вместо неограниченной `sync.Map`, гарантируя константное потребление памяти O(1) при произвольном числе уникальных `pageID`.
Структура `uiNotificationReadStore` (`internal/api/ui_notifications.go`) MUST ограничивать потребление памяти через TTL устаревания отметок прочтения, максимальное число отметок на одного актора и максимальное число акторов с детерминированной эвикцией просроченных и самых старых записей.

#### Scenario: Striped locks сериализуют ответы на один pageID без роста памяти на уникальных UUID
- **GIVEN** `lockActionPageRespond` реализован поверх `[256]sync.Mutex`
- **WHEN** обработчик вызывается для 10 000 уникальных `pageID` и одновременно два потока вызывают `lockActionPageRespond` для одного и того же `pageID`
- **THEN** дополнительная куча под карту мьютексов не растет, а одновременные операции для одного `pageID` строго сериализуются

#### Scenario: uiNotificationReadStore вытесняет просроченные и лишние записи по TTL и лимитам
- **GIVEN** `uiNotificationReadStore` с настроенными `TTL`, лимитом записей на актора и лимитом акторов
- **WHEN** актор помечает прочитанными больше элементов, чем позволяет лимит на актора, превышается лимит акторов или истекает `TTL`
- **THEN** число акторов и элементов на актора не превышает заданных лимитов, старейшие/просроченные записи эвиктятся, а `IsRead` возвращает `false` для записей старше `TTL`
