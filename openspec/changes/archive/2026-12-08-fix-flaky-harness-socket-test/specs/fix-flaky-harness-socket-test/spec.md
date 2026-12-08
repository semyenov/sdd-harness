# Capability: fix-flaky-harness-socket-test

## ADDED Requirements

### Requirement: Детерминированный тест перезапуска устаревшего сокета `harnessd`
When выполняется `TestBuildAgentCommandRestartsStaleHarnessSocket` (в том числе при параллельном `go test ./...`), тестовый helper-listener и ожидание сокета SHALL не зависеть от случайных задержек планировщика CPU и корректно завершаться при очистке теста.

#### Scenario: 5 последовательных запусков под `-race` проходят без таймаутов
- **GIVEN** обновленный `TestHelperHarnessSocketListener` в `internal/ctxclient/ctxclient_test.go`
- **WHEN** выполняется `go test -race -count=5 -run TestBuildAgentCommandRestartsStaleHarnessSocket ./internal/ctxclient/...`
- **THEN** все 5 запусков проходят без ошибок и не оставляют висящих процессов
