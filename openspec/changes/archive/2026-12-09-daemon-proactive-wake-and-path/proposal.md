---
wave: 1
depends_on: []
owned_paths:
  - Makefile
  - internal/ctxclient/setup.go
  - internal/ctxclient/setup_test.go
---
# Proposal: Проактивное пробуждение Codex и корректный PATH в сервисе CTX Daemon (daemon-proactive-wake-and-path)

## Why

На macOS `launchd` запускает `CTX Daemon` с минимальным системным `PATH` (`/usr/bin:/bin:/usr/sbin:/sbin`), где отсутствуют `/opt/homebrew/bin` и `~/.local/bin`. Кроме того, шаблоны LaunchAgent (`Makefile` `install-local` и `internal/ctxclient/setup.go`) и `systemd` unit не задают `SDD_WAKE_CODEX_RESUME=1` и `SDD_WAKE_CODEX_BIN`.

В результате:
1. Встроенный `CodexResumeWakeDriver` (`codex exec resume <session_id> <hint>`) не активируется, и `idle`-сессии Codex не просыпаются проактивно при входящем `peer_consult` или ответе на чекпоинт.
2. Stop-хуки `CTX Daemon`, вызывающие `go vet` / `git` / `ctx` из Homebrew или `~/.local/bin`, могут падать с `executable file not found in $PATH`.

## What Changes

1. В `internal/ctxclient/setup.go` (`writeDaemonServiceFile`) добавить формирование безопасного `EnvironmentVariables` (macOS LaunchAgent) и `Environment=` (Linux systemd):
   - детерминированный `PATH` с `~/.local/bin`, `/opt/homebrew/bin` (на macOS), `/usr/local/bin`, `/usr/bin`, `/bin`;
   - при обнаружении бинарника `codex` (через `PATH` или стандартные пути) автоматически включать `SDD_WAKE_CODEX_RESUME=1` и `SDD_WAKE_CODEX_BIN=<path>`;
   - строго сохранять инвариант: токены и секреты никогда не записываются в файлы сервисов.
2. В `Makefile` (`install-local`) добавить аналогичный блок `<key>EnvironmentVariables</key>` в `io.sdd-harness.harnessd.plist` и выгружать дублирующий `io.sdd-harness.ctx-daemon` перед запуском, чтобы на хосте не конкурировали два демона.
3. В `internal/ctxclient/setup_test.go` добавить тесты на генерацию `PATH`, `SDD_WAKE_CODEX_RESUME=1`, `SDD_WAKE_CODEX_BIN` и отсутствие секретов в обоих шаблонах (`darwin` и `linux`).
