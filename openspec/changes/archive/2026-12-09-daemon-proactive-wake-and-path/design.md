# Design: Безопасная передача PATH и проактивного wake Codex в CTX Daemon

## Архитектура

`writeDaemonServiceFile(homeDir, goos, ctxBin string)` использует две чистые вспомогательные функции:

1. `buildDaemonServicePath(homeDir, goos string) string`:
   - Собирает дедуплицированный список каталогов: `filepath.Join(homeDir, ".local", "bin")`, `/opt/homebrew/bin` (только для `darwin`), `/usr/local/bin`, `/usr/bin`, `/bin`.
2. `resolveCodexBinary(homeDir, goos string) string`:
   - Сначала проверяет `filepath.Join(homeDir, ".local", "bin", "codex")`, затем `exec.LookPath("codex")`, затем стандартные пути (`/opt/homebrew/bin/codex` на `darwin`, `/usr/local/bin/codex`), проверяя, что путь указывает на исполняемый файл (не каталог).
   - Значения экранируются при вставке в XML plist (`xmlEscape`) и systemd unit.

## Инварианты безопасности

- В LaunchAgent plist и systemd unit попадают только `PATH`, `SDD_WAKE_CODEX_RESUME=1` и `SDD_WAKE_CODEX_BIN` (ни одного токена, пароля или URL-учетных данных).
- `CodexResumeWakeDriver` продолжает запускать `codex exec resume <sid> <hint>` через `os/exec` без shell и с `sanitizedChildEnv(os.Environ())`.
- В `Makefile` (`install-local`) перед bootstrap `io.sdd-harness.harnessd` выгружается `io.sdd-harness.ctx-daemon`, исключая гонку двух демонов за один Unix-сокет.
