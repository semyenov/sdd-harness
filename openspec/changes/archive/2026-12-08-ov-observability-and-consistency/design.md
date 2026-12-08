# Design: Наблюдаемость OpenViking и управление консистентностью индекса

## Architecture

Расширение строится слоями без нарушения обратной совместимости существующего контракта `openviking.Publisher`:

1. **Слой SDK-адаптера (`internal/openviking`):**
   - В `interfaces.go` вводятся два опциональных интерфейса: `Observer` и `ConsistencyManager`, а также компактные DTO (`ObserverStatus`, `TaskFilter`, `TaskSummary`, `ConsistencyReport`, `ReindexOptions`, `ReindexResult`).
   - В `client.go` (или выделенном `observer.go` внутри пакета `openviking`) методы `(*Client)` делегируют вызовы в `c.sdkFor(opCtx)`:
     - `Status(ctx)`: вызывает `GetStatus(opCtx)` и нормализует сводку (`Healthy`, `ModelsOK`, `VikingDBOK`, `QueuePending`, `QueueErrors`, санитизированный `DegradedReason`). При неизвестной структуре ответа OpenViking извлекает доступные булевы/числовые индикаторы без паники.
     - `QueueStatus`, `ModelsStatus`, `VikingDBStatus`: тонкие обертки с `readTimeout`, `circuitBreaker` и `wrapSanitizedError`.
     - `ListTasks(ctx, filter)`: вызывает `ListTasks` с ограничением `Limit` (`1..50`, по умолчанию `20`), проецирует только безопасные поля (`TaskID`, `TaskType`, `Status`, `ResourceID`, санитизированный `Error`).
     - `CheckConsistency(ctx, vikingURI)`: проверяет `validateResourceURI(vikingURI, true)` (допуская корень `viking://resources`), вызывает `sdk.CheckConsistency(opCtx, vikingURI)` с `readTimeout` и `circuitBreaker`, возвращает `ConsistencyReport` (`URI`, `Consistent`, `IssueCount`, `Summary`).
     - `Reindex(ctx, vikingURI, opts)`: проверяет `validateResourceURI(vikingURI, true)`, вызывает `sdk.Reindex(opCtx, vikingURI, ...)` с `writeTimeout` и `doWithPathBusyRetry`, возвращает `ReindexResult` (`URI`, `TaskID`, `Status`, `Queued`).
   - Compile-time assertions: `_ Observer = (*Client)(nil)` и `_ ConsistencyManager = (*Client)(nil)`.

2. **Слой HTTP API (`internal/api`):**
   - Новый файл `internal/api/openviking_ops.go`, регистрируемый из `NewHandler` в `internal/api/server.go`.
   - `GET /api/v1/openviking/status`: доступен любому аутентифицированному активному актору. Query-параметры: `include_tasks` (bool, default `false`), `task_limit` (int, `1..20`, default `10`). Если `deps.OV == nil` или не реализует `Observer`, возвращает `200 OK` с `configured=false` / `observer_supported=false` без 500-ошибок. При ошибке OpenViking возвращает `200 OK` с `healthy=false` и санитизированным `degraded_reason` (чтобы диагностика работала даже при деградации OpenViking).
   - `GET /api/v1/openviking/consistency`: доступен любому аутентифицированному активному актору. Query-параметр `uri` (default `viking://resources`). При невалидном URI возвращает `400 Bad Request`. Если OpenViking не настроен или не поддерживает `ConsistencyManager` — `503 Service Unavailable`. При ошибке OpenViking — `502 Bad Gateway` с санитизированным сообщением.
   - `POST /api/v1/openviking/reindex`: доступен только активному `admin` (`403 Forbidden` для `member`/`viewer`). Тело JSON: `uri` (default `viking://resources`), `force` (bool), `recursive` (`*bool`, default `true`), `wait` (bool, default `false`), `mode` (optional, allowlist: `""`, `"full"`, `"incremental"`, `"vector"`). Выполняется с `openviking.WithSystemPublisher(ctx)` и фиксирует событие аудита `openviking.reindex` (`audience="team"`, `uri`, `actor_id`, `task_id`, `status`) без секретов.

3. **Слой клиента и CLI (`internal/ctxclient`, `cmd/ctx`):**
   - В `internal/ctxclient/openviking_ops.go` (или `client.go`) добавляются методы `OpenVikingStatus`, `OpenVikingConsistency`, `OpenVikingReindex`.
   - В `internal/ctxclient/doctor.go`: после успешных проверок `control_plane` (`openviking=true`) и `auth` добавляется проверка `openviking_observer`:
     - `OK`, если `healthy=true`, `models_ok != false`, `vikingdb_ok != false`, `queue_errors == 0`;
     - `WARN` с понятным `Hint` (проверить Ollama / очередь / `ctx ov consistency`), если `healthy=false`, `models_ok == false`, `vikingdb_ok == false` или `queue_errors > 0`;
     - при `HTTP 404` (старый `control-plane`) проверка не ломает `ctx doctor` (пропускается или помечается мягким `OK`/compat).
   - В `cmd/ctx/ov_cmd.go`:
     - Под `AgentCmd` (`ctx agent ov ...`): только read-only `status [--tasks] [--json]` и `consistency [--uri ...] [--json]`.
     - Под корневым `CLI` (`ctx ov ...`): `status`, `consistency` и операторский `reindex [--uri ...] [--force] [--no-recursive] [--wait] [--json]`.

