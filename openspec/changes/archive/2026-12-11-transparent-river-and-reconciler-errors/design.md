# Design: Прозрачные ошибки в River-воркерах и реконсайлере публикаций

## Architecture

Изменение затрагивает ровно два существующих C3-компонента из `openspec/architecture.yaml`: `openviking` (`internal/openviking`) и `jobs` (`internal/jobs`). Правки в `openspec/architecture.yaml`, SQL-миграции, изменения HTTP/OpenAPI/MCP-контрактов и правки клиентского бинарника `cmd/ctx` не требуются.

Граница OpenViking AGPL-3.0 сохраняется неизменной: OpenViking работает как немодифицированный внешний контейнер, доступный из `ctx-serve` исключительно по HTTP/SDK и MCP, а любая запись в `viking://resources/` проходит через governance-слой `control-plane` (fail-closed сканирование секретов и маскирование PII перед публикацией).

### Соответствие C3-границам (`openspec/architecture.yaml`)

- Компонент `openviking` (`packages: [internal/openviking]`) является листовым (`allowed_imports` пуст): `internal/openviking/resilience.go` и `internal/openviking/client.go` используют только стандартную библиотеку и уже подключенные внешние пакеты (`gobreaker`, `backoff/v5`, `ovsdk`), без импорта `internal/security` или других внутренних пакетов.
- Компонент `jobs` (`packages: [internal/jobs]`) уже имеет `openviking` и `security` в `allowed_imports`: `internal/jobs/sync_worker.go` и `internal/jobs/publication_reconciler.go` читают структурированный `*openviking.RemoteError` и при необходимости применяют `internal/security` для дополнительной защиты от утечки PII/секретов.
- Циклические зависимости исключены; проверка `ctx agent arch check --dir .` проходит без изменений манифеста.

### Владение данными и поток ошибок

```mermaid
flowchart LR
    OV["OpenViking HTTP / Go SDK"] -->|"ovsdk.Error / net.Error / ctx.Err"| RES["internal/openviking/resilience.go<br/>RemoteError (Kind, StatusCode, Code)"]
    RES -->|"BatchPutResources / PutResource / Rm"| PUB["sources.PublishPendingIntents &<br/>publication_reconciler.go"]
    PUB -->|"sanitizePublicationError"| DB["PostgreSQL publication_intents.last_error<br/>(safe category + HTTP status)"]
    RES -->|"RunSourceSyncByName"| SW["SyncSourceWorker.Work<br/>(safe source + category + status + Unwrap)"]
    PUB -->|"ReconcileAuthoritativeProjectionsWithOptions<br/>(pendingErr logged + joined)"| RW["ReconcilePublicationsWorker.Work<br/>(safe category + status + Unwrap)"]
```

- Авторитетное состояние намерений публикации хранится в PostgreSQL (`publication_intents.status`, `publication_intents.last_error`) и обновляется через `store.Repository.MarkPublicationIntentResult`.
- Ошибки River-задач возвращаются из `Work(...) error` в `riverqueue/river`, где River сохраняет строку `err.Error()` в метаданных попытки и логирует ее через `slog`. Следовательно, `err.Error()` обязан быть одновременно информативным (категория, HTTP-статус, источник) и строго очищенным от секретов, учетных данных, сырых payload и PII.

### 1. Структурированные ошибки OpenViking (`internal/openviking/resilience.go`, `internal/openviking/client.go`)

#### Типы и сентинелы

```go
// ErrCircuitOpen возвращается при отказе запроса из-за разомкнутого circuit breaker OpenViking.
var ErrCircuitOpen = errors.New("openviking circuit open")

// ErrorKind задает закрытый набор безопасных категорий ошибок взаимодействия с OpenViking.
type ErrorKind string

const (
	ErrorKindHTTP4xx     ErrorKind = "http_4xx"
	ErrorKindHTTP5xx     ErrorKind = "http_5xx"
	ErrorKindConflict409 ErrorKind = "conflict_409"
	ErrorKindCircuitOpen ErrorKind = "circuit_open"
	ErrorKindTimeout     ErrorKind = "timeout"
	ErrorKindCanceled    ErrorKind = "canceled"
	ErrorKindTransport   ErrorKind = "transport"
)

// RemoteError инкапсулирует структурированную безопасную диагностику ошибки OpenViking
// без сырых тел ответов, заголовков авторизации, учетных данных и PII.
type RemoteError struct {
	Op         string
	URI        string
	Kind       ErrorKind
	StatusCode int
	Code       string
	Sentinel   error
	Cause      error
}
```

