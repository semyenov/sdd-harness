# Capability: extract-security-package

## ADDED Requirements

### Requirement: Изоляция серверного контура `control-plane` от `internal/harness` через `internal/security`
When серверные пакеты (`cmd/control-plane`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/git`, `internal/sources/confluence`) выполняют маскирование PII, fail-closed сканирование секретов или извлечение Markdown TOC, они SHALL использовать пакет `internal/security` и SHALL NOT импортировать `internal/harness`.

#### Scenario: Граф зависимостей серверных пакетов не содержит `internal/harness`
- **GIVEN** вынесенный пакет `internal/security` с `Scanner`, `NewScanner` и `ExtractMarkdownTOC`
- **WHEN** выполняется проверка `go list` и `go test -race` по `internal/security`, `internal/harness`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/...`
- **THEN** ни один из серверных пакетов не импортирует `internal/harness`, а все тесты сканирования секретов, PII и интеграций проходят без ошибок
