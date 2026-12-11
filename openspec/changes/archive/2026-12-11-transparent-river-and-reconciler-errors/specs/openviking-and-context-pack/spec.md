# Delta: openviking-and-context-pack (transparent-river-and-reconciler-errors)

## ADDED Requirements

### Requirement: Структурированная классификация ошибок OpenViking (`RemoteError` и `ErrCircuitOpen`)

Пакет `internal/openviking` (`resilience.go`, `client.go`) MUST экспортировать перечисление `ErrorKind` (`http_4xx`, `http_5xx`, `conflict_409`, `circuit_open`, `timeout`, `canceled`, `transport`), сентинел `ErrCircuitOpen` и структурированный тип ошибки `*RemoteError` (`Op`, `URI`, `Kind`, `StatusCode`, `Code`, `Sentinel`, `Cause`), реализующий `Error() string` и `Unwrap() []error`.
Все пути возврата ошибок адаптера OpenViking (`wrapSanitizedError`, `doSDKCall`, `doSDKWriteRetry`, `Relations`) MUST формировать `*RemoteError` с точным `Kind` и числовым `StatusCode` (для HTTP-ответов `4xx`, `5xx`, `409`), сохраняя полную обратную совместимость с `errors.Is` для `ErrUnavailable`, `ErrPathBusy`, `ErrNotFound`, `context.DeadlineExceeded` и `context.Canceled`, а при разомкнутом `circuit breaker` MUST оборачивать одновременно `ErrUnavailable` и `ErrCircuitOpen`.
Поле `RemoteError.Code` MUST очищаться строгим allowlist-фильтром `[A-Za-z0-9_.-]` длиной не более 64 ASCII-символов; строковое представление `RemoteError.Error()` MUST NOT содержать сырые тела HTTP-ответов, заголовки авторизации, учетные данные или персональные данные (PII). Повторная передача уже сформированного `*RemoteError` через `wrapSanitizedError` MUST сохранять исходные `Kind`, `StatusCode` и сентинелы без деградации в `transport`.

#### Scenario: Классификация HTTP 4xx, 5xx, 409 и circuit-open в RemoteError с обратной совместимостью
- **GIVEN** адаптер `openviking.Client` с включенным `gobreaker` circuit breaker и тестовый HTTP-сервер OpenViking
- **WHEN** сервер возвращает HTTP `403`, HTTP `409` (`CONFLICT` / `path_busy`), HTTP `503` либо circuit breaker размыкается после серии отказов
- **THEN** возвращаемая ошибка извлекается через `errors.As` как `*openviking.RemoteError` с соответствующими `Kind` (`http_4xx`, `conflict_409`, `http_5xx`, `circuit_open`) и `StatusCode` (`403`, `409`, `503`, `0`)
- **AND** сохраняются проверки `errors.Is(err, ErrPathBusy)` для `409` `path_busy`, `errors.Is(err, ErrUnavailable)` для `503` и `circuit_open`, а также `errors.Is(err, ErrCircuitOpen)` для разомкнутого circuit breaker

#### Scenario: Классификация таймаута, отмены контекста и транспортного сбоя
- **GIVEN** адаптер `openviking.Client`, выполняющий запрос `PutResource` или `Find`
- **WHEN** запрос завершается с `context.DeadlineExceeded`, `context.Canceled` или сетевым обрывом соединения
- **THEN** возвращаемый `*openviking.RemoteError` устанавливает `Kind` в `timeout`, `canceled` или `transport` соответственно с `StatusCode == 0`
- **AND** `errors.Is` сохраняет соответствие `context.DeadlineExceeded`, `context.Canceled` и `ErrUnavailable`

#### Scenario: Отсутствие утечки чувствительных данных из сырого ответа SDK в RemoteError
- **GIVEN** OpenViking SDK возвращает `*ovsdk.Error`, содержащий в `Message` или `Code` сырой фрагмент ответа, учетные данные или персональные данные
- **WHEN** `wrapSanitizedError` формирует `*openviking.RemoteError`
- **THEN** `RemoteError.Code` отбрасывает значения, не соответствующие строгому allowlist `[A-Za-z0-9_.-]`
- **AND** `err.Error()` не содержит сырого текста `Message`, учетных данных и PII

### Requirement: Диагностическая санитизация ошибок публикации и явная обработка `pendingErr` в реконсайлере

Функция `sanitizePublicationError(err error) string` в `internal/jobs/publication_reconciler.go` MUST классифицировать ошибки удаленной публикации и удаления в OpenViking с сохранением безопасной диагностической категории и HTTP-статуса при их наличии:
- `circuit_open` (`ErrorKindCircuitOpen` / `ErrCircuitOpen`) -> `"remote publication blocked (circuit_open)"`;
- `conflict_409` (`ErrorKindConflict409` / `ErrPathBusy`) -> `"remote publication conflict (HTTP 409, conflict_409)"`;
- `http_4xx` (`ErrorKindHTTP4xx`, включая `400`, `401`, `403`, `404`, `422`, `429`) -> `"remote publication rejected (HTTP <status>, http_4xx)"`;
- `http_5xx` (`ErrorKindHTTP5xx`, включая `500`, `502`, `503`, `504`) -> `"remote publication failed (HTTP <status>, http_5xx)"`;
- `timeout` (`ErrorKindTimeout` / `context.DeadlineExceeded`) -> `"remote publication outcome unknown (timeout)"`;
- `canceled` (`ErrorKindCanceled` / `context.Canceled`) -> `"remote publication canceled (canceled)"`;
- `transport` (`ErrorKindTransport` / сетевой сбой) -> `"remote publication unavailable (transport)"`;
- прочие неклассифицированные сбои -> `"remote publication failed (outcome unknown)"`.
`sanitizePublicationError` MUST NOT включать сырой текст произвольных ошибок, учетные данные, заголовки авторизации или PII в результирующую строку и в `publication_intents.last_error`.
Функция `ReconcileAuthoritativeProjectionsWithOptions` MUST NOT молча отбрасывать `pendingErr` от `ReconcilePendingPublications`: при `pendingErr != nil` она MUST логировать структурированное предупреждение `slog.Warn` строго с безопасными полями (категория сбоя, HTTP-статус при наличии, счетчики без сырых payload, секретов и PII), включать санитизированную ошибку с сохранением `Unwrap()` в итоговый `errors.Join` и не вызывать `PublishDirectoryOverviews` при наличии ошибок этапа `pending`. Ошибки `repo.ListPendingPublicationIntents` и `repo.ListURIOwnership` MUST оборачиваться в санитизированную ошибку с сохранением `Unwrap()` без раскрытия сырого текста ошибки хранилища в `err.Error()`.