#### Контракт методов `RemoteError`

- `Unwrap() []error`: возвращает срез ненулевых значений из `[e.Sentinel, e.Cause]`. Это обеспечивает совместимость с `errors.Is` и `errors.As`:
  - Для `circuit_open`: `Sentinel = ErrUnavailable`, `Cause = ErrCircuitOpen` -> `errors.Is(err, ErrUnavailable) == true` и `errors.Is(err, ErrCircuitOpen) == true`.
  - Для `409` `path_busy`: `Kind = ErrorKindConflict409`, `StatusCode = 409`, `Sentinel = ErrPathBusy` (и `Cause = context.DeadlineExceeded`, если таймаут наступил во время backoff-ретрая 409) -> сохраняет существующий контракт `TestClientPathBusyRetry`.
  - Для `409` без `path_busy`: `Kind = ErrorKindConflict409`, `StatusCode = 409`.
  - Для `404`: `Kind = ErrorKindHTTP4xx`, `StatusCode = 404`, `Sentinel = ErrNotFound`.
  - Для `429`: `Kind = ErrorKindHTTP4xx`, `StatusCode = 429`, `Sentinel = ErrUnavailable` (429 сохраняет существующую классификацию `ErrUnavailable` и учет в `shouldRecordBreakerFailure`).
  - Для прочих `4xx` (`400`, `401`, `403`, `422` и т.д.): `Kind = ErrorKindHTTP4xx`, `StatusCode = apiErr.StatusCode`.
  - Для `5xx` (`>= 500`): `Kind = ErrorKindHTTP5xx`, `StatusCode = apiErr.StatusCode`, `Sentinel = ErrUnavailable`.
  - Для `context.DeadlineExceeded`: `Kind = ErrorKindTimeout`, `Sentinel = ErrUnavailable`, `Cause = context.DeadlineExceeded`.
  - Для `context.Canceled`: `Kind = ErrorKindCanceled`, `Cause = context.Canceled`.
  - Для сетевых/транспортных ошибок (`net.Error`, `connection refused`, `EOF`, TLS, DNS и прочих неклассифицированных ошибок транспорта): `Kind = ErrorKindTransport`, `Sentinel = ErrUnavailable` (при `net.Error` с `Timeout() == true` допустима классификация `ErrorKindTimeout`).
- `Error() string`:
  - `circuit_open`: `"openviking <op> <uri>: openviking unavailable (circuit open)"` (сохраняет совместимость с существующими проверками на `"circuit open"`).
  - `conflict_409` с `ErrPathBusy`: `"openviking <op> <uri>: openviking path busy (HTTP 409 <code>)"` (без лишнего пробела при пустом `Code`).
  - `http_4xx` / `http_5xx` / `conflict_409`: `"openviking <op> <uri>: <sentinel>: HTTP <status> <code>"` или `"openviking <op> <uri>: HTTP <status> <code>"`.
  - `timeout`: `"openviking <op> <uri>: openviking unavailable: context deadline exceeded"`.
  - `canceled`: `"openviking <op> <uri>: context canceled"`.
  - `transport`: `"openviking <op> <uri>: openviking unavailable (transport)"`.
- Единый конструктор `circuitOpenError(op, uri string) error` в `internal/openviking/resilience.go` используется во всех трех точках размыкания breaker: `doSDKCall`, `doSDKWriteRetry` и `Client.Relations` (`internal/openviking/client.go:513`).
- Если в `wrapSanitizedError` передан уже готовый `*RemoteError`, функция возвращает его без повторного переклассифицирования в `transport` (сохраняя `Kind`, `StatusCode`, `Code`, `Sentinel`, `Cause`).
- `sanitizeErrorToken(s string) string` ужесточается до строгого allowlist-фильтра: пропускаются только символы `[A-Za-z0-9_.-]` длиной не более 64 символов; строки с пробелами, `@`, `:`, `=`, `/`, `+` или не-ASCII отклоняются целиком (возвращается `""`), что исключает утечку адресов электронной почты, Bearer-заголовков, ключей и фрагментов текста ответа в `RemoteError.Code`.

