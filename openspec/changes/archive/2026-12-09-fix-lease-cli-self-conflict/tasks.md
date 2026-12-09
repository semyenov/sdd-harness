# Tasks: fix-lease-cli-self-conflict

- [x] 1. Обновить `checkWorktreeLeaseConflictLocked` и `CheckAndClaimWorktreeLease` в `internal/harness/leases.go`, чтобы синтетические `ctx-cli-*` и claim-ready `agent` leases того же актора/worktree не блокировали самого агента.
- [x] 2. Добавить тесты в `internal/harness/lease_self_conflict_test.go` и прогнать `go vet ./...`, `go test -race ./internal/harness/...`.