## Code Map

- `internal/openviking/interfaces.go` — новые опциональные интерфейсы `Observer`, `ConsistencyManager` и DTO.
- `internal/openviking/observer.go` — реализация `Status`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`, `CheckConsistency`, `Reindex` и нормализация ответов SDK.
- `internal/openviking/observer_test.go` — unit-тесты на httptest-сервере (валидация URI, `path_busy` retry, circuit breaker, санитизация ошибок, парсинг ответов наблюдателя).
- `internal/api/openviking_ops.go` — Huma v2 обработчики `GET /api/v1/openviking/status`, `GET /api/v1/openviking/consistency`, `POST /api/v1/openviking/reindex`.
- `internal/api/server.go` — регистрация маршрутов `registerOpenVikingOpsRoutes`.
- `internal/api/openviking_ops_test.go` — тесты RBAC (`admin`/`member`/`viewer`), валидации URI, деградации OpenViking и записи аудита.
- `internal/ctxclient/openviking_ops.go` — HTTP-клиент для новых эндпоинтов.
- `internal/ctxclient/doctor.go` — добавление проверки `openviking_observer` в `RunDoctor`.
- `internal/ctxclient/auth_doctor_test.go` — тесты `doctor` на здоровый/деградированный наблюдатель и `404` fallback.
- `cmd/ctx/ov_cmd.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go` — CLI-команды `ctx agent ov status|consistency` и `ctx ov status|consistency|reindex`.
- `cmd/ctx/ov_cmd_test.go` — unit-тесты новых CLI-команд.
- `go.mod` — `go mod tidy` (перенос `github.com/volcengine/OpenViking/sdk/go` в прямые зависимости).

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
- **2026-12-08 (итерация 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=9` (high: 4, medium: 4, low: 1), `defer=1` (2 предсуществующих UI-теста `internal/api` на `main`: `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor` и `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup`), `reject=0`.
  - `addressed_findings`:
    1. `doctor.go`: запуск `checkOpenVikingObserver` при `cpCheck.Status != DoctorStatusFail` (включая `openviking_ok=false` WARN) и нормализация не-404 `*APIError` до `HTTP %d`.
    2. `observer.go`: строгий `sanitizeSafeCode` (без утечки Bearer/секретов/промптов) и `sanitizeResourceDisplay` (до 256 рун без обрезки `viking://resources/...` URI).
    3. `observer.go`: точный разбор `vlm`+`embedding`, без ложного вывода `ModelsOK`/`VikingDBOK` из верхнего `status`, согласованный `Healthy=false` при `QueueErrors>0` и непустой `DegradedReason`, корректный `extractFirstPresentInt` (включая `0`) и суммирование `missing_count + orphan_count`.
    4. `observer.go`: circuit breaker в `Reindex`, таймаут `max(writeTimeout, waitTimeout)` при `Wait: true`, защита от `(nil, nil)` при `c.sdk == nil`, запрет `%` в `validateConsistencyURI`.
    5. `openviking_ops.go`: запрет `X-SDD-Executor-Kind: agent` на `POST /api/v1/openviking/reindex` (`403 Forbidden`), nil-проверки ответов, отражение ошибки `ListTasks` как `tasks_unavailable`.
    6. Регрессионные unit-тесты на все исправленные случаи.

## Verification Strategy

- Unit-тесты Go с `-race`:
  - `go test -race ./internal/openviking/...` — покрытие всех методов `Observer` и `ConsistencyManager`, URI-валидации, retry `409 path_busy`, circuit breaker и санитизации ошибок.
  - `go test -race ./internal/api/...` — покрытие всех 3 новых эндпоинтов, RBAC (`403` для не-`admin` на `reindex`), `400` на traversal URI, `200` деградированного статуса и аудит-события.
  - `go test -race ./internal/ctxclient/... ./cmd/ctx/...` — покрытие `ctx doctor` (`OK` / `WARN` / `404`-compat) и CLI-команд `ctx agent ov` / `ctx ov`.
- Сборка и статический анализ: `go build ./...`, `go vet ./...`, `ctx agent check --dir <wt>`.
- Валидация OpenSpec: `ctx agent spec validate --dir <wt> --change ov-observability-and-consistency`.
