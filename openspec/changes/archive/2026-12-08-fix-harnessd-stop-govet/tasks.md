# Tasks: fix-harnessd-stop-govet

- [x] 1. Обновить `scripts/launch-harnessd-local.sh`: добавить стандартные каталоги тулчейна (`/opt/homebrew/bin`, `/usr/local/go/bin`, `/usr/local/bin`, `$HOME/go/bin`, `$HOME/.local/bin`) в `PATH` перед `exec "$HARNESSD_BIN"`.
- [x] 2. Обновить `internal/harness/stop_gate.go`: сохранять `err.Error()` в `CheckResult.Output`, когда `cmd.Run()` завершился ошибкой с пустым stdout/stderr.
- [x] 3. Добавить юнит-тест в `internal/harness/` для `RunChecks` при отсутствующем бинарнике и прогнать `go test -race ./internal/harness/...` и `go vet ./...`.
