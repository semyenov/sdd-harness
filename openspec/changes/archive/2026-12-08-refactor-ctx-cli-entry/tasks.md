# Tasks: refactor-ctx-cli-entry

- [x] 1. Разделить `cmd/ctx/main.go` на `main.go`, `core_cmd.go`, `spec_proposal_cmd.go` и `worktree_audit_cmd.go` без изменения логики и сигнатур
- [x] 2. Прогнать `go build ./...`, `go vet ./...`, `go test -count=1 ./cmd/ctx/...` и `ctx agent spec validate`
