# Tasks: finish-ctx-rebrand-leftovers

- [x] 1. Обновить пользовательские строки в `cmd/ctx/source_cmd.go`, `internal/api/server.go` и `internal/ctxclient/` (`doctor.go`, `setup.go`, `upgrade.go`, `checkpoint.go`, `agent_ops.go`) на бренд `CTX` / `CTX Hub` / `CTX Daemon`.
- [x] 2. Обновить описания C3-компонентов в `openspec/architecture.yaml` и прогнать `go test ./cmd/ctx/... ./internal/ctxclient/... ./internal/api/...`, `go vet ./...`, `ctx agent arch check`.