### 2. Диагностическая санитизация и обработка `pendingErr` (`internal/jobs/publication_reconciler.go`)

#### `sanitizePublicationError(err error) string`

Функция принимает ошибку публикации или удаления (`PutResource`, `Rm`, `PublishDirectoryOverviews`, `WaitProcessed`) и возвращает детерминированную строку из закрытого набора шаблонов, без копирования произвольного `err.Error()`:

| Входная ошибка | Возвращаемая строка `sanitizePublicationError` |
| --- | --- |
| `nil` | `""` |
| `*openviking.RemoteError` с `Kind == ErrorKindCircuitOpen` или `errors.Is(err, openviking.ErrCircuitOpen)` | `"remote publication blocked (circuit_open)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindConflict409` или `errors.Is(err, openviking.ErrPathBusy)` | `"remote publication conflict (HTTP 409, conflict_409)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindHTTP4xx` и `StatusCode > 0` | `"remote publication rejected (HTTP <status>, http_4xx)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindHTTP5xx` и `StatusCode > 0` | `"remote publication failed (HTTP <status>, http_5xx)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindTimeout` или `errors.Is(err, context.DeadlineExceeded)` или `net.Error` с `Timeout()` | `"remote publication outcome unknown (timeout)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindCanceled` или `errors.Is(err, context.Canceled)` | `"remote publication canceled (canceled)"` |
| `*openviking.RemoteError` с `Kind == ErrorKindTransport` или сетевые маркеры (`connection refused`, `unreachable`, `no such host`, `eof`, `tls`) | `"remote publication unavailable (transport)"` |
| Прочие неклассифицированные ошибки | `"remote publication failed (outcome unknown)"` |

Инвариант безопасности:
- `sanitizePublicationError` никогда не подставляет сырую подстроку `err.Error()` в выходное сообщение. Единственными динамическими значениями являются проверенный числовой `StatusCode` (в диапазоне `400..599`) и статическая константа категории.
- Дополнительно, если в каком-либо будущем расширении формируется диагностическая строка с кодом, она проходит проверку на отсутствие секретов и PII (fail-closed возврат к категории без кода).

#### Устранение `_ = pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions`

В `internal/jobs/publication_reconciler.go:162-163`:
1. Заменить `_ = pendingErr` на явную обработку:
   - При `pendingErr != nil`:
     - Извлечь безопасную категорию и HTTP-статус через хелпер `classifyJobError(pendingErr)`.
     - Записать структурированный лог `slog.Warn("pending publications reconciliation failed", "error_kind", info.Kind, "http_status", info.StatusCode, "attempted", ..., "degraded", ..., "blocked", ...)` строго без сырых payload, учетных данных, заголовков и PII.
     - Добавить санитизированную ошибку с сохранением `Unwrap()` (`&sanitizedCauseError{msg: fmt.Sprintf("pending publications reconciliation failed (%s)", info.Label()), cause: pendingErr}`) в `errs`.
   - За счет попадания ошибки в `errs`:
     - `ReconcileAuthoritativeProjectionsWithOptions` возвращает ненулевую ошибку (через `errors.Join(errs...)`), даже если `owners` пуст или все подтвержденные URI актуальны.
     - Блок `if ov != nil && len(errs) == 0 && len(entries) > 0 && mutated` корректно пропускает публикацию обзоров каталогов при ошибке этапа `pending`.
2. Ошибки хранилища в `ReconcilePendingPublications` (`repo.ListPendingPublicationIntents`) и `ReconcileAuthoritativeProjectionsWithOptions` (`repo.ListURIOwnership`):
   - Оборачиваются через `newSanitizedCauseError("list pending publication intents failed", err)` и `newSanitizedCauseError("list uri ownership failed", err)` соответственно.
   - `Error()` выводит только безопасную операцию и класс сбоя (`timeout`, `canceled`, `store_error`), без раскрытия сырого `err.Error()` (который может содержать DSN, SQL-параметры или чувствительные поля), но `Unwrap()` сохраняет исходную ошибку для `errors.Is` (включая существующий тест `TestReconcilePublicationsWorkerWrapsError`).

### 3. Прозрачные санитизированные ошибки River-воркеров (`internal/jobs/sync_worker.go`)

