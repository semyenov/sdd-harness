---
wave: 1
depends_on: []
owned_paths:
  - cmd/ctx/source_cmd.go
  - internal/api/server.go
  - internal/ctxclient/doctor.go
  - internal/ctxclient/setup.go
  - internal/ctxclient/upgrade.go
  - internal/ctxclient/checkpoint.go
  - internal/ctxclient/agent_ops.go
  - openspec/architecture.yaml
---
# Proposal: Дочистка остатков ребрендинга CTX / CTX Hub / CTX Daemon (finish-ctx-rebrand-leftovers)

## Why

После ребрендинга `rebrand-ui-cli-to-ctx` (`dd9ab97`) и параллельного добавления `ctx source` в нескольких пользовательских строках CLI, `ctx doctor`, OpenAPI-описании `ctx-serve` и описаниях компонентов `openspec/architecture.yaml` остались старые названия `control-plane`, `SDD Harness` и `harnessd`.

## What Changes

1. `cmd/ctx/source_cmd.go`: заменить `control-plane` -> `CTX Hub` в help-описаниях `ctx source attach`.
2. `internal/api/server.go`: обновить OpenAPI title/description на `CTX Hub` (`CTX Hub API` / `Shared Team Context Hub (CTX Hub)`).
3. `internal/ctxclient/` (`doctor.go`, `setup.go`, `upgrade.go`, `checkpoint.go`, `agent_ops.go`): обновить пользовательские подсказки, сообщения об ошибках и systemd `Description` с `control-plane` / `SDD Harness` на `CTX Hub` / `CTX Daemon`.
4. `openspec/architecture.yaml`: обновить описания C3-компонентов (`cmd-ctx-serve`, `ctxclient`, `harness`, `hookwire`) с `control-plane` / `harnessd` / `harness-hook` на `CTX Hub` / `CTX Daemon` / `CTX Hook` (без изменения `id` компонентов, `packages`, `go.mod` и env-переменных).

## Impact

- 100% консистентный бренд `CTX` / `CTX Hub` / `CTX Daemon` / `CTX Hook` во всех видимых пользователю текстах CLI, OpenAPI и C3/C4-диаграммах без ломающих изменений Go-модуля и wire-контрактов.
