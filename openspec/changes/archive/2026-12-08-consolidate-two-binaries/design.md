# Design: `consolidate-two-binaries`

## Architecture

1. **Multi-call диспетчеризация в `cmd/ctx/main.go`**:
   - В самом начале `main()` (до `kong.Parse`):
     - `base := filepath.Base(os.Args[0])`
     - `if base == "harness-hook"` -> `os.Exit(runHookArgs(os.Args[1:], ...))`
     - `if base == "harnessd"` -> `os.Exit(runDaemonDirect(os.Args[1:]))`
     - `if len(os.Args) > 1 && os.Args[1] == "hook"` -> `os.Exit(runHookArgs(os.Args[2:], ...))`
   - Это гарантирует минимальное время запуска хука без парсинга всего дерева Kong и 100% обратную совместимость со старыми симлинками.
   - В `CLI` struct добавляется `Daemon DaemonCmd` (`run`, `status`, `stop`, `logs`) и `Version VersionCmd` (а `Hook` документируется в help, но перехватывается fast-path).

2. **`ctx daemon run` без bash-оберток**:
   - Читает `SDD_HARNESS_SOCK` (по умолчанию `/tmp/sdd-harnessd.sock` на macOS/Linux, либо `$XDG_RUNTIME_DIR/sdd-harnessd.sock`), `CONTROL_PLANE_URL`, `CONTROL_PLANE_TOKEN`.
   - Если `CONTROL_PLANE_TOKEN` или `CONTROL_PLANE_URL` не заданы в env — автоматически подтягивает их из активного профиля `~/.config/sdd-harness/config.json` (через `ctxclient.ResolveUserConfig` / `AuthStore`) и fallback на локальный `deploy/docker/.env`.

3. **`cmd/ctx-serve/` и раздача бинарников**:
   - `CTX_DOWNLOADS_DIR` (опционально): если задан, `GET /downloads/{file}` отдает строго валидированные имена (`ctx-{os}-{arch}`, `checksums.txt`) без `..`/`/`.
   - `GET /api/v1/version` (публичный read-only): `{"version": Version, "downloads_available": bool, "platforms": [...]}`.
   - `GET /install.sh` (публичный, `text/x-shellscript`): POSIX-скрипт, который определяет OS/ARCH, скачивает `ctx-{os}-{arch}` с текущего `Host`, проверяет SHA-256 по `checksums.txt`, ставит в `~/.local/bin/ctx` и подсказывает запустить `ctx setup --url <origin>`.

## Verification Strategy

- `go build ./... && go vet ./...`
- `go test -race -count=1 ./cmd/ctx/... ./cmd/ctx-serve/... ./internal/openspec/...`
- Проверка C3-архитектуры (`TestCheckArchitectureSddHarness`) с обновленным `openspec/architecture.yaml`
- `ctx agent spec validate --dir <wt> --change consolidate-two-binaries`
