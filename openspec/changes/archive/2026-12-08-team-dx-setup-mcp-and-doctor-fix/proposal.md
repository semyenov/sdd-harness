---
wave: 1
depends_on: []
owned_paths:
  - internal/ctxclient/setup.go
  - internal/ctxclient/setup_test.go
  - cmd/ctx/setup_cmd.go
  - cmd/ctx/init_cmd.go
  - cmd/ctx/auth_doctor_cmd.go
---

# Proposal: Автонастройка MCP в `ctx setup`, `--token-stdin`, `ctx init --local` и `ctx doctor --fix` (`team-dx-setup-mcp-and-doctor-fix`)

## Why

1. `ctx setup` устанавливает skills, правила Codex и сервис `ctx daemon`, но разработчику все еще нужно вручную прописывать MCP-сервер `sdd-control-plane` (`<url>/mcp`) в `~/.gemini/config/mcp_config.json` и `~/.codex/config.toml`, а передача `--token` в аргументах CLI оставляет токен в истории терминала.
2. В командных репозиториях, где еще не все используют SDD, добавление `.agents/hooks.json` и `.codex/hooks.json` засоряет `git status` / PR.
3. `ctx doctor` только диагностирует проблемы, но не чинит типовые сбои автоматически (устаревшие skills, зависшие 0-байтные `index.lock`, остановленный `ctx daemon`, новая версия на сервере).

## What Changes

1. **`ctx setup` + `SetupWorkstation` (`internal/ctxclient/setup.go`, `cmd/ctx/setup_cmd.go`):**
   - Добавить `--token-stdin` (безопасное чтение токена из stdin без попадания в историю шелла).
   - Идемпотентно настраивать MCP-сервер `sdd-control-plane` (`<url>/mcp`) в `~/.gemini/config/mcp_config.json` (сохраняя существующие MCP-серверы пользователя) и в `~/.codex/config.toml` (маркированный управляемый блок без затирания остальных настроек).
2. **`ctx init --local` (`internal/ctxclient/setup.go`, `cmd/ctx/init_cmd.go`):**
   - При флаге `--local` идемпотентно добавлять `.agents/hooks.json` и `.codex/hooks.json` в `.git/info/exclude`, чтобы хуки работали локально без загрязнения `git status`.
3. **`ctx doctor --fix` (`cmd/ctx/auth_doctor_cmd.go`, `internal/ctxclient/setup.go`):**
   - Добавить флаг `--fix` в `ctx doctor`: обновляет встроенные skills, очищает зависшие 0-байтные `.git/**/index.lock` старше 10 минут, перезапускает `ctx daemon` при недоступном сокете.
   - Показывать подсказку `ctx upgrade`, если `/api/v1/version` на сервере новее локального `Version`.

## Impact

- `internal/ctxclient/setup.go`, `internal/ctxclient/setup_test.go`
- `cmd/ctx/setup_cmd.go`, `cmd/ctx/init_cmd.go`, `cmd/ctx/auth_doctor_cmd.go`
