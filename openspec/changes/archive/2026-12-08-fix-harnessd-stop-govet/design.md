# Design: Исправление `PATH` для LaunchAgent `harnessd` и диагностики `RunChecks` (`fix-harnessd-stop-govet`)

## Изменения

1. `scripts/launch-harnessd-local.sh`:
   Перед `exec "$HARNESSD_BIN"` дополнить `PATH` стандартными каталогами установки Go/Homebrew/локальных бинарников, если они существуют и еще не присутствуют в `PATH`:
   ```bash
   for dir in /opt/homebrew/bin /usr/local/go/bin /usr/local/bin "$HOME/go/bin" "$HOME/.local/bin"; do
     if [ -d "$dir" ] && [[ ":${PATH:-}:" != *":$dir:"* ]]; then
       PATH="$dir${PATH:+:$PATH}"
     fi
   done
   export PATH
   ```

2. `internal/harness/stop_gate.go`:
   В `RunChecks` после `outStr := strings.TrimSpace(out.String())`:
   ```go
   if err != nil && outStr == "" {
       outStr = err.Error()
   }
   ```
   Также прогнать `outStr` через существующее ограничение длины (если применимо).

## Верификация

- Юнит-тест в `internal/harness/` запускает `RunChecks` с несуществующим бинарником и проверяет `Passed == false`, `ExitCode == 1` и непустой `Output` с текстом ошибки `exec`.
- `go test -race ./internal/harness/...` и `go vet ./...`.
