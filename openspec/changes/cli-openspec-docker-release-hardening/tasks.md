# Tasks: Release Hardening для CLI, OpenSpec/C3 и Docker-контуров

## Phase 1: P0 StartFeature canonical_capabilities и откат ветки

- [x] **1.1 Исправить вызов ScaffoldOpenSpecChange и откат ветки в StartFeature**
  - Изменить `internal/ctxclient/workflow.go`: передавать `""` вместо `slug` в `ScaffoldOpenSpecChange`; после `RemoveWorktree` при ошибке каркаса или записи frontmatter удалять созданную ветку `feat/<slug>` через `runGit(ctx, repoAbs, "branch", "-D", branch)`.
  - Добавить герметичные тесты в `internal/ctxclient/workflow_test.go` на успешный `StartFeature` с `canonical_capabilities` и на полное удаление worktree и ветки `feat/<slug>` при сбое каркаса.
  - Проверка: `go test -race ./internal/ctxclient/... -run TestStartFeature`

## Phase 2: P1 CLI и встроенные навыки

- [x] **2.1 Включить references/cli-and-ops.md и рекурсивную установку/хэш навыков**
  - Изменить `embed_skills.go`: добавить `all:.agents/skills/ctx/references/*.md` в `//go:embed` и перевести `EmbeddedSkillSHA256` на рекурсивный `fs.WalkDir`.
  - Изменить `internal/ctxclient/setup.go`: перевести `InstallEmbeddedSkills` на рекурсивную распаковку подкаталогов через `fs.WalkDir` с сохранением dev-симлинков без `--force`.
  - Добавить герметичные тесты в `internal/ctxclient/setup_test.go` на рекурсивный хэш и распаковку `references/cli-and-ops.md`.
  - Проверка: `go test -race ./internal/ctxclient/... -run 'TestInstallEmbeddedSkills|TestSetupWorkstation'`

- [x] **2.2 Актуализировать префиксы и чистый JSON-вывод в ctx apply**
  - Изменить `cmd/ctx/apply_cmd.go`: заменить `cmd/control-plane/` на `cmd/ctx-serve/`, добавить `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/`, `internal/openspec/` в `applyCPPrefixes` и `embed_skills.go`, `.agents/skills/ctx/`, `internal/security/` в локальную классификацию; при `--json` не печатать текстовый план в `stdout` и направлять `make stdout` в `cli.stderr()`.
  - Добавить герметичные тесты в `cmd/ctx/apply_test.go` на классификацию всех новых путей и строгий JSON-вывод `ctx apply --json` с тестовым `Makefile` в `t.TempDir()`.
  - Проверка: `go test -race ./cmd/ctx/... -run TestPlanApply`

- [x] **2.3 Исправить Windows-суффикс .exe и эффективный URL в ctx upgrade**
  - Изменить `internal/ctxclient/upgrade.go`: добавлять `.exe` к имени артефакта при `GOOS == "windows"`.
  - Изменить `cmd/ctx/upgrade_cmd.go`: использовать `cli.effectiveURL()` для `UpgradeOptions.BaseURL`.
  - Добавить герметичные тесты в `internal/ctxclient/upgrade_test.go` и `cmd/ctx/upgrade_cmd_test.go` на `GOOS=windows` и приоритет `cli.effectiveURL()`.
  - Проверка: `go test -race ./internal/ctxclient/... ./cmd/ctx/... -run TestUpgrade`

- [x] **2.4 Исправить резолв корня репозитория и git diff-tree в ctx agent close**
  - Изменить `cmd/ctx/agent_close.go`: резолвить корень репозитория через `git -C <repo> rev-parse --show-toplevel` перед работой с `openspec/changes/<slug>`; добавить `-m --first-parent --root` в `git diff-tree`.
  - Добавить герметичные тесты в `cmd/ctx/agent_close_test.go` на закрытие с `--change` из подкаталога, на root-коммит и на merge-коммит.
  - Проверка: `go test -race ./cmd/ctx/... -run TestAgentClose`

- [x] **2.5 Исправить приоритетное разрешение session_id в SyncWorktreeLeaseState**
  - Изменить `internal/ctxclient/lease_sync.go`: резолвить `sessionID` по цепочке `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID` вместо `SDD_AGENT_SESSION_ID`.
  - Добавить герметичные тесты в `internal/ctxclient/lease_sync_test.go` на каждый уровень приоритета и санитизацию значений.
  - Проверка: `go test -race ./internal/ctxclient/... -run TestSyncWorktreeLease`

## Phase 3: P1 OpenSpec валидатор и C3 fitness

- [x] **3.1 Исправить проверку корневого пакета модуля и ./... в arch_fitness.go**
  - Изменить `internal/openspec/arch_fitness.go`: проверять `imp != modPath && !strings.HasPrefix(imp, modPath+"/")` в `checkGoC3Boundaries` и обрабатывать `base == "."` в `componentMatchesPkg`.
  - Добавить герметичные тесты в `internal/openspec/architecture_test.go` на запрещенный импорт корневого пакета модуля и wildcard-паттерн `./...`.
  - Проверка: `go test -race ./internal/openspec/... -run 'TestCheckArchitecture|TestComponentMatches'`

- [x] **3.2 Исправить word-boundary проверку WHEN/THEN и пропуск code fences в openspec.go**
  - Изменить `internal/openspec/openspec.go`: проверять `\bWHEN\b` и `\bTHEN\b` через регулярные выражения в `ValidateSpecMarkdown` и пропускать fenced code blocks в `proposalAllowsNewCapability`.
  - Добавить герметичные тесты в `internal/openspec/openspec_test.go` на отказ при `WHENEVER`/`AUTHENTICATE` и игнорирование `new_capability: true` внутри code fence.
  - Проверка: `go test -race ./internal/openspec/... -run 'TestValidate|TestProposalAllowsNewCapability'`

## Phase 4: P1 Docker релизные фиксы и сквозная верификация

- [x] **4.1 Исправить локальный и быстрый Docker-контуры и релизный Dockerfile**
  - Изменить `deploy/docker/docker-compose.local.yml`: удалить алиасы `sdd-control-plane` и `control-plane` у `postgres`, перевести на `postgres:17-alpine` и `/var/lib/postgresql/data`.
  - Изменить `deploy/docker/Dockerfile.control-plane.local`: добавить установку `git ca-certificates postgresql17-client`.
  - Изменить `deploy/docker/Dockerfile.control-plane.fast`: добавить `postgresql17-client` и создание `/var/lib/sdd/backups` с `chown sdd:sdd`.
  - Изменить `deploy/docker/Dockerfile.control-plane`: добавить `ARG VERSION=dev` и `-ldflags="-s -w -X main.Version=${VERSION}"`.
  - Изменить `deploy/docker/docker-compose.fast.yml`: перенести личные host-маунты в комментарий-пример и поправить комментарий на `.runtime/linux-bin/ctx-serve`.
  - Добавить автоматический тест проверки Docker-манифестов на отсутствие регрессий (конфликтующих алиасов, версии postgres, личных маунтов, пакетов и `ARG VERSION`).

- [x] **4.2 Выполнить полную верификацию домена и репозитория**
  - Запустить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
  - Запустить `ctx agent arch check --dir .`.
  - Убедиться по `git status` и `git diff --stat`, что изменены строго файлы из `owned_paths` и не затронуты запрещенные области (`cmd/ctx/hook_cmd*.go`, `internal/harness/*`, `internal/api/*`, `internal/store/*`, `internal/jobs/*`, `internal/sources/*`, `cmd/ctx-serve/*`).
