# Capability: adopt-gofrs-flock-and-resilience

## ADDED Requirements

### Requirement: Кроссплатформенный `gofrs/flock` и стандартный `cenkalti/backoff/v5`
When `internal/gitops` захватывает файловую блокировку слияния (`AcquireRepoMergeLock`) или `internal/openviking` повторяет операцию при `409 path_busy` (`doWithPathBusyRetry`), реализация SHALL использовать `github.com/gofrs/flock` и `github.com/cenkalti/backoff/v5` с сохранением всех существующих гарантий, таймаутов и сигнатур.

#### Scenario: Тесты блокировок слияния и ретраев OpenViking проходят с `-race`
- **GIVEN** `internal/gitops/merge_lock.go` на `gofrs/flock` и `internal/openviking/resilience.go` на `cenkalti/backoff/v5`
- **WHEN** выполняется `go test -race ./internal/gitops/... ./internal/ctxclient/... ./internal/openviking/...`
- **THEN** все тесты файловых блокировок, параллельных слияний и retry/circuit-breaker OpenViking проходят без ошибок
