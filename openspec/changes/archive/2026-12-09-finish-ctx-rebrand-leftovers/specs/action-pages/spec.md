# Specification: action-pages

## ADDED Requirements

### Requirement: Консистентный бренд CTX Hub и CTX Daemon в CLI, doctor, OpenAPI и описаниях C3
Пользовательские строки в `cmd/ctx/source_cmd.go`, `internal/api/server.go`, `internal/ctxclient/` (`doctor.go`, `setup.go`, `upgrade.go`, `checkpoint.go`, `agent_ops.go`) и описания компонентов в `openspec/architecture.yaml` MUST использовать бренд `CTX` / `CTX Hub` / `CTX Daemon` / `CTX Hook` вместо устаревших `SDD Harness`, `control-plane`, `harnessd` и `harness-hook` (без изменения технических идентификаторов, Go-пакетов, env-переменных и wire-контрактов).

#### Scenario: Справка ctx source и OpenAPI используют бренд CTX Hub
- WHEN пользователь открывает справку `ctx source attach --help` или OpenAPI-спецификацию `ctx-serve`
- THEN пользовательские описания содержат `CTX Hub` и не содержат `control-plane` или `SDD Harness`
