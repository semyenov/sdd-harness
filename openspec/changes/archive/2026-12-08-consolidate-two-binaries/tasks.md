# Tasks: consolidate-two-binaries

- [x] 1. Встроить `ctx hook` (fast-path до Kong), `ctx daemon (run|status|stop)` и BusyBox `argv[0]` совместимость (`harness-hook`, `harnessd`) в `cmd/ctx/`, удалить `cmd/harnessd/`, `cmd/harness-hook/` и `scripts/launch-harnessd-local.sh`
- [x] 2. Перенести `cmd/control-plane/` в `cmd/ctx-serve/` и добавить эндпоинты `GET /api/v1/version`, `GET /install.sh` и `GET /downloads/{file}` с защитой от path traversal
- [x] 3. Обновить `deploy/docker/*`, `Makefile` (`build`, `release` для `ctx` и `ctx-serve` + `checksums.txt`, `install-local`), добавить `.github/workflows/release.yml`, обновить `AGENTS.md` и `openspec/architecture.yaml`; добавить тесты и прогнать `go build ./...`, `go vet ./...`, `go test -race ./cmd/ctx/... ./cmd/ctx-serve/... ./internal/openspec/...`
