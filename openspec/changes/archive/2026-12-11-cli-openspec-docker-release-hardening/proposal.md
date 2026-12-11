---
owned_paths:
  - internal/ctxclient/workflow.go
  - internal/ctxclient/workflow_test.go
  - internal/ctxclient/openspec_workflow.go
  - internal/ctxclient/lease_sync.go
  - internal/ctxclient/lease_sync_test.go
  - internal/ctxclient/setup.go
  - internal/ctxclient/setup_test.go
  - internal/ctxclient/upgrade.go
  - internal/ctxclient/upgrade_test.go
  - cmd/ctx/apply_cmd.go
  - cmd/ctx/apply_test.go
  - cmd/ctx/agent_close.go
  - cmd/ctx/agent_close_test.go
  - cmd/ctx/upgrade_cmd.go
  - cmd/ctx/upgrade_cmd_test.go
  - embed_skills.go
  - internal/openspec/arch_fitness.go
  - internal/openspec/architecture_test.go
  - internal/openspec/openspec.go
  - internal/openspec/openspec_test.go
  - deploy/docker/docker-compose.local.yml
  - deploy/docker/docker-compose.fast.yml
  - deploy/docker/Dockerfile.control-plane
  - deploy/docker/Dockerfile.control-plane.fast
  - deploy/docker/Dockerfile.control-plane.local
---

# Proposal: Release Hardening для CLI, OpenSpec/C3 и Docker-контуров

## Why

В ходе предрелизного аудита домена CLI, валидатора OpenSpec/C3 и Docker-сборки выявлен набор дефектов P0/P1, нарушающих воспроизводимость и надежность рабочих сценариев:

1. **P0 (`ctx agent start` / `ctx start`):** `StartFeature` передает `slug` фичи в качестве явной `rawCapability` в `ScaffoldOpenSpecChange`, из-за чего пропускается вывод существующей возможности и fallback на `canonical_capabilities` из `openspec/config.yaml`, и валидация нового изменения сразу падает. При откате после `RemoveWorktree` созданная ветка `feat/<slug>` остается в репозитории.
2. **P1 (CLI и skills):**
   - `embed_skills.go` и `InstallEmbeddedSkills` не включают подкаталог `references/` (включая `references/cli-and-ops.md`) во встроенный пакет и не обходят подкаталоги рекурсивно при вычислении SHA-256 и установке.
   - `cmd/ctx/apply_cmd.go` использует устаревший префикс `cmd/control-plane/`, не учитывает пакеты `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/`, `internal/openspec/` (для control-plane), а также `embed_skills.go` и `.agents/skills/ctx/` (для локальной сборки); в режиме `--json` печатает текстовый план и вывод `make` прямо в `stdout`, ломая машинный парсинг.
   - `ctx upgrade` не добавляет расширение `.exe` для `windows`-артефактов и берет `BaseURL` из `cfg.ControlPlaneURL` вместо `cli.effectiveURL()`, игнорируя `--url`, `CONTROL_PLANE_URL` и активный профиль.
   - `ctx agent close` ищет `openspec/changes/<slug>` относительно `c.Repo` вместо корня git-репозитория (`git rev-parse --show-toplevel`) и вызывает `git diff-tree` без `-m --first-parent --root`, теряя список измененных файлов на root- и merge-коммитах.
   - `SyncWorktreeLeaseState` читает несуществующую переменную окружения `SDD_AGENT_SESSION_ID` вместо канонической цепочки `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID`.
3. **P1 (OpenSpec и C3 fitness):**
   - `checkGoC3Boundaries` пропускает импорт корневого пакета модуля (`imp == modPath`, например компонент `embed`), ослабляя проверку `allowed_imports`, а `componentMatchesPkg` не сопоставляет wildcard-паттерн `./...` с подпакетами модуля.
   - `ValidateSpecMarkdown` проверяет наличие `WHEN`/`THEN` через подстроку `strings.Contains`, принимая ложные совпадения вроде `WHENEVER` и `AUTHENTICATE`, а `proposalAllowsNewCapability` не пропускает fenced code blocks в `proposal.md`.
