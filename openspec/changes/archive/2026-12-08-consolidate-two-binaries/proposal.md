---
wave: 1
depends_on: []
owned_paths:
  - cmd/ctx-serve/
  - deploy/docker/
  - Makefile
  - AGENTS.md
  - openspec/architecture.yaml
---

# Proposal: Консолидация 4 бинарников в 2 (`ctx` и `ctx-serve`) и раздача инсталлятора (`consolidate-two-binaries`)

## Why

Сейчас проект собирает 4 отдельных бинарника (`ctx`, `harnessd`, `harness-hook`, `control-plane`) + bash-обертку `scripts/launch-harnessd-local.sh`. Для установки каждому разработчику приходится ставить Go 1.26+, клонировать `sdd-harness` и запускать `make install-local`. Объединение клиентской части в один бинарник `ctx`, а серверной в `ctx-serve` радикально упрощает поставку, обновление и эксплуатацию команды.

## What Changes

1. **Единый клиентский бинарник `ctx` (`cmd/ctx/`):**
   - Добавить `cmd/ctx/hook_cmd.go`: ранний fast-path до `kong.Parse` (`ctx hook --agent=agy|codex|pigo --event=...`) с бюджетом запуска `<25 ms` (вместо отдельного `cmd/harness-hook`).
   - Добавить `cmd/ctx/daemon_cmd.go`: подкоманда `ctx daemon run|start|stop|status|logs` (вместо отдельного `cmd/harnessd`), где `ctx daemon run` автоматически подхватывает `CONTROL_PLANE_URL` и токен активного профиля из `~/.config/sdd-harness/config.json`, если переменные окружения не заданы.
   - Добавить BusyBox-совместимую диспетчеризацию по `filepath.Base(os.Args[0])`: вызов через симлинк `harness-hook` запускает `hook`, а `harnessd` — `daemon run`, обеспечивая 100% обратную совместимость со старыми хуками и скриптами.
   - Добавить `-ldflags` переменную `Version` (`ctx --version` / `ctx version`).
2. **Единый серверный бинарник `ctx-serve` (`cmd/ctx-serve/`):**
   - Переместить `cmd/control-plane/` -> `cmd/ctx-serve/` (сохраняя все функции Huma v2, SSE, Web UI, MCP, River, Goose, OpenViking).
   - Добавить эндпоинты поставки для закрытого контура:
     - `GET /api/v1/version` (версия сервера и доступные платформы в `CTX_DOWNLOADS_DIR`).
     - `GET /install.sh` (чистый POSIX-скрипт установки 1 бинарника `ctx` в `~/.local/bin/ctx` с проверкой SHA-256).
     - `GET /downloads/{file}` (безопасная раздача `ctx-{os}-{arch}` и `checksums.txt` из `CTX_DOWNLOADS_DIR` без path traversal).
3. **Сборка, Docker, инварианты:**
   - Удалить `cmd/harnessd/`, `cmd/harness-hook/`, `cmd/control-plane/` и `scripts/launch-harnessd-local.sh`.
   - Обновить `deploy/docker/` (`Dockerfile.control-plane*`, `Dockerfile.agent-host`, `docker-compose*.yml`) на бинарники `ctx` и `ctx-serve`.
   - Обновить `Makefile`: `build` собирает `bin/ctx` и `bin/ctx-serve`; добавить `release` (кросс-компиляция `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64` + `checksums.txt`); обновить `install-local` (симлинки `ctx`, `harness-hook -> ctx`, `harnessd -> ctx`, LaunchAgent на `ctx daemon run`).
   - Обновить `AGENTS.md` и `openspec/architecture.yaml` под новую модель 2 бинарников (`cmd-ctx`, `cmd-ctx-serve`, бюджет хука `<25 ms`).

## Impact

- `cmd/ctx/` (`main.go`, `hook_cmd.go`, `daemon_cmd.go`, `hook_daemon_test.go`)
- `cmd/ctx-serve/` (перенос из `cmd/control-plane/` + `downloads.go`, `downloads_test.go`)
- Удаление `cmd/harnessd/`, `cmd/harness-hook/`, `cmd/control-plane/`, `scripts/launch-harnessd-local.sh`
- `deploy/docker/*`, `Makefile`, `AGENTS.md`, `openspec/architecture.yaml`
