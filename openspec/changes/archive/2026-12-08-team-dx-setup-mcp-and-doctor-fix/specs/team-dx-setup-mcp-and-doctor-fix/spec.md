# Capability: team-dx-setup-mcp-and-doctor-fix

## ADDED Requirements

### Requirement: Идемпотентная автонастройка MCP в `ctx setup` и безопасный ввод токена `--token-stdin`
When разработчик запускает `ctx setup` с указанием `--url`, `SetupWorkstation` SHALL идемпотентно настроить `sdd-control-plane` в `~/.gemini/config/mcp_config.json` (сохраняя остальные серверы) и `~/.codex/config.toml` (управляемый блок), а `--token-stdin` SHALL считывать токен из stdin.

#### Scenario: `SetupWorkstation` сохраняет существующие MCP-серверы и добавляет `sdd-control-plane`
- **GIVEN** `~/.gemini/config/mcp_config.json` с существующим сервером `openviking`
- **WHEN** вызывается `SetupWorkstation` с `URL = "http://127.0.0.1:8799"`
- **THEN** в `mcp_config.json` присутствуют оба сервера (`openviking` и `sdd-control-plane`), а в `~/.codex/config.toml` записан управляемый блок `[mcp_servers.sdd-control-plane]`

### Requirement: Локальный режим `ctx init --local` и автопочинка `ctx doctor --fix`
When вызывается `ctx init --local`, система SHALL идемпотентно добавить `.agents/hooks.json` и `.codex/hooks.json` в `.git/info/exclude`; when вызывается `CleanStaleGitLocks`, система SHALL удалять только 0-байтные `index.lock` старше заданного порога, не трогая свежие или непустые файлы.

#### Scenario: `InitRepoHooks` с `LocalOnly=true` обновляет `.git/info/exclude`, а `CleanStaleGitLocks` удаляет только старые пустые lock-файлы
- **GIVEN** временный git-репозиторий с одним старым 0-байтным `index.lock` и одним свежим `index.lock`
- **WHEN** вызываются `InitRepoHooks(..., LocalOnly: true)` и `CleanStaleGitLocks(repo, 10*time.Minute)`
- **THEN** `.git/info/exclude` содержит `.agents/hooks.json` и `.codex/hooks.json` без дублей, старый пустой lock удален, а свежий не тронут
