# Capability: daemon-self-heal-and-doctor-fix

## ADDED Requirements

### Requirement: Single-writer lumberjack logging when daemon stdout targets daemon.log
When `newDaemonLogger` in `cmd/ctx/daemon_cmd.go` initializes the JSON `slog.Logger` for `ctx daemon`, it SHALL compare `os.Stdout` and `ctxpaths.DaemonLogPath()` using `os.Stat` and `os.SameFile`.
If `os.Stdout` targets the same underlying file as `ctxpaths.DaemonLogPath()` (for example when launched by LaunchAgent, `ctx doctor --fix`, `ctx hook`, or `ctx chat`), `newDaemonLogger` MUST route `slog` output exclusively to the `lumberjack.Logger` rotator and MUST NOT wrap it in `io.MultiWriter(os.Stdout, rotator)`, preventing duplicate or interleaved JSON lines and unrotated file descriptor leaks after log rotation.
When `os.Stdout` points to a distinct target (such as an interactive foreground terminal, pipe, or container stdout), `newDaemonLogger` SHALL continue writing to both `os.Stdout` and `lumberjack.Logger` via `io.MultiWriter`.

#### Scenario: Daemon stdout redirected to daemon.log writes each log line once via lumberjack only
- **GIVEN** a hermetic `CTX_HOME` where the daemon `stdout` file descriptor is opened on `ctxpaths.DaemonLogPath()`
- **WHEN** `newDaemonLogger` initializes the logger and logs one structured JSON record
- **THEN** `daemon.log` contains exactly 1 JSON line for that record with no duplicate or interleaved output
- **AND** writes pass exclusively through `lumberjack.Logger` so log rotation does not leave `stdout` writing to an unrotated file descriptor

#### Scenario: Daemon stdout pointing to a separate pipe or terminal writes to both stdout and daemon.log
- **GIVEN** a hermetic `CTX_HOME` where `stdout` is a separate file or pipe distinct from `ctxpaths.DaemonLogPath()`
- **WHEN** `newDaemonLogger` initializes the logger and logs one structured JSON record
- **THEN** the JSON record appears once in `stdout` and once in `daemon.log`