#### Единый классификатор `jobErrorInfo` в пакете `jobs`

В `internal/jobs` вводится внутренний хелпер `classifyJobError(err error) jobErrorInfo` (поля `Kind string`, `StatusCode int`):
1. Проверка `*openviking.RemoteError` (через `errors.As`):
   - `ErrorKindCircuitOpen` -> `Kind = "openviking_circuit_open"`
   - `ErrorKindConflict409` -> `Kind = "openviking_conflict_409"`, `StatusCode = 409`
   - `ErrorKindHTTP4xx` -> `Kind = "openviking_http_4xx"`, `StatusCode = re.StatusCode`
   - `ErrorKindHTTP5xx` -> `Kind = "openviking_http_5xx"`, `StatusCode = re.StatusCode`
   - `ErrorKindTimeout` -> `Kind = "timeout"`
   - `ErrorKindCanceled` -> `Kind = "canceled"`
   - `ErrorKindTransport` -> `Kind = "transport"`
2. Проверка сентинелов OpenViking (`errors.Is`):
   - `openviking.ErrCircuitOpen` -> `openviking_circuit_open`
   - `openviking.ErrPathBusy` -> `openviking_conflict_409` (`StatusCode = 409`)
   - `openviking.ErrNotFound` -> `openviking_http_4xx` (`StatusCode = 404`)
   - `openviking.ErrUnavailable` -> `openviking_unavailable`
3. Проверка стандартных ошибок контекста и хранилища:
   - `context.DeadlineExceeded` -> `timeout`
   - `context.Canceled` -> `canceled`
   - `store.ErrNotFound` -> `source_not_found`
   - Ошибка неподдерживаемого вида источника (`unsupported source kind`) -> `unsupported_source_kind`
   - Безопасный распознанный HTTP-статус внешнего источника (например, `confluence DC HTTP <4xx|5xx>` через строгий разбор числового кода `400..599` без копирования прочего текста) -> `source_http_4xx` / `source_http_5xx` с `StatusCode`.
   - Сетевая ошибка (`net.Error` / `connection refused` / `unreachable`) -> `transport` (или `timeout` при `Timeout() == true`).
4. Fallback для неклассифицированных ошибок -> `sync_error` (или `store_error` / `enqueue_error` в контексте `SyncAllWorker` / `ReconcilePublicationsWorker`).

#### Форматирование ошибок в воркерах

- `SyncSourceWorker.Work`:
  - Формирует безопасную метку `label`: `"<kind> (HTTP <status>)"` при `StatusCode > 0`, иначе `"<kind>"`.
  - Возвращает `fmt.Errorf("source sync failed (%s): %w", safeSourceName, &sanitizedCauseError{msg: label, cause: err})`, где `safeSourceName` очищается от управляющих символов и PII (`security.RedactPII`, обрезка до безопасной длины).
  - Результат:
    - Для `circuit_open` -> `"source sync failed (wiki-jobs): openviking_circuit_open"` + `errors.Is(err, openviking.ErrCircuitOpen) == true`.
    - Для HTTP `503` -> `"source sync failed (wiki-jobs): openviking_http_5xx (HTTP 503)"` + `errors.As(err, &remoteErr) == true`.
    - Для HTTP `409` -> `"source sync failed (wiki-jobs): openviking_conflict_409 (HTTP 409)"`.
    - Для произвольной ошибки `errSecretCredential` -> `"source sync failed (example): sync_error"` (без текста `"secret credential"` в `err.Error()`, но с `errors.Is(err, errSecretCredential) == true` -- полная совместимость с `TestWorkerSanitizesError`).
- `SyncAllWorker.fanout`:
  - Ошибка `ListSources` -> `&sanitizedCauseError{msg: "list sources failed (" + label + ")", cause: err}`.
  - Ошибка постановки `enqueue` для источника -> `&sanitizedCauseError{msg: fmt.Sprintf("enqueue sync for source %q failed (%s)", safeName, label), cause: err}` (сохраняет контракт `TestSyncAllFanoutEnqueueFailure`: имя источника присутствует, сырой текст сбоя отсутствует, добавляется категория сбоя и `Unwrap()`).