#### Scenario: Сохранение HTTP-статуса и категории circuit-open в sanitizePublicationError и LastError
- **GIVEN** `ReconcilePendingPublications` обрабатывает намерения публикации, а OpenViking возвращает `*openviking.RemoteError` для HTTP `403`, HTTP `409`, HTTP `503` и `circuit_open`
- **WHEN** выполняется проход `ReconcilePendingPublications`
- **THEN** для каждого деградировавшего намерения `LastError` и возвращаемая ошибка содержат соответствующую диагностическую категорию и HTTP-статус (`HTTP 403` / `http_4xx`, `HTTP 409` / `conflict_409`, `HTTP 503` / `http_5xx`, `circuit_open`)
- **AND** эти ошибки не сводятся к общему сообщению `"remote publication failed (outcome unknown)"`

#### Scenario: Маскирование и блокировка утечки PII и секретов в sanitizePublicationError
- **GIVEN** публикатор возвращает произвольную неклассифицированную ошибку, содержащую чувствительные учетные данные или персональные контактные данные
- **WHEN** `ReconcilePendingPublications` вызывает `sanitizePublicationError` и сохраняет `LastError`
- **THEN** ни `LastError`, ни возвращаемая ошибка реконсайлера не содержат исходного чувствительного текста, секретов или PII
- **AND** возвращается только безопасная диагностическая категория из закрытого перечня

#### Scenario: Ошибка ReconcilePendingPublications не отбрасывается в ReconcileAuthoritativeProjections
- **GIVEN** `ReconcilePendingPublications` завершается с ошибкой (например, сбой `ListPendingPublicationIntents` или `circuit_open` / HTTP `503` при обработке pending-намерения), тогда как все записи `ListURIOwnership` актуальны или список владельцев пуст
- **WHEN** вызывается `ReconcileAuthoritativeProjectionsWithOptions`
- **THEN** функция возвращает ненулевую санитизированную ошибку, содержащую категорию сбоя этапа `pending` и сохраняющую причину через `Unwrap()`
- **AND** логирует предупреждение только с безопасными диагностическими полями, а `PublishDirectoryOverviews` не вызывается

### Requirement: Прозрачные и безопасные ошибки River-воркеров (`SyncSourceWorker`, `SyncAllWorker`, `ReconcilePublicationsWorker`)

Метод `SyncSourceWorker.Work` (`internal/jobs/sync_worker.go`) MUST классифицировать ошибку `RunSourceSyncByName` и возвращать безопасное диагностическое сообщение с именем источника, категорией ошибки и HTTP-статусом при его наличии (`openviking_circuit_open`, `openviking_conflict_409`, `openviking_http_4xx`, `openviking_http_5xx`, `timeout`, `canceled`, `transport`, `source_not_found`, `unsupported_source_kind`, `source_http_4xx`, `source_http_5xx`, fallback `sync_error`) вместо безликой строки `"sync execution error"`.
`SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work` MUST сохранять цепочку `Unwrap()` до исходной ошибки (`errors.Is` и `errors.As`), и при этом MUST NOT раскрывать в `err.Error()` сырой текст неклассифицированных ошибок, учетные данные, токены, сырые payload или PII.

#### Scenario: SyncSourceWorker сохраняет класс ошибки OpenViking, HTTP-статус и имя источника
- **GIVEN** включенный источник в `store.Repository` и адаптер OpenViking, возвращающий `*openviking.RemoteError` для `circuit_open`, HTTP `409` или HTTP `503`
- **WHEN** выполняется `SyncSourceWorker.Work` для этого источника
- **THEN** `err.Error()` содержит имя источника, диагностическую категорию (`openviking_circuit_open`, `openviking_conflict_409` или `openviking_http_5xx`) и HTTP-статус для HTTP-сбоев вместо `"sync execution error"`
- **AND** `errors.As(err, &remoteErr)` и `errors.Is` для соответствующего сентинела (`ErrCircuitOpen`, `ErrPathBusy`, `ErrUnavailable`) возвращают `true`

#### Scenario: SyncSourceWorker и ReconcilePublicationsWorker не раскрывают сырые учетные данные из неклассифицированных ошибок
- **GIVEN** хранилище, очередь или источник возвращает произвольную ошибку с чувствительным текстом учетных данных или персональных данных
- **WHEN** выполняются `SyncSourceWorker.Work`, `SyncAllWorker.fanout` или `ReconcilePublicationsWorker.Work`
- **THEN** `err.Error()` содержит только безопасную диагностическую категорию и идентификатор источника без исходной чувствительной подстроки
- **AND** `errors.Is(err, originalErr)` возвращает `true`
