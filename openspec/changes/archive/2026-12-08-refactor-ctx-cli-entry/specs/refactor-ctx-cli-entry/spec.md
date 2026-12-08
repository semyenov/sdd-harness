# Capability: refactor-ctx-cli-entry

## ADDED Requirements

### Requirement: Модульная структура `cmd/ctx` без изменения CLI-поведения
When `cmd/ctx/main.go` разбивается на `main.go`, `core_cmd.go`, `spec_proposal_cmd.go` и `worktree_audit_cmd.go`, все подкоманды, флаги, форматы вывода и поведение `ctx` SHALL остаться полностью идентичными.

#### Scenario: Полный набор тестов `cmd/ctx` проходит без регрессий
- **GIVEN** декомпозированный пакет `cmd/ctx`
- **WHEN** выполняется `go build ./...`, `go vet ./...` и `go test -count=1 ./cmd/ctx/...`
- **THEN** все CLI-тесты проходят без ошибок
