# Tasks: ctx-agent-search-semantic-flags

- [x] 1. Обновить `cmd/ctx/agent_cmd.go`: перевести `AgentCmd.Search` на `SearchCmd` (с поддержкой `--mode`, `--target-uri`, `--min-score` через `SearchWithOptions`) и удалить дублирующий `AgentSearchCmd`.
- [x] 2. Добавить автотест в `cmd/ctx/main_test.go`, проверяющий проброс `--mode`, `--target-uri`, `--min-score` и дефолт `mode=hybrid` для `ctx agent search`, и прогнать `go test -race ./cmd/ctx -run TestCLIAgentSearch`.
