# Design: `team-dx-setup-mcp-and-doctor-fix`

## Architecture

1. **Идемпотентная настройка MCP (`configureMCPClients` в `internal/ctxclient/setup.go`)**:
   - Для `agy`: читает `~/.gemini/config/mcp_config.json` (если есть) как `map[string]any`, гарантирует ключ `mcpServers["sdd-control-plane"] = {"serverUrl": url + "/mcp", ...}` (не трогая остальные серверы) и записывает обратно с правами `0600`.
   - Для `codex`: читает `~/.codex/config.toml`, заменяет или добавляет управляемый блок `# BEGIN sdd-harness-mcp` ... `# END sdd-harness-mcp` с `[mcp_servers.sdd-control-plane]` (`url = "<url>/mcp"`).
2. **`ctx init --local`**:
   - Разрешает путь к `.git/info/exclude` (через `git rev-parse --git-common-dir` или `.git/info/exclude`) и идемпотентно добавляет строки `.agents/hooks.json` и `.codex/hooks.json`, если их там еще нет.
3. **`ctx doctor --fix` (`CleanStaleGitLocks` + skills + daemon)**:
   - `CleanStaleGitLocks(repoDir, minAge)` находит только 0-байтные `index.lock` старше `minAge` (по умолчанию 10 минут) в `.git/` и `.git/worktrees/*/` и удаляет их.
   - Переустанавливает встроенные skills, при необходимости дергает перезапуск `ctx daemon`, и сверяет `/api/v1/version` с локальным `Version`.

## Verification Strategy

- `go test -race -count=1 ./internal/ctxclient/...`
- `go test -count=1 ./cmd/ctx/...`
- `go build ./... && go vet ./...`
