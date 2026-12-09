# Design: fix-openviking-proposal-publish

## Architecture

Изменение затрагивает два узких слоя без изменения схемы БД или публичных контрактов OpenAPI:

1. **Адаптер устойчивости OpenViking (`internal/openviking`)**:
   - `isPathBusyErr(err error)` (`internal/openviking/resilience.go`):
     - При `errors.As(err, &apiErr)` и `apiErr.StatusCode == http.StatusConflict` проверяет `low := strings.ToLower(apiErr.Code + " " + apiErr.Message)` на наличие любого из маркеров: `"path_busy"`, `"busy"`, `"conflict"`, `"resourcebusy"`, `"locked"`.
     - В fallback-ветке по `strings.ToLower(err.Error())` проверяет `"path_busy"` и `"resourcebusy"`.
     - `shouldRecordBreakerFailure(err)` продолжает возвращать `false` для `HTTP 409`, чтобы временные конфликты блокировок не размыкали circuit breaker.
     - `wrapSanitizedError` по-прежнему оборачивает распознанный `isPathBusyErr` в `ErrPathBusy` с HTTP-статусом и санитизированным кодом ошибки (`sanitizeErrorToken`), не включая сырое тело ответа.
   - `doWithPathBusyRetry` и `doSDKWriteRetry` (`internal/openviking/resilience.go`):
     - Константа по умолчанию для числа попыток записи: `defaultPathBusyMaxAttempts = 10` (используется в `doSDKWriteRetry` и при `maxAttempts <= 0` в `doWithPathBusyRetry`).
     - Параметры `backoff.ExponentialBackOff`:
       - `InitialInterval = baseDelay` (по умолчанию `150 * time.Millisecond`)
       - `Multiplier = 2`
       - `RandomizationFactor = 0.25`
       - `MaxInterval = 2 * time.Second` (ограничивает рост интервала, чтобы ретраи равномерно покрывали окно блокировки 11-13 с без скачка до 6-12 с за одну паузу).
     - Суммарный бюджет ожидания при 10 попытках: ~0.15 + 0.3 + 0.6 + 1.2 + 5 * 2.0 ~= 12.25 с плюс сетевая задержка попыток.
     - `backoff.Retry(opCtx, ...)` немедленно прекращает ожидание и возвращает ошибку контекста при истечении `opCtx` deadline или отмене запроса клиентом.
   - `defaultWriteTimeout` (`internal/openviking/client.go`):
     - Увеличивается с `15 * time.Second` до `30 * time.Second` (согласовано с `defaultWaitTimeout = 30 * time.Second`), обеспечивая запас на retry-окно и медленную запись `POST /api/v1/content/write` (11-13 с).

2. **Обработка ошибок публикации предложения (`internal/api/decision_actions.go`)**:
   - В `approveProposalCore`, если `deps.OV.PutResource(ctx, vikingURI, sanitizedTitle, sanitizedBody, prov)` возвращает ошибку `err`:
     - Пишется структурированный лог уровня Warn без PII и секретов:
       ```go
       slog.WarnContext(ctx, "proposal publish to openviking failed",
           "proposal_id", pr.ID,
           "viking_uri", vikingURI,
           "err", err,
       )
       ```
       Поле `err` уже прошло через `openviking.wrapSanitizedError` (содержит только имя операции, URI, sentinel-ошибку, HTTP-статус и санитизированный код ошибки). Сырые `Title`, `BodyText`, PII, PAT/API-ключи и токены не логируются.
     - Маппинг HTTP-статуса:
       - `errors.Is(err, openviking.ErrPathBusy)` -> `http.StatusServiceUnavailable` (`503`) с retryable-сообщением `"openviking resource busy; retry the reviewed revision"`.
       - `errors.Is(err, openviking.ErrUnavailable)` -> `http.StatusServiceUnavailable` (`503`) с retryable-сообщением `"openviking unavailable; retry the reviewed revision"`.
       - Любые другие ошибки `PutResource` (например `ErrInvalidURI`, 4xx кроме 409 path-busy и т.д.) -> `http.StatusBadGateway` (`502`) с сообщением `"publish to openviking failed"`.
   - **Сохранение идемпотентности `ProposalPublishing`**:
     - `BeginPublication` переводит предложение в `ProposalPublishing` до вызова `PutResource`, а `CommitSourceVersion` и `ApproveProposal` вызываются только после успешного `PutResource`.
     - При возврате `503` или `502` активный материал в Postgres не создается, а повторный запрос `POST /api/v1/proposals/{id}/approve` с тем же `expected_sha256` идемпотентно повторяет публикацию и переводит предложение в `ProposalApproved`.

