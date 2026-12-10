# Tasks: cli-atomic-checkpoint-and-finish

- [x] 1. Добавить алиас `--wait-timeout` (дефолт `2h`) для `--wait` в `AgentCheckpointCreateCmd` (`cmd/ctx/agent_checkpoint.go`).
- [x] 2. Добавить опциональный флаг `--auto-snapshot` и проверку взаимоисключимости с `--snapshot` в `AgentFinishCmd` (`cmd/ctx/agent_cmd.go`).
- [x] 3. Добавить unit-тесты для `--wait`/`--wait-timeout` и `--auto-snapshot` в `cmd/ctx/agent_atomic_checkpoint_finish_test.go`.
- [x] 4. Выполнить `go vet ./cmd/ctx/...` и `GIT_CONFIG_GLOBAL=/dev/null go test -race ./cmd/ctx/...`.
