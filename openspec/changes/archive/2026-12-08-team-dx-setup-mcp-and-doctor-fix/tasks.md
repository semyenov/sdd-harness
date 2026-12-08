# Tasks: team-dx-setup-mcp-and-doctor-fix

- [x] 1. Добавить автонастройку MCP (`agy` + `codex`), `ctx init --local` (`.git/info/exclude`) и `CleanStaleGitLocks` в `internal/ctxclient/setup.go`
- [x] 2. Добавить `--token-stdin` в `cmd/ctx/setup_cmd.go`, `--local` в `cmd/ctx/init_cmd.go`, `--fix` и проверку версии сервера в `cmd/ctx/auth_doctor_cmd.go`
- [x] 3. Добавить тесты в `internal/ctxclient/setup_test.go` и прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/ctxclient/...`, `go test ./cmd/ctx/...`