- `ReconcilePublicationsWorker.Work`:
  - Оборачивает ошибку `ReconcileAuthoritativeProjections` с сохранением `Unwrap()`, при этом все дочерние ошибки уже санитизированы и несут категорию и HTTP-статус без утечки секретов и PII.

### Поведение при неизвестном исходе и деградации

- При таймауте (`context.DeadlineExceeded`) или сетевом обрыве (`transport`) во время записи/удаления в OpenViking реконсайлер сохраняет консервативную семантику неизвестного исхода: намерение остается в статусе `PublicationDegraded` (не помечается `PublicationConfirmed` или `PublicationDeleted`) и подбирается повторным проходом реконсайлера.
- При `circuit_open` реконсайлер фиксирует `LastError = "remote publication blocked (circuit_open)"` и статус `PublicationDegraded`, чтобы оператор немедленно видел, что запись остановлена circuit breaker-ом, а после cooldown следующий проход довел публикацию до согласованности.
- При `HTTP 4xx` (например, `400`, `403`) реконсайлер фиксирует точный код `HTTP 403, http_4xx` в `LastError` и статус `PublicationDegraded`, не маскируя ошибку конфигурации/прав под таймаут или неизвестный сбой.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/openviking/resilience.go` | Экспорт `ErrorKind`, `ErrCircuitOpen`, `RemoteError` (`Error()`, `Unwrap() []error`), единый `circuitOpenError`, обновленный `wrapSanitizedError` и строгий allowlist в `sanitizeErrorToken` |
| `internal/openviking/client.go` | Перевод `Client.Relations` на `circuitOpenError` вместо плоского `fmt.Errorf` |
| `internal/openviking/client_test.go` | Герметичные тесты классификации `RemoteError` (`http_4xx`, `http_5xx`, `conflict_409`, `circuit_open`, `timeout`, `canceled`, `transport`), обратной совместимости `errors.Is` и отсутствия утечки сырых данных в `Code`/`Error()` |
| `internal/jobs/publication_reconciler.go` | Обновленная `sanitizePublicationError` с сохранением HTTP-статуса и категории, явная обработка и логирование `pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions`, санитизация ошибок `ListPendingPublicationIntents` и `ListURIOwnership` с сохранением `Unwrap()` |
| `internal/jobs/publication_reconciler_test.go` | Герметичные тесты `sanitizePublicationError` и `ReconcilePendingPublications` для `4xx`/`5xx`/`409`/`circuit_open`/PII/секретов, а также тесты непропадения `pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions` |
| `internal/jobs/sync_worker.go` | Классификатор `classifyJobError`, прозрачные санитизированные ошибки с сохранением `Unwrap()` в `SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work` |
| `internal/jobs/sync_worker_test.go` | Герметичные тесты проброса `RemoteError` (`circuit_open`, `409`, `503`, `403`, `timeout`) через `SyncSourceWorker.Work`, тесты отсутствия утечки чувствительных строк в `SyncSourceWorker`, `SyncAllWorker` и `ReconcilePublicationsWorker` |

## Verification Strategy

1. **Точечные тесты OpenViking (`internal/openviking`):**
   - `go test -race -v ./internal/openviking/...` -- проверка `*RemoteError` (`Kind`, `StatusCode`, `Code`, `Unwrap`), `ErrCircuitOpen`, отсутствия регрессий в `TestClientPathBusyRetry`, `TestClientCircuitBreaker*`, `TestObserverCircuitOpen`.
2. **Точечные тесты River-воркеров и реконсайлера (`internal/jobs`):**
   - `go test -race -v ./internal/jobs/...` -- проверка всех новых и существующих тестов (`TestWorkerSanitizesError`, `TestReconcilePublicationsWorkerWrapsError`, `TestSyncAllFanoutEnqueueFailure`, `TestSyncBatchFailureReconcilesLater`, `TestPublicationRecoveryUnchangedVersionAndDelayedOldWriteConvergence`, `TestPublicationReconcilerFailClosedSecretScan`, `TestRevokeMaterialDeletesFromOpenVikingAndConvergesAfterOutage`).
3. **Полная проверка репозитория и архитектуры:**
   - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
   - `ctx agent arch check --dir .` (подтверждение нулевых нарушений C3-границ для `internal/openviking` и `internal/jobs`).

## Spec Change Log

## Review Triage Log
