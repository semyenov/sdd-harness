# Design: ov-sdk-transport-and-resilience

## Architecture

Пакет `internal/openviking` становится единым типизированным адаптером над `github.com/volcengine/OpenViking/sdk/go`:

1. **Инициализация и транспорт (`client.go`)**:
   - `Client` хранит базовый `*ovsdk.Client`, `baseURL`, `config` (`Account`, `User`, `ActorPeerID`, таймауты по классам операций) и встроенный `circuitBreaker` (окно последовательных отказов + cooldown для fast-fail на read-операциях `Find`/`Abstract`/`Overview`).
   - При наличии `request_id` в `context.Context` (`WithRequestID(ctx, id)`) метод `sdkFor(ctx)` возвращает lightweight-представление `c.sdk.WithOptions(ovsdk.ClientOptions{RequestID: id})` без копирования `http.Transport`.
   - `CloseIdleConnections()` делегируется строго базовому `c.sdk` при graceful shutdown в `cmd/control-plane/main.go`.
2. **Governance-валидация и устойчивость (`guard.go`, `retry.go`, `breaker.go`)**:
   - `validateResourceURI(uri)` проверяет префикс `viking://resources/`, отсутствие `..`, `//`, управляющих символов; для `Rm` дополнительно блокирует удаление корня `viking://resources/`.
   - `doWithPathBusyRetry(ctx, fn)` выполняет до 4 попыток с экспоненциальной задержкой (`150ms * 2^(n-1)`) и jitter при `HTTP 409` с `path_busy`.
   - `Rm` трактует `404 Not Found` как идемпотентный успех (`nil`).
   - Типизированные sentinel-ошибки: `ErrPathBusy`, `ErrNotFound`, `ErrUnavailable`, `ErrInvalidURI`.
3. **Узкие интерфейсы (`interfaces.go`)**:
   - Существующие `Publisher`, `Searcher`, `SkillPublisher` сохраняются без breaking changes.
   - Новые `TieredReader`, `Deleter`, `RelationManager`, `Browser`, `SyncWaiter` и доменные DTO (`ResourceStat`, `TreeEntry`, `GrepMatch`, `Relation`, `WaitResult`) позволяют потребителям использовать optional type-assertions и тестироваться на in-memory стабах.

## Code Map

- `go.mod` / `go.sum` -- добавление `github.com/volcengine/OpenViking/sdk/go`.
- `internal/openviking/interfaces.go` -- интерфейсы `Publisher`, `Searcher`, `SkillPublisher`, `TieredReader`, `Deleter`, `RelationManager`, `Browser`, `SyncWaiter` и доменные DTO.
- `internal/openviking/client.go` -- адаптер над `ovsdk.Client`, `WithRequestID`, `sdkFor(ctx)`, раздельные таймауты, `CloseIdleConnections`.
- `internal/openviking/resilience.go` -- `validateResourceURI`, `doWithPathBusyRetry` (backoff + jitter), `circuitBreaker`, sentinel-ошибки.
- `internal/openviking/client_test.go` -- контрактные тесты через `httptest.NewServer` (`409 path_busy`, `404`, `503`, таймауты, circuit breaker, `X-Request-ID`, `validateResourceURI`).
- `cmd/control-plane/main.go` -- конфигурация `OPENVIKING_ACCOUNT`/`OPENVIKING_USER`/`OPENVIKING_ACTOR_PEER_ID` и `defer ovClient.CloseIdleConnections()`.
- `internal/api/server.go` -- проброс `request_id` в `openviking.WithRequestID(ctx, ...)` в middleware.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- **2026-12-07 (Pass 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=6` (`high=2`, `medium=2`, `low=2`), `defer=0`, `reject=0`.
  - `addressed_findings`:
    1. `[high, blind+edge]` `resilience.go`: закрыт обход `viking://resources//`, `%2e%2e`, `?`/`#` в `validateResourceURI`; валидация перенесена до `baseURL == ""`.
    2. `[high, blind+edge]` `client.go`: ошибка `ovsdk.NewClient` сохраняется в `initErr` и возвращается fail-closed вместо молчаливого `nil`.
    3. `[medium, blind+edge]` `resilience.go` / `client.go`: `context.Canceled` и `4xx` больше не размыкают `circuitBreaker`; добавлен single-probe `halfOpenInFlight`; `Relations` защищен `circuitBreaker`.
    4. `[medium, blind]` `resilience.go`: добавлен `sanitizeRequestID` (printable ASCII <= 128 байт) для защиты от инъекции заголовков.
    5. `[low, blind+edge]` `resilience.go` / `client.go`: rune-безопасный `sanitizeErrorToken`, оборачивание `context.DeadlineExceeded`, дренаж `resp.Body` в `Link`/`Unlink`, fallback `path_busy` для не-JSON 409 и `ErrorCount` в `WaitProcessed`.
    6. `[low, edge]` `client_test.go`: расширены тесты на `//`, `%2e%2e`, `Unlink`, `Link(toURI)` и `context.Canceled` vs circuit breaker.

## Verification Strategy

- `go test -race ./internal/openviking/...` -- покрытие `409 path_busy` retry, `404` идемпотентности `Rm`, circuit breaker fast-fail, `X-Request-ID`, `validateResourceURI`, `Abstract`/`Overview`/`Read`/`Relations`/`WaitProcessed`.
- `go list -deps ./cmd/harness-hook` -- проверка отсутствия `sdk/go` и сторонних зависимостей в `cmd/harness-hook`.
- `go test -race ./cmd/control-plane/... ./internal/api/...` и `ctx agent check --dir <wt>`.
