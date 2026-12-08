# Capability: adopt-gobreaker-openviking

## ADDED Requirements

### Requirement: Circuit breaker `internal/openviking` на базе `sony/gobreaker/v2`
When `internal/openviking.Client` защищает вызовы к OpenViking circuit breaker'ом, реализация SHALL использовать `github.com/sony/gobreaker/v2` с сохранением порогов (`threshold`, `cooldown`), single-probe half-open (`MaxRequests: 1`) и игнорированием клиентских 4xx / `context.Canceled`.

#### Scenario: Все тесты `internal/openviking` (включая circuit breaker) проходят с `-race`
- **GIVEN** `internal/openviking/resilience.go` на базе `sony/gobreaker/v2`
- **WHEN** выполняется `go test -race -count=1 ./internal/openviking/...`
- **THEN** все тесты адаптера и circuit breaker проходят без ошибок
