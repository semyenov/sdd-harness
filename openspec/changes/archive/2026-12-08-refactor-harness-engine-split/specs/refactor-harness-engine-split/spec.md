# Capability: refactor-harness-engine-split

## ADDED Requirements

### Requirement: Модульная структура движка хуков `internal/harness` без изменения поведения
When `internal/harness/engine.go` разбивается на `engine.go`, `engine_guidance.go`, `engine_hooks.go` и `engine_sessions.go`, все экспортируемые символы и поведение хуков `harnessd` SHALL остаться полностью идентичными.

#### Scenario: Полный набор тестов `internal/harness` проходит с `-race`
- **GIVEN** декомпозированный пакет `internal/harness`
- **WHEN** выполняется `go test -race ./internal/harness/...`
- **THEN** все тесты движка, политик, аудита, leases и демона проходят без ошибок
