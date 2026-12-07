# Tasks: ov-sdk-transport-and-resilience

- [x] 1. Подключить `github.com/volcengine/OpenViking/sdk/go` в `go.mod` и проверить изоляцию зависимостей `cmd/harness-hook` (`go list -deps ./cmd/harness-hook`).
- [x] 2. Вынести в `internal/openviking/interfaces.go` обратно совместимые интерфейсы (`Publisher`, `Searcher`, `SkillPublisher`) и новые узкие интерфейсы (`TieredReader`, `Deleter`, `RelationManager`, `Browser`, `SyncWaiter`) с доменными DTO.
- [x] 3. Реализовать в `internal/openviking/resilience.go` строгий `validateResourceURI`, sentinel-ошибки (`ErrPathBusy`, `ErrNotFound`, `ErrUnavailable`, `ErrInvalidURI`), `doWithPathBusyRetry` (exponential backoff + jitter) и легковесный `circuitBreaker`.
- [x] 4. Перевести `internal/openviking/client.go` на адаптер поверх `ovsdk.Client` с `WithRequestID` (`WithOptions`), раздельными таймаутами, `CloseIdleConnections`, идемпотентным `Rm` (`404 -> nil`), `Abstract`/`Overview`/`Read`, `Relations`/`Link`/`Unlink`, `Stat`/`Ls`/`Tree`/`Grep`/`Glob` и `WaitProcessed`.
- [x] 5. Обновить `cmd/control-plane/main.go` (env `OPENVIKING_ACCOUNT`/`OPENVIKING_USER`/`OPENVIKING_ACTOR_PEER_ID`, `defer ovClient.CloseIdleConnections()`) и `internal/api/server.go` (проброс `request_id` в `openviking.WithRequestID`).
- [x] 6. Добавить контрактные тесты в `internal/openviking/client_test.go` на `httptest.NewServer` (все сценарии OpenSpec: retry `409`, `404` в `Rm`, circuit breaker, `validateResourceURI`, `RequestID`, L0/L1/Relations) и выполнить `go test -race ./internal/openviking/... ./internal/api/...` и `ctx agent check`.
