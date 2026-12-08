# Proposal: Исправление `PATH` для LaunchAgent `harnessd` и диагностики `RunChecks` (`fix-harnessd-stop-govet`)

## Why

На macOS демон `harnessd`, запущенный через `LaunchAgent` (`scripts/launch-harnessd-local.sh`), наследует минимальный `PATH=/usr/bin:/bin:/usr/sbin:/sbin` без `/opt/homebrew/bin` и `/usr/local/go/bin`. В результате Stop-хук `go-vet` (`["go", "vet", "./..."]`) всегда падает на `LookPath` с `exec: "go": executable file not found in $PATH`. Кроме того, `RunChecks` в `internal/harness/stop_gate.go` отбрасывает `err.Error()`, если stdout/stderr пусты, из-за чего агент получает неинформативное `check "go-vet" failed (exit 1):` с пустым выводом.

## What Changes

- В `scripts/launch-harnessd-local.sh`: перед `exec "$HARNESSD_BIN"` добавлять существующие каталоги тулчейна (`/opt/homebrew/bin`, `/usr/local/go/bin`, `/usr/local/bin`, `$HOME/go/bin`, `$HOME/.local/bin`) в `PATH` (без дублирования) и экспортировать `PATH`.
- В `internal/harness/stop_gate.go`: в `RunChecks` при `err != nil && outStr == ""` записывать `err.Error()` в `CheckResult.Output`, чтобы ошибки запуска (`exec.ErrNotFound`, таймаут, `EACCES`) были видны в сообщении Stop-хука.
- Добавить юнит-тест в `internal/harness/stop_gate_test.go` (или существующий тест `internal/harness/`), проверяющий, что `RunChecks` сохраняет текст ошибки в `Output`, когда бинарник не найден в `PATH`.

## Non-Goals

- Изменение набора проверок в `.harness/checks.json` или логики детерминированного Stop-gate.
