# Design: Унификация вызовов OpenViking Go SDK и консолидация интерфейсов

## Architecture

1. **`internal/openviking/resilience.go`:**
   - `doSDKCall[T any](c *Client, ctx context.Context, op, uri string, timeout time.Duration, fn func(context.Context, *ovsdk.Client) (T, error)) (T, error)`: проверяет `c.initErr`/`c.sdk`, `c.breaker.allow()`, применяет `withOpTimeout`, вызывает `fn(opCtx, c.sdkFor(opCtx))`, обновляет circuit breaker и оборачивает ошибку в `wrapSanitizedError`.
   - `doSDKWriteRetry[T any](...)`: аналогично, оборачивая `fn` в `doWithPathBusyRetry(opCtx, c.retryBaseDelay, 4, ...)`.
2. **`internal/openviking/interfaces.go`:** единый реестр всех экспортируемых интерфейсов и DTO пакета `openviking`.
3. **`client.go`, `observer.go`, `search.go`, `batch.go`, `skills.go`, `acl_pack.go`:** используют общие хелперы, `formatResourceContent`, `extractSafeTags`, `decodeGrepMatches`, `decodeGlobMatches`.

## Code Map

- `internal/openviking/resilience.go` — `doSDKCall`, `doSDKWriteRetry`, `sdkUnavailableErr`.
- `internal/openviking/interfaces.go` — единый список всех экспортируемых интерфейсов и DTO.
- `internal/openviking/client.go`, `observer.go`, `search.go`, `batch.go`, `skills.go`, `acl_pack.go` — упрощенные методы без дублирующего boilerplate.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/openviking/...`
- `ctx agent spec validate --dir <wt> --change refactor-openviking-sdk`
