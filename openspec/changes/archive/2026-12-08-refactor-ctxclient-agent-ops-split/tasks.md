# Tasks: refactor-ctxclient-agent-ops-split

- [x] 1. Вынести валидацию путей/симлинков в `internal/ctxclient/agent_finish_paths.go`, staging/commit/rollback в `internal/ctxclient/agent_finish_commit.go`, семантическое слияние OpenSpec в `internal/ctxclient/agent_finish_merge.go`, оставив оркестрацию и задачи в `internal/ctxclient/agent_ops.go`
- [x] 2. Прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/ctxclient/...` и `ctx agent spec validate`