## Code Map

- `internal/openviking/resilience.go` -- расширение `isPathBusyErr` на `HTTP 409` + `CONFLICT`/`resourcebusy`/`locked`; увеличение retry-бюджета и добавление `MaxInterval = 2s` в `doWithPathBusyRetry` / `doSDKWriteRetry`.
- `internal/openviking/client.go` -- увеличение `defaultWriteTimeout` с `15s` до `30s`.
- `internal/openviking/client_test.go` -- unit-тесты на `isPathBusyErr`, retry с `MaxInterval` и уважением `ctx` deadline, `defaultWriteTimeout = 30s`, сохранение закрытого circuit breaker при 409.
- `internal/api/decision_actions.go` -- `slog.WarnContext` с `proposal_id`, `viking_uri`, санитизированной `err` и маппинг `ErrPathBusy`/`ErrUnavailable` -> `503`, остальные -> `502`.
- `internal/api/proposal_publish_resilience_test.go` -- unit-тесты `approveProposalCore` / `POST /api/v1/proposals/{id}/approve` на `503`/`502`, zero-PII логирование и идемпотентное восстановление после `503`.

## Failure Modes & Rollback

- **Отказ 1: OpenViking удерживает блокировку дольше `writeTimeout` (30 с)**.
  - `doWithPathBusyRetry` завершается по `opCtx` deadline, `wrapSanitizedError` возвращает `ErrUnavailable` (или `ErrPathBusy` на последней попытке), `approveProposalCore` логирует предупреждение без PII и отвечает `503 Service Unavailable`. Предложение остается в `ProposalPublishing` и доступно для безопасного повтора.
- **Отказ 2: Клиент отменяет HTTP-запрос во время backoff**.
  - `backoff.Retry` немедленно выходит по `context.Canceled`; `shouldRecordBreakerFailure` не засчитывает отмену как сбой OpenViking.
- **Отказ 3: Постоянная ошибка клиента (например, `HTTP 400` или `ErrInvalidURI`)**.
  - `isPathBusyErr` возвращает `false`, ретраи не тратят время (`backoff.Permanent`), `approveProposalCore` логирует предупреждение и возвращает `502 Bad Gateway`.
- **Откат (Rollback)**:
  - Изменение не затрагивает схему БД и не требует миграций; откат выполняется простым `git revert` коммита.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- Pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0`, `bad_spec=0`, `patch=6`, `defer=1`, `reject=0`.
  - `patch` 1 (Medium): `doWithPathBusyRetry` preserves `lastBusyErr` when `context.DeadlineExceeded` occurs during backoff pause so `shouldRecordBreakerFailure` sees 409 (circuit breaker does not trip) and `wrapSanitizedError` classifies as `ErrPathBusy`.
  - `patch` 2 (Medium): defense-in-depth `sanitizePublishErrForLog` via `deps.Scanner.SanitizeForIngestion` (replacing on secret findings + 256-byte cap) before `slog.WarnContext` in `approveProposalCore`, with unit test.
  - `patch` 3 (Medium): added tests in `internal/openviking/client_test.go` verifying circuit breaker stays closed across repeated exhausted `409 CONFLICT` calls and `ctx` deadline expiry during 409 backoff.
  - `patch` 4 (Medium): wrapped `bytes.Buffer` in mutex-protected `syncBuffer` in `captureDefaultSlog` (`internal/api/proposal_publish_resilience_test.go`).
  - `patch` 5 (Low): tightened `CONFLICT` matching in `isPathBusyErr` to `EqualFold(Code, "CONFLICT")`, extended `decodeRawAPIError` 409 fallback to `resourcebusy`/`locked`, clamped `baseDelay` to `defaultPathBusyMaxInterval`, and updated `Link`/`Unlink` to `defaultPathBusyMaxAttempts`.
  - `patch` 6 (Low): aligned 503 message wording in `design.md` with implementation.
  - `defer` 1: `internal/ctxclient/client.go:73` 20s HTTP client timeout is outside `owned_paths` and deferred to a separate change.

## Verification Strategy

- `go test -race -v ./internal/openviking/...` -- проверка `isPathBusyErr`, capped backoff retry, `ctx` deadline, `defaultWriteTimeout = 30s`, circuit breaker при 409.
- `go test -race -v ./internal/api/... -run 'TestProposalPublish|TestApproveProposal'` -- проверка `503`/`502`, zero-PII `slog.WarnContext`, и повторного утверждения из `ProposalPublishing`.
- `go vet ./...` и `ctx agent spec validate --dir . --change fix-openviking-proposal-publish`.
