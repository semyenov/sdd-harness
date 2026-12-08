# Design: `ctx-setup-init-and-upgrade`

## Architecture

1. **Единый источник истины для skills (`embed_skills.go`)**:
   - `//go:embed all:.agents/skills/sdd-harness/*.md` в корневом пакете `sddharness` отдает `fs.FS` (`EmbeddedSkillFS()`) и детерминированный SHA-256 (`EmbeddedSkillSHA256()`).
   - Никакой копии markdown-файлов внутри `internal/`.

2. **`SetupWorkstation` (`internal/ctxclient/setup.go`)**:
   - Пишет файлы навыка в `~/.gemini/config/skills/sdd-harness`, `~/.codex/skills/sdd-harness`, `~/.pi-go/skills/sdd-harness` (если путь ранее был симлинком, аккуратно заменяет каталогом только при `--force` или если это управляемая установка).
   - Пишет `~/.codex/rules/sdd-harness.rules` с `prefix_rule(pattern=["ctx", "agent"], decision="allow")`.
   - Генерирует LaunchAgent plist (macOS) или systemd user unit (Linux) на `<ctxBin> daemon run` без хранения секретов в файле сервиса.

3. **`InitRepoHooks` (`internal/ctxclient/setup.go`)**:
   - Генерирует `.agents/hooks.json` (для `agy`: `SessionStart`, `PreInvocation`, `PreToolUse`, `PostToolUse`, `Stop`) и `.codex/hooks.json` (для `codex`) с переносимой командой `ctx hook --agent=<dialect> --event=<event>` (без абсолютных путей домашнего каталога).

4. **`UpgradeBinary` (`internal/ctxclient/upgrade.go`)**:
   - Определяет `runtime.GOOS` и `runtime.GOARCH`.
   - Загружает `checksums.txt` и `ctx-{os}-{arch}` с `{baseURL}/downloads/...` (или `--release-url`).
   - Вычисляет SHA-256 скачанного файла и сравнивает с `checksums.txt`; при несовпадении удаляет временный файл и возвращает ошибку (fail-closed).
   - Атомарно заменяет бинарник (`os.Rename` в том же каталоге с правами `0755`).

## Verification Strategy

- `go test -race -count=1 ./internal/ctxclient/...`
- `go test -count=1 ./cmd/ctx/...`
- `go build ./... && go vet ./...`
- `ctx agent spec validate --dir <wt> --change ctx-setup-init-and-upgrade`
