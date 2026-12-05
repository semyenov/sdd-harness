# Задачи: simplify-human-ctx-cli

- [x] Добавить `PendingProposals` в `internal/ctxclient/brief.go` и экспортировать `ResolveActiveChangeName` в `internal/ctxclient/agent_ops.go`
- [x] Реализовать человеческие команды `ctx go [agent]`, `ctx done [change]` (алиас `finish`), `ctx approve [target]`, `ctx reject <id> [reason]`, `ctx web` в `cmd/ctx/human_cmd.go`
- [x] Обновить `ctx status`, `ctx sync`, `ctx search`, короткие флаги `-o`/`-r`, скрытие plumbing-команд и краткую справку в `cmd/ctx/main.go`
- [x] Расширить `PolicyEngine` в `internal/harness/policy.go` для блокировки `ctx approve`, `ctx reject`, `ctx web` и `ctx start ... -o` у агентов
- [x] Обновить и добавить тесты в `cmd/ctx/main_test.go`, `cmd/ctx/tui_routing_test.go`, `internal/harness/harness_test.go` и прогнать `make check` + `go test -race -count=1 ./cmd/harness-hook/...`
