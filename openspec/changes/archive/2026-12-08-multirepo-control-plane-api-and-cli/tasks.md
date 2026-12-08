# Tasks: multirepo-control-plane-api-and-cli

- [x] 1. Реализовать Huma v2 эндпоинты `POST /api/v1/repos/register`, `GET /api/v1/repos`, `GET /api/v1/architecture/graph` в `internal/api/repos_api.go` и зарегистрировать в `internal/api/server.go`
- [x] 2. Реализовать клиент `internal/ctxclient/repos.go` и CLI `ctx agent repo sync|list|graph` в `cmd/ctx/repo_cmd.go` / `cmd/ctx/agent_cmd.go`
- [x] 3. Добавить тесты `internal/api/repos_api_test.go` и прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/api/...`, `go test ./cmd/ctx/...`
