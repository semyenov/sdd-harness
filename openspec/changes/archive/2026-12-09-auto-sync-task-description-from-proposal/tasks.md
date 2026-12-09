# Tasks: auto-sync-task-description-from-proposal

- [x] 1. Реализовать `extractTaskSummaryFromProposal` и `syncTaskSummaryFromProposalBestEffort` и подключить их в `PublishCheckpoint` (`internal/ctxclient/checkpoint.go`).
- [x] 2. Добавить unit-тесты в `internal/ctxclient/checkpoint_task_sync_test.go` и прогнать `go test ./internal/ctxclient/...`, `go vet ./...`, `ctx agent arch check`.
