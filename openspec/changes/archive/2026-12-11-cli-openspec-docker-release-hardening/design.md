# Design: Release Hardening для CLI, OpenSpec/C3 и Docker-контуров

## Architecture

Изменение носит точечный характер и укрепляет три изолированных слоя без изменения контрактов REST/MCP, схемы БД или C3-зависимостей в `openspec/architecture.yaml`:

1. **Клиентский CLI и локальный workflow (`embed`, `internal/ctxclient`, `cmd/ctx`):**
   - `StartFeature` (`internal/ctxclient/workflow.go`) делегирует выбор capability в `ScaffoldOpenSpecChange` с пустой `rawCapability=""`, сохраняя существующий приоритет: `inferCapabilityFromExistingSpecs` -> `openspec/config.yaml:canonical_capabilities[0]` -> `slug`. При откате после `RemoveWorktree` выполняется очистка созданной ветки `feat/<slug>` через нативный `git branch -D <branch>` (явный срез аргументов `runGit`, без shell-интерполяции). Поскольку `PrepareWorktree` создает ветку через `git worktree add -b <branch>` и падает до `ScaffoldOpenSpecChange`, если ветка уже существовала, удаление `branch` при откате безопасно и не затрагивает предсуществующие ветки.
   - `embed_skills.go` (компонент `embed`, `stdlib_only: true`) расширяет директиву `//go:embed` на `all:.agents/skills/ctx/*.md` и `all:.agents/skills/ctx/references/*.md` (исключая `evals/`). `EmbeddedSkillSHA256` обходит дерево через `fs.WalkDir`, сортирует относительные POSIX-пути и хэширует пары `(path, NUL, content, NUL)` без внешних зависимостей.
   - `InstallEmbeddedSkills` (`internal/ctxclient/setup.go`) обходит `EmbeddedSkillFS()` через `fs.WalkDir`, создает подкаталоги (`os.MkdirAll(filepath.Dir(dstFile), 0o755)`) и записывает все файлы в `~/.gemini/config/skills/ctx`, `~/.codex/skills/ctx` и `~/.pi-go/skills/ctx`, сохраняя dev-симлинки при `force == false`.
   - `ApplyCmd` (`cmd/ctx/apply_cmd.go`) обновляет таблицы соответствия измененных путей актуальным C3-компонентам `cmd/ctx-serve` и `cmd/ctx`. При `--json` текстовый вывод плана подавляется, а `runMakeTarget` перенаправляет `cmd.Stdout` в `cli.stderr()`, гарантируя чистоту JSON в `cli.stdout()`.
   - `UpgradeBinary` (`internal/ctxclient/upgrade.go`) формирует `ctx-<os>-<arch>.exe` для `goos == "windows"`, сохраняя fail-closed проверку SHA-256 и атомарную замену файла. `UpgradeCmd.Run` (`cmd/ctx/upgrade_cmd.go`) использует `cli.effectiveURL()`, соблюдая стандартную иерархию `--url` -> `CONTROL_PLANE_URL` -> активный профиль -> `config.yaml`.
   - `AgentCloseCmd` (`cmd/ctx/agent_close.go`) определяет корень git-репозитория через `git -C <repo> rev-parse --show-toplevel` до работы с `openspec/changes/<change>` и собирает список файлов коммита через `git diff-tree --no-commit-id --name-only -r -m --first-parent --root <sha>`.
   - `SyncWorktreeLeaseState` (`internal/ctxclient/lease_sync.go`) выбирает локальный `sessionID` из первого непустого санитизированного значения в цепочке `SDD_SESSION_ID`, `AGY_CONVERSATION_ID`, `CODEX_SESSION_ID`, `PI_SESSION_ID`, `binding.AgentConversationID` (сохраняя последующую сверку с активным lease на сервере и fallback `ctx-cli-<worktree>`).

