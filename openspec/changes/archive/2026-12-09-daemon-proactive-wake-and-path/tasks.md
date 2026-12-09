# Tasks: daemon-proactive-wake-and-path

- [x] 1. Добавить `buildDaemonServicePath`, `resolveCodexBinary` и генерацию `PATH` + `SDD_WAKE_CODEX_RESUME`/`SDD_WAKE_CODEX_BIN` в `internal/ctxclient/setup.go` для `darwin` и `linux`.
- [x] 2. Обновить `install-local` в `Makefile`: добавить `EnvironmentVariables` (`PATH`, `SDD_WAKE_CODEX_RESUME`, `SDD_WAKE_CODEX_BIN`) в LaunchAgent и `bootout` дублирующего `io.sdd-harness.ctx-daemon`.
- [x] 3. Добавить тесты в `internal/ctxclient/setup_test.go` и прогнать `go vet ./...`, `go test -race ./internal/ctxclient/...`, `ctx agent arch check` и `ctx agent spec validate`.
