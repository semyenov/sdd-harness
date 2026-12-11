# Tasks: transparent-river-and-reconciler-errors

## Slice 1: Структурированные ошибки OpenViking (`internal/openviking`)

- [x] Ввести `ErrorKind`, сентинел `ErrCircuitOpen`, тип `RemoteError` (`Error() string`, `Unwrap() []error`) и конструктор `circuitOpenError` в `internal/openviking/resilience.go`; ужесточить `sanitizeErrorToken` до строгого allowlist `[A-Za-z0-9_.-]` (<= 64 байт).
- [x] Обновить `wrapSanitizedError`, `doSDKCall`, `doSDKWriteRetry` (`internal/openviking/resilience.go`) и `Client.Relations` (`internal/openviking/client.go`) для возврата `*RemoteError` с сохранением обратной совместимости `errors.Is` (`ErrUnavailable`, `ErrPathBusy`, `ErrNotFound`, `context.DeadlineExceeded`, `context.Canceled`) и добавлением `ErrCircuitOpen`.
- [x] Добавить герметичные unit-тесты в `internal/openviking/client_test.go` на классификацию `http_4xx`, `http_5xx`, `conflict_409`, `circuit_open`, `timeout`, `canceled`, `transport`, идемпотентность повторного оборачивания `*RemoteError` и защиту `RemoteError.Code`/`Error()` от утечки сырых сообщений, учетных данных и PII.

## Slice 2: Диагностическая санитизация и обработка `pendingErr` в реконсайлере (`internal/jobs/publication_reconciler.go`)

- [x] Обновить `sanitizePublicationError` в `internal/jobs/publication_reconciler.go` для сохранения точного HTTP-статуса и безопасной категории (`circuit_open`, `conflict_409`, `http_4xx`, `http_5xx`, `timeout`, `canceled`, `transport`, fallback `outcome unknown`) без утечки сырого текста ошибок, секретов и PII.
- [x] Убрать `_ = pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions`: логировать безопасные диагностические поля через `slog.Warn` (категория, HTTP-статус, счетчики без payload/токенов/PII), включать санитизированную ошибку с `Unwrap()` в `errors.Join` и пропускать `PublishDirectoryOverviews` при ошибках этапа `pending`.
- [x] Обернуть ошибки `repo.ListPendingPublicationIntents` и `repo.ListURIOwnership` через `sanitizedCauseError`, сохраняя `Unwrap()` без раскрытия сырого текста ошибки хранилища в `err.Error()`.
- [x] Добавить герметичные тесты в `internal/jobs/publication_reconciler_test.go` для `sanitizePublicationError` (4xx/5xx/409/circuit_open/timeout/transport + негативный тест на отсутствие утечки секретов и PII) и непропадения `pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions`.

## Slice 3: Прозрачные санитизированные ошибки River-воркеров (`internal/jobs/sync_worker.go`)

- [x] Реализовать классификатор `classifyJobError` и обновить `SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work` в `internal/jobs/sync_worker.go` для возврата безопасных диагностических сообщений с категорией ошибки, HTTP-статусом и именем источника при сохранении цепочки `Unwrap()` (`errors.Is`/`errors.As`) и защите от утечки секретов/PII.
- [x] Расширить герметичные тесты в `internal/jobs/sync_worker_test.go` для проверки проброса `*openviking.RemoteError` (`circuit_open`, `409`, `503`, `403`, `timeout`) через `SyncSourceWorker.Work`, а также негативных кейсов отсутствия утечки сырых чувствительных строк в `SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work`.

## Scenario -> Test Mapping

| Scenario (`specs/openviking-and-context-pack/spec.md`) | Automated Test | Package / File |
| --- | --- | --- |
| Классификация HTTP 4xx, 5xx, 409 и circuit-open в RemoteError с обратной совместимостью | `TestWrapSanitizedErrorClassifiesHTTPAndCircuitOpen` | `internal/openviking/client_test.go` |
| Классификация таймаута, отмены контекста и транспортного сбоя | `TestWrapSanitizedErrorClassifiesTimeoutCancelAndTransport` | `internal/openviking/client_test.go` |
| Отсутствие утечки чувствительных данных из сырого ответа SDK в RemoteError | `TestWrapSanitizedErrorStripsSensitiveSDKMessageAndCode` | `internal/openviking/client_test.go` |
| Сохранение HTTP-статуса и категории circuit-open в sanitizePublicationError и LastError | `TestReconcilePendingPublicationsPreservesErrorClassAndHTTPStatus` | `internal/jobs/publication_reconciler_test.go` |
| Маскирование и блокировка утечки PII и секретов в sanitizePublicationError | `TestSanitizePublicationErrorBlocksSensitiveDataLeakage` | `internal/jobs/publication_reconciler_test.go` |
| Ошибка ReconcilePendingPublications не отбрасывается в ReconcileAuthoritativeProjections | `TestReconcileAuthoritativeProjectionsPropagatesPendingError` | `internal/jobs/publication_reconciler_test.go` |
| SyncSourceWorker сохраняет класс ошибки OpenViking, HTTP-статус и имя источника | `TestSyncSourceWorkerPreservesOpenVikingErrorClassAndStatus` | `internal/jobs/sync_worker_test.go` |
| SyncSourceWorker и ReconcilePublicationsWorker не раскрывают сырые учетные данные из неклассифицированных ошибок | `TestWorkerSanitizesError`, `TestReconcilePublicationsWorkerWrapsError`, `TestSyncAllFanoutEnqueueFailure` | `internal/jobs/sync_worker_test.go` |

## Verification

- [x] Запустить точечные тесты с детектором гонок: `go test -race -v ./internal/openviking/... ./internal/jobs/...` (все тесты герметичны, с `httptest.NewServer` / `store.NewMemoryStore()` / `t.TempDir()`, без обращений к `~/.ctx`, `.worktrees/` и внешним серверам).
- [ ] Запустить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
- [x] Запустить `ctx agent arch check --dir .` и убедиться в отсутствии нарушений C3-границ.
