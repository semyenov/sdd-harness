---
wave: 1
depends_on: []
owned_paths:
  - embed_skills.go
  - internal/ctxclient/
---

# Proposal: Встроенные skills, автономная установка `ctx setup`, переносимый `ctx init` и самообновление `ctx upgrade` (`ctx-setup-init-and-upgrade`)

## Why

Чтобы новый разработчик команды мог начать работу за 30 секунд с одного бинарника `ctx` без клонирования `sdd-harness` и без Go, бинарник должен сам содержать актуальный навык `sdd-harness`, уметь настраивать рабочую станцию (`ctx setup`), инициализировать переносимые хуки в любом репозитории (`ctx init`) и безопасно обновляться по SHA-256 (`ctx upgrade`).

## What Changes

1. **Встроенный навык `sdd-harness` (`embed_skills.go` + `internal/ctxclient/setup.go`):**
   - Добавить `embed_skills.go` в корне модуля (`package sddharness`, `//go:embed all:.agents/skills/sdd-harness/*.md`) — единый источник истины без дублирования файлов.
   - Реализовать `InstallEmbeddedSkills(homeDir)` с записью версионного файла `.sdd-skill-sha256` в `~/.gemini/config/skills/sdd-harness`, `~/.codex/skills/sdd-harness`, `~/.pi-go/skills/sdd-harness` и генерацией `~/.codex/rules/sdd-harness.rules`.
2. **`ctx setup` (`cmd/ctx/setup_cmd.go` + `internal/ctxclient/setup.go`):**
   - Сохраняет профиль подключения (`--url`, `--token`) в `~/.config/sdd-harness/config.json` (права `0600`).
   - Распаковывает встроенные skills и правила Codex.
   - Устанавливает пользовательский сервис локального демона (`ctx daemon run`): LaunchAgent (`~/Library/LaunchAgents/io.sdd-harness.ctx-daemon.plist`) на macOS или `systemd --user` (`~/.config/systemd/user/ctx-daemon.service`) на Linux — без bash-оберток и без токенов в plist/unit.
   - Проверяет `PATH` и выводит статус среды.
3. **`ctx init` (`cmd/ctx/init_cmd.go` + `internal/ctxclient/setup.go`):**
   - Инициализирует переносимые `.agents/hooks.json` и `.codex/hooks.json` в любом репозитории команды с командой `ctx hook --agent=agy|codex --event=...` (без захардкоженных личных путей `/Users/...`).
   - Опционально (`--arch`) генерирует `openspec/architecture.yaml`.
4. **`ctx upgrade` (`cmd/ctx/upgrade_cmd.go` + `internal/ctxclient/upgrade.go`):**
   - Проверяет актуальную версию (через `ctx-serve` `GET /api/v1/version` или `--release-url`), скачивает `ctx-{os}-{arch}` и `checksums.txt`, строго верифицирует SHA-256 (fail-closed), атомарно заменяет текущий бинарник и пересинхронизирует встроенные skills.

## Impact

- `embed_skills.go` (новый файл в корне модуля)
- `internal/ctxclient/setup.go`, `internal/ctxclient/upgrade.go`, `internal/ctxclient/setup_test.go`
- `cmd/ctx/setup_cmd.go`, `cmd/ctx/init_cmd.go`, `cmd/ctx/upgrade_cmd.go`
