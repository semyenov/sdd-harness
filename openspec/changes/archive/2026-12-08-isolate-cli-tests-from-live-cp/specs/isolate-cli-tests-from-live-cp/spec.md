# Capability: isolate-cli-tests-from-live-cp

## ADDED Requirements

### Requirement: Изоляция тестовых пакетов `cmd/ctx` и `internal/ctxclient` от живого `control-plane`
When запускаются автоматические тесты `go test ./cmd/ctx/...` или `go test ./internal/ctxclient/...`, тестовая среда SHALL изолировать `HOME`, `XDG_CONFIG_HOME`, переменные токенов и `SDD_CONTROL_PLANE_URL` так, чтобы тесты не могли обращаться к локальному `control-plane` (`127.0.0.1:8799`) или конфигу пользователя.

#### Scenario: Прогон тестов CLI и `ctxclient` не создает задач в живом `control-plane`
- **GIVEN** запущенный локальный `control-plane` на `http://127.0.0.1:8799` и `TestMain` в `cmd/ctx` и `internal/ctxclient`
- **WHEN** выполняется `go test -count=1 ./cmd/ctx/... ./internal/ctxclient/...`
- **THEN** все тесты проходят, а `SDD_CONTROL_PLANE_URL` по умолчанию в тестах не указывает на `127.0.0.1:8799` и в живом `control-plane` не появляется новых задач
