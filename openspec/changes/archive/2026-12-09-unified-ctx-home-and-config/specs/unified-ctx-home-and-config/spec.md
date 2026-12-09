# Capability: unified-ctx-home-and-config

## ADDED Requirements

### Requirement: Единый домашний каталог ~/.ctx и leaf-пакет internal/ctxpaths
The system SHALL centralize all user-local CTX paths in a `stdlib_only` leaf package `internal/ctxpaths` rooted at `CTX_HOME` (default `$HOME/.ctx`, directory mode `0700`): `config.yaml`, `credentials.json` (`0600`), `daemon.sock` (falling back to `/tmp/ctx-<uid>.sock` when `len(path) > 100` for macOS `sun_path` safety, preserving `/run/harness/harnessd.sock` in Docker and dial fallback to `/tmp/sdd-harnessd.sock`), `daemon.log`, `state/` (persistent `audit_spool/`, `sse_cursor.json`, `recovery_snapshot.json`), `sources/`, and `owa-cookies.txt`, while honoring explicit legacy env overrides (`SDD_CONFIG_PATH`, `SDD_CREDENTIALS_PATH`, `SDD_HARNESS_SOCK`, `SDD_HARNESS_STATE_DIR`, `SDD_SOURCES_STATE_DIR`, `OWA_COOKIES_PATH`) and transparent read-fallback from legacy `~/.config/sdd-harness/` and `~/.local/state/sdd-harness/sources/`.

#### Scenario: Все пути по умолчанию ведут в ~/.ctx, а длинный HOME безопасно откатывает сокет в /tmp/ctx-<uid>.sock
- **GIVEN** установлен `CTX_HOME` на обычный путь и на путь длиной >100 байт (имитация длинного `$HOME` на macOS)
- **WHEN** вызываются функции `ctxpaths.ConfigPath`, `CredentialsPath`, `StateDir`, `DaemonSocketPath`, `DaemonLogPath`, `SourcesDir`
- **THEN** для обычного пути все файлы и каталоги располагаются внутри `CTX_HOME`, а при длине `CTX_HOME/daemon.sock > 100` байт `DaemonSocketPath` возвращает короткий `/tmp/ctx-<uid>.sock` длиной <=100 байт.

### Requirement: Единый многослойный конфиг на koanf/v2 с атомарной записью renameio/v2 и ротацией лога lumberjack.v2
`ctx` CLI and `ctx daemon` SHALL load unified non-secret configuration via `github.com/knadh/koanf/v2` with precedence `defaults < ~/.ctx/config.yaml (or legacy config.json) < repo .ctx/config.yaml < env < CLI flags`, covering `default_agent`, `control_plane_url`, `worktree_parent_dir`, `actor_id`, `daemon.desktop_notify`, and `daemon.wake.{codex_resume,codex_bin,agy_url,command}`, SHALL persist config/credentials/cursor files atomically with `0600` permissions via `github.com/google/renameio/v2`, and `ctx daemon` SHALL rotate `~/.ctx/daemon.log` via `gopkg.in/natefinch/lumberjack.v2`.

#### Scenario: Многослойный приоритет конфига и отсутствие секретов при сохранении
- **GIVEN** глобальный `~/.ctx/config.yaml` задает `daemon.wake.codex_resume: true` и `control_plane_url: http://global:8799`, а переменная окружения `CONTROL_PLANE_URL` переопределяет URL на `http://env:8799`
- **WHEN** выполняется `ResolveUserConfig` и `SaveUserConfig`
- **THEN** `ResolveUserConfig` возвращает `ControlPlaneURL="http://env:8799"` и `Daemon.Wake.CodexResume=true`, а `SaveUserConfig` атомарно записывает YAML с правами `0600` без токенов и секретов.

### Requirement: Единый переименованный скилл ctx и унификация имен сервисов/правил/MCP
The repository SHALL ship a single canonical agent skill under `.agents/skills/ctx/` (`name: ctx`, embedded via `embed_skills.go`, with a top-level rule requiring every agent response to place user actions, decision links, and terminal commands at the very bottom) and SHALL remove duplicate skills `.agents/skills/openspec-workflow/` and `.agents/skills/sdd-verify/` (preserving unique repo verification rules in `AGENTS.md`). `SetupWorkstation` and `Makefile` `install-local` SHALL install `skills/ctx`, `~/.codex/rules/ctx.rules`, LaunchAgent `io.ctx.daemon` (booting out legacy `io.sdd-harness.*` labels), and MCP server key `ctx` (cleaning up legacy `skills/sdd-harness`, `sdd-harness.rules`, and `sdd-control-plane` MCP entries).

#### Scenario: SetupWorkstation устанавливает скилл ctx, ctx.rules, io.ctx.daemon и MCP ctx без секретов в сервисах
- **GIVEN** рабочая станция `darwin` или `linux` с устаревшим симлинком/каталогом `skills/sdd-harness` и `sdd-harness.rules`
- **WHEN** выполняется `SetupWorkstation`
- **THEN** устанавливается встроенный скилл `skills/ctx`, записываются `~/.codex/rules/ctx.rules`, MCP-сервер `ctx` и сервис `io.ctx.daemon` / `ctx-daemon.service` с логом в `~/.ctx/daemon.log` без токенов, а устаревшие `skills/sdd-harness` и `sdd-harness.rules` очищаются.