4. **P1 (Docker):**
   - `docker-compose.local.yml` назначает сервису `postgres` конфликтующие сетевые алиасы `sdd-control-plane` и `control-plane` и использует `postgres:18-alpine` вопреки инварианту стека PostgreSQL 17.
   - `Dockerfile.control-plane.local` не устанавливает `git`, `ca-certificates` и `postgresql17-client`, а `Dockerfile.control-plane.fast` не устанавливает `postgresql17-client` и не создает `/var/lib/sdd/backups` с владельцем `sdd:sdd`.
   - `Dockerfile.control-plane` не поддерживает `ARG VERSION=dev` и инъекцию `-X main.Version=${VERSION}` в `-ldflags`.
   - `docker-compose.fast.yml` содержит личные host-маунты (`../../../ri-adapter-bki-formats`, `../../../rint-docs`, `../../../analytics`) и устаревший комментарий `.runtime/linux-bin/control-plane`.

## What Changes

- **Стартовый workflow (`internal/ctxclient/workflow.go`):** передавать `""` вместо `slug` в `ScaffoldOpenSpecChange`, чтобы работал автовывод и fallback на `canonical_capabilities`; при откате после `RemoveWorktree` удалять созданную ветку `feat/<slug>` через `git branch -D`.
- **Встроенный навык и установка (`embed_skills.go`, `internal/ctxclient/setup.go`):** включить `.agents/skills/ctx/references/*.md` (в т.ч. `references/cli-and-ops.md`) в `//go:embed`, перевести `EmbeddedSkillSHA256` и `InstallEmbeddedSkills` на рекурсивный обход `fs.WalkDir`.
- **Команда `ctx apply` (`cmd/ctx/apply_cmd.go`):** заменить `cmd/control-plane/` на `cmd/ctx-serve/`, добавить `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/`, `internal/openspec/` в классификацию `reload-cp` и `embed_skills.go`, `.agents/skills/ctx/`, `internal/security/` в `install-local`; в `--json`-режиме убрать текстовый план из `stdout` и перенаправлять `make stdout` в `cli.stderr()`.
- **Самообновление `ctx upgrade` (`cmd/ctx/upgrade_cmd.go`, `internal/ctxclient/upgrade.go`):** добавлять суффикс `.exe` при `GOOS == "windows"` и передавать `cli.effectiveURL()` в `UpgradeOptions.BaseURL`.
- **Закрытие задачи `ctx agent close` (`cmd/ctx/agent_close.go`):** резолвить корень репозитория через `git rev-parse --show-toplevel` и добавить `-m --first-parent --root` в `git diff-tree`.
- **Синхронизация lease (`internal/ctxclient/lease_sync.go`):** резолвить `sessionID` по приоритету `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID`.
- **OpenSpec и C3 (`internal/openspec/arch_fitness.go`, `internal/openspec/openspec.go`):** проверять импорт корневого пакета (`imp == modPath`) в `checkGoC3Boundaries`, корректно обрабатывать `./...` (`base == "."`) в `componentMatchesPkg`, проверять `\bWHEN\b` и `\bTHEN\b` по границам слов в `ValidateSpecMarkdown` и пропускать fenced code blocks в `proposalAllowsNewCapability`.
- **Docker-конфигурации (`deploy/docker/*`):** исправить `docker-compose.local.yml`, `docker-compose.fast.yml`, `Dockerfile.control-plane`, `Dockerfile.control-plane.fast` и `Dockerfile.control-plane.local`.

## Boundaries & Constraints

- **Always:** Сохранять инварианты стека (чистый Go 1.26+, два бинарника `cmd/ctx` и `cmd/ctx-serve`, PostgreSQL 17, нативный `git` через `os/exec` с явными срезами аргументов, отсутствие секретов в логах, герметичность тестов через `t.TempDir()` / `CTX_HOME` / `HOME`, C3-границы `openspec/architecture.yaml`).
- **Ask First:** Любое расширение списка изменяемых файлов за пределы `owned_paths`, изменение публичных HTTP/MCP-контрактов или схемы БД требует отдельного согласования.
- **Never:** Не изменять `cmd/ctx/hook_cmd*.go`, `internal/harness/*`, `internal/api/*`, `internal/store/*`, `internal/jobs/*`, `internal/sources/*`, `cmd/ctx-serve/*`; не ослаблять существующие тесты и не трогать хостовый `~/.ctx`.

## Non-Goals

- Изменение fast-path хуков (`ctx hook`) или демона `ctx daemon` (`internal/harness/*`).
- Изменение серверного REST API, схем PostgreSQL, River-воркеров или индексаторов источников.
- Изменение поведения OpenViking или добавление новых зависимостей в `go.mod`.
