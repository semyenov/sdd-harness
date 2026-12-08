# Tasks: sync-lease-from-ctx-agent

- [x] 1. Реализовать `SyncWorktreeLeaseState` в `internal/ctxclient/lease_sync.go` и подключить best-effort вызовы в `ctx agent task done`, `ctx agent phase` и `ctx agent checkpoint create`
- [x] 2. Добавить тесты `internal/ctxclient/lease_sync_test.go` и прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/ctxclient/...`, `go test ./cmd/ctx/...`
