---
wave: 1
depends_on: []
owned_paths:
  - go.mod
  - go.sum
  - embed_skills.go
  - AGENTS.md
  - .dockerignore
  - Makefile
  - deploy/docker/Dockerfile.agent-host
  - openspec/architecture.yaml
  - .agents/skills/
  - internal/ctxpaths/
  - internal/ctxclient/config.go
  - internal/ctxclient/config_test.go
  - internal/ctxclient/credentials.go
  - internal/ctxclient/setup.go
  - internal/ctxclient/setup_helpers.go
  - internal/ctxclient/setup_test.go
  - internal/ctxclient/doctor.go
  - internal/ctxclient/brief.go
  - internal/ctxclient/chat.go
  - internal/ctxclient/ctxclient_test.go
  - internal/ctxclient/testmain_test.go
  - internal/harness/daemon.go
  - internal/harness/engine_guidance.go
  - internal/harness/recovery_cursor.go
  - internal/sources/localstore/store.go
  - internal/sources/owa/client.go
  - internal/tui/inlinehelper/helper.go
  - cmd/ctx/main.go
  - cmd/ctx/hook_cmd.go
  - cmd/ctx/daemon_cmd.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/apply_cmd.go
  - cmd/ctx/auth_doctor.go
  - cmd/ctx/core_cmd.go
  - cmd/ctx/human_cmd.go
  - cmd/ctx/worktree_audit_cmd.go
  - cmd/ctx/setup_cmd.go
  - cmd/ctx/testmain_test.go
---
# Proposal: Единый каталог ~/.ctx, конфиг config.yaml и единый скилл ctx (unified-ctx-home-and-config)

## Why

1. Локальная конфигурация и рабочие данные `ctx` разбросаны по разным каталогам (`~/.config/sdd-harness/`, `/tmp/sdd-harnessd*` с 14 дубликатами пути сокета и 12 дубликатами `StateDir`, `~/.local/state/sdd-harness/sources/`), а `audit_spool` в `/tmp` теряется после перезагрузки ОС.
2. После ребрендинга в `CTX` локальная обвязка все еще несет старые имена `sdd-harness` / `sdd-control-plane` (скилл `.agents/skills/sdd-harness`, LaunchAgent `io.sdd-harness.harnessd` и `io.sdd-harness.ctx-daemon`, правила `sdd-harness.rules`, MCP-ключ `sdd-control-plane`).
3. В `.agents/skills/` держатся три скилла, из которых два (`openspec-workflow` и `sdd-verify`) дублируют `SKILL.md` и `AGENTS.md` и нигде не используются в `go:embed`; кроме того, в основном скилле нужно закрепить глобальное правило -- всегда выводить блок действий пользователя в самом низу каждого ответа.

## What Changes

1. **Единый `stdlib_only` leaf-пакет `internal/ctxpaths` (и регистрация в `openspec/architecture.yaml`):**
   - Корень `CTX_HOME` (по умолчанию `~/.ctx`, права `0700`): `config.yaml`, `credentials.json` (`0600`), `daemon.sock` (`0600`, fallback `/tmp/ctx-<uid>.sock` при `len > 100` из-за 104-байтного лимита `sun_path` на macOS, сохранение Docker `/run/harness/harnessd.sock` и dial-fallback на `/tmp/sdd-harnessd.sock`), `daemon.log`, `state/` (`audit_spool/`, `sse_cursor.json`, `recovery_snapshot.json`, `last_seq`), `sources/`, `owa-cookies.txt`.
   - Заменить все дублирующиеся дефолты сокета и `StateDir` вызовами `internal/ctxpaths`.
2. **Единый многослойный конфиг на `github.com/knadh/koanf/v2` (`internal/ctxclient/config.go` и `cmd/ctx/daemon_cmd.go`):**
   - Секции `default_agent`, `control_plane_url`, `worktree_parent_dir`, `actor_id`, `daemon.desktop_notify`, `daemon.wake.{codex_resume,codex_bin,agy_url,command}` (секреты строго запрещены в `config.yaml`).
   - Слои: дефолты -> `~/.ctx/config.yaml` (read-fallback `~/.config/sdd-harness/config.json`) -> опциональный `<repo>/.ctx/config.yaml` -> env (`CTX_URL`/`CONTROL_PLANE_URL`, `SDD_*`) -> CLI flags.
3. **Атомарная запись `github.com/google/renameio/v2` и ротация лога `gopkg.in/natefinch/lumberjack.v2`:**
   - `renameio/v2` (`0600` в каталоге `0700`, с проверкой симлинков `os.Lstat`) для `config.yaml`, `credentials.json` и `sse_cursor.json`.
   - `lumberjack.v2` в `slog` демона для ротации `~/.ctx/daemon.log` (`20 MB`, `3` бэкапа, `gzip`).
4. **Единый скилл `ctx` и завершение переименования локальной обвязки:**
   - Переименовать `.agents/skills/sdd-harness/` -> `.agents/skills/ctx/` (`name: ctx`), добавить правило №6 (всегда выносить блок действий пользователя в самый низ ответа) и поправить `--parent`.
   - Удалить дублирующие `.agents/skills/openspec-workflow/` и `.agents/skills/sdd-verify/`, перенеся 3 уникальных правила верификации (`make check`, одноразовый `SDD_TEST_POSTGRES_DSN make test-postgres`, изоляция конфига/worktree в тестах) в `AGENTS.md`.
   - Обновить `embed_skills.go`, `AGENTS.md`, `Makefile`, `.dockerignore`, `deploy/docker/Dockerfile.agent-host`, `internal/ctxclient/setup.go` (устанавливает `skills/ctx` и чистит старую копию/симлинк `skills/sdd-harness`), `internal/harness/engine_guidance.go`.
   - Унифицировать LaunchAgent на единый `io.ctx.daemon` (с выгрузкой legacy `io.sdd-harness.harnessd` и `io.sdd-harness.ctx-daemon`), правила Codex на `ctx.rules` (с очисткой `sdd-harness.rules`) и имя MCP-сервера на `ctx` (с миграцией/очисткой старого ключа `sdd-control-plane` в `mcp_config.json` и `config.toml`).
   - Сохранить `go.mod` module path, `argv[0]` compat (`harness-hook`, `harnessd`) и все legacy env overrides (`SDD_*`, `CONTROL_PLANE_*`).