2. **Валидатор OpenSpec и C3 fitness (`internal/openspec`, leaf-компонент):**
   - `checkGoC3Boundaries` (`internal/openspec/arch_fitness.go`) проверяет прямые импорты корневого пакета модуля условием `imp != modPath && !strings.HasPrefix(imp, modPath+"/")`, выравнивая поведение с проверкой `stdlib_only`.
   - `componentMatchesPkg` обрабатывает `base == "."` для паттерна `./...` как совпадение с любым непустым `relPkg` (`relPkg != ""`).
   - `ValidateSpecMarkdown` (`internal/openspec/openspec.go`) использует предкомпилированные регулярные выражения с границами слов (`\bWHEN\b`, `\bTHEN\b`) вместо `strings.Contains`.
   - `proposalAllowsNewCapability` использует существующие хелперы `parseFenceOpen` и `isFenceClose`, пропуская строки внутри fenced code blocks (` ``` ` / `~~~`).

3. **Docker-сборка и локальные compose-контуры (`deploy/docker/*`):**
   - `docker-compose.local.yml` переводится на `postgres:17-alpine` с томом `/var/lib/postgresql/data` и без алиасов `sdd-control-plane`/`control-plane` на сервисе `postgres`, устраняя DNS-конфликт с `ctx-serve`.
   - `Dockerfile.control-plane.local` устанавливает `git ca-certificates postgresql17-client` (и безопасную настройку `git config --system --add safe.directory '*'`).
   - `Dockerfile.control-plane.fast` добавляет `postgresql17-client` и создает `/var/lib/sdd/backups` с `chown sdd:sdd /var/lib/sdd/backups`.
   - `Dockerfile.control-plane` принимает `ARG VERSION=dev` и передает `-ldflags="-s -w -X main.Version=${VERSION}"` в `go build`.
   - `docker-compose.fast.yml` удаляет личные host-маунты из активной секции `volumes` (перенося их в закомментированный пример) и исправляет комментарий `.runtime/linux-bin/ctx-serve`.
   - Граница OpenViking AGPL-3.0 остается полностью неизменной: контейнер OpenViking не модифицируется, запись в `viking://resources/` не затрагивается.

4. **Границы безопасности и C3-совместимость:**
   - Новые импорты между компонентами не вводятся; `embed` и `openspec` сохраняют свои C3-ограничения (`stdlib_only: true` для `embed`, leaf без внутренних импортов для `openspec`).
   - Секреты, токены и PII не логируются; при сбое `StartFeature` и `UpgradeBinary` состояние не остается частично поломанным (откат worktree + ветки и fail-closed проверка SHA-256).

## Code Map

- `internal/ctxclient/workflow.go` -- передача `""` в `ScaffoldOpenSpecChange` на строке 451; удаление ветки `feat/<slug>` через `runGit(ctx, repoAbs, "branch", "-D", branch)` после `RemoveWorktree` при откате.
- `embed_skills.go` -- расширение `//go:embed` на `all:.agents/skills/ctx/references/*.md` и рекурсивный `fs.WalkDir` в `EmbeddedSkillSHA256`.
- `internal/ctxclient/setup.go` -- рекурсивная распаковка подкаталогов через `fs.WalkDir` в `InstallEmbeddedSkills`.
- `cmd/ctx/apply_cmd.go` -- актуализация `applyCPPrefixes`, `applyLocalPrefixes`, `applyLocalExact`; подавление текстового плана и перенаправление `make stdout` в `cli.stderr()` при `c.JSON == true`.
- `internal/ctxclient/upgrade.go` -- добавление суффикса `.exe` к `assetName` при `goos == "windows"`.
- `cmd/ctx/upgrade_cmd.go` -- использование `cli.effectiveURL()` вместо `cfg.ControlPlaneURL`.
- `cmd/ctx/agent_close.go` -- определение корня репозитория через `git rev-parse --show-toplevel` перед архивацией OpenSpec; флаги `-m --first-parent --root` в `git diff-tree`.
- `internal/ctxclient/lease_sync.go` -- цепочка разрешения `sessionID` из `SDD_SESSION_ID`, `AGY_CONVERSATION_ID`, `CODEX_SESSION_ID`, `PI_SESSION_ID`, `binding.AgentConversationID`.
- `internal/openspec/arch_fitness.go` -- проверка `imp != modPath && !strings.HasPrefix(imp, modPath+"/")` в `checkGoC3Boundaries` и ветка `base == "."` в `componentMatchesPkg`.
- `internal/openspec/openspec.go` -- word-boundary regex `\bWHEN\b`/`\bTHEN\b` в `ValidateSpecMarkdown` и пропуск code fences в `proposalAllowsNewCapability`.
- `deploy/docker/docker-compose.local.yml` -- `postgres:17-alpine`, `/var/lib/postgresql/data`, удаление алиасов `sdd-control-plane`/`control-plane` у `postgres`.
- `deploy/docker/Dockerfile.control-plane.local` -- установка `git ca-certificates postgresql17-client`.
- `deploy/docker/Dockerfile.control-plane.fast` -- добавление `postgresql17-client`, `mkdir -p /var/lib/sdd/backups` и `chown sdd:sdd`.
- `deploy/docker/Dockerfile.control-plane` -- `ARG VERSION=dev` и `-ldflags="-s -w -X main.Version=${VERSION}"`.
- `deploy/docker/docker-compose.fast.yml` -- перенос личных host-маунтов в комментарий-пример и исправление комментария на `.runtime/linux-bin/ctx-serve`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **Pass 1 (Self-Review / Blind Hunter Audit):** `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`.
  - Проверен полный diff 24 файлов строго в границах `owned_paths` (ноль правок в `cmd/ctx/hook_cmd*.go`, `internal/harness/*`, `internal/api/*`, `internal/store/*`, `internal/jobs/*`, `internal/sources/*`, `cmd/ctx-serve/*`).
  - Проверены краевые случаи: безопасный откат `feat/<slug>` (без flag-injection), кросс-платформенные пути `filepath.FromSlash` при рекурсивной распаковке `embed.FS`, отсутствие утечки текста/`make stdout` в `ctx apply --json`, `.exe` для обеих веток `UpgradeBinary` (`BaseURL` и `ReleaseURL`), `git diff-tree -m --first-parent --root` на root- и merge-коммитах, fallthrough при невалидных символах в `SDD_SESSION_ID`, CommonMark code fences (```` ``` ```` и `~~~`) в `proposalAllowsNewCapability`, сохранение `stdlib_only: true` для `embed` и валидность обоих `docker compose config`.
  - Все новые и существующие тесты прошли под `-race`, `go vet` и `ctx agent arch check --dir .` (44 пакета, 0 нарушений).

## Verification Strategy

- Все новые и обновленные unit/integration-тесты обязаны быть герметичными (`t.TempDir()`, `t.Setenv("CTX_HOME", ...)`, `t.Setenv("HOME", ...)`, `httptest.NewServer`) и не обращаться к хостовому `~/.ctx` или `.worktrees/`.
- Покрытие каждого OpenSpec `Scenario:` автоматизированными тестами:
  - `internal/ctxclient/workflow_test.go`: `StartFeature` с `canonical_capabilities` и полный откат worktree + ветки `feat/<slug>` при ошибке.
  - `internal/ctxclient/setup_test.go`: наличие `references/cli-and-ops.md` в `EmbeddedSkillFS`, детерминированный рекурсивный `EmbeddedSkillSHA256`, рекурсивная распаковка в `InstallEmbeddedSkills` с сохранением dev-симлинков.
  - `cmd/ctx/apply_test.go`: классификация новых путей (`cmd/ctx-serve/`, `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/`, `internal/openspec/`, `embed_skills.go`, `.agents/skills/ctx/`) и валидный JSON-вывод `ctx apply --json` без утечки текста и вывода `make` в `stdout`.
  - `internal/ctxclient/upgrade_test.go` и `cmd/ctx/upgrade_cmd_test.go`: суффикс `.exe` для `windows`, приоритет `cli.effectiveURL()` (`--url`, `CONTROL_PLANE_URL`, активный профиль).
  - `cmd/ctx/agent_close_test.go`: запуск `--change` из подкаталога репозитория; `collectGitCommitReport` для root-коммита и merge-коммита.
  - `internal/ctxclient/lease_sync_test.go`: приоритет `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID`.
  - `internal/openspec/architecture_test.go` и `internal/openspec/openspec_test.go`: запрещенный импорт корневого модуля, паттерн `./...`, отказ на `WHENEVER`/`AUTHENTICATE`, пропуск `new_capability: true` в code fence.
  - Проверка Docker-конфигураций тестом на содержимое/синтаксис YAML и Dockerfile в пакете тестов или проверкой `docker compose config` при доступности.
- Финальная верификация перед завершением реализации:
  - `go test -race ./internal/ctxclient/... ./cmd/ctx/... ./internal/openspec/...`
  - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
  - `ctx agent arch check --dir .`
