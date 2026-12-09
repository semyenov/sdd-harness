# Capability: daemon-proactive-wake-and-path

## ADDED Requirements

### Requirement: Сервис CTX Daemon получает корректный PATH и проактивный Codex wake
`SetupWorkstation` (`writeDaemonServiceFile`) and `Makefile` `install-local` SHALL configure the local `CTX Daemon` service definition (`darwin` LaunchAgent plist and `linux` systemd user unit) with a safe non-secret `PATH` including `$HOME/.local/bin` and `/opt/homebrew/bin` (on macOS) / `/usr/local/bin`, and when a `codex` executable is present SHALL set `SDD_WAKE_CODEX_RESUME=1` and `SDD_WAKE_CODEX_BIN=<resolved path>` so idle Codex sessions wake proactively on `peer_consult` and decision events without embedding any tokens or secrets in service files.

#### Scenario: LaunchAgent и systemd unit содержат PATH и SDD_WAKE_CODEX_RESUME при наличии codex и не содержат токенов
- **GIVEN** рабочая станция `darwin` или `linux` с исполняемым файлом `codex` в `$HOME/.local/bin/codex` и переданным токеном `secret-test-token-123`
- **WHEN** выполняется `SetupWorkstation`
- **THEN** сгенерированный файл сервиса содержит `PATH` с `$HOME/.local/bin`, включает `SDD_WAKE_CODEX_RESUME` (`1`) и `SDD_WAKE_CODEX_BIN` с путем к `codex`, и НЕ содержит строку `secret-test-token-123`.
