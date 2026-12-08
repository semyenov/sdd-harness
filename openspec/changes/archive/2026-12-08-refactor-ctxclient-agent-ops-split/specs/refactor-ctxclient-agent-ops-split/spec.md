# Capability: refactor-ctxclient-agent-ops-split

## ADDED Requirements

### Requirement: Модульная структура `internal/ctxclient/agent_ops.go` без изменения поведения
When `internal/ctxclient/agent_ops.go` разбивается на `agent_ops.go`, `agent_finish_paths.go`, `agent_finish_commit.go` и `agent_finish_merge.go`, все экспортируемые функции, проверки безопасности путей и поведение `FinishChange` SHALL остаться полностью идентичными.

#### Scenario: Полный набор тестов `internal/ctxclient` проходит с `-race`
- **GIVEN** декомпозированный пакет `internal/ctxclient`
- **WHEN** выполняется `go test -race ./internal/ctxclient/...`
- **THEN** все тесты `FinishChange`, защиты симлинков, rollback и семантического слияния проходят без ошибок
