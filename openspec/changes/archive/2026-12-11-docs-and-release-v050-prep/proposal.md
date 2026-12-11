---
wave: 4
owned_paths:
  - CHANGELOG.md
  - README.md
  - docs/README.md
  - docs/architecture.md
  - docs/workflow-and-collaboration.md
  - docs/security-and-resilience.md
  - docs/ROADMAP.md
  - cmd/ctx-serve/github_installer_test.go
  - internal/sources/confluence/client.go
depends_on: []
---

# Proposal: Документация, CHANGELOG и устранение lint-замечаний для релиза v0.5.0

## Why

На ветке `main` после `v0.4.0` накопился крупный объем архитектурных, функциональных и защитных изменений: усиление безопасности API/MCP/хуков, надежность PostgreSQL 17 и синхронизации (включая Confluence DC и River), сквозная связность C1-C4 / Specs / Tasks / единые канонические URL (`sdd-101` и Волны 1-4), а также обновления CLI, harness и Docker. Перед публикацией релиза `v0.5.0` остаются два пробела:

1. **Актуальность релизной и инженерной документации:**
   - В репозитории отсутствует `CHANGELOG.md` в формате Keep a Changelog с проверяемой сводкой всех изменений `v0.4.0..HEAD`.
   - `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md` и `docs/ROADMAP.md` частично отражают состояние `v0.2.0`-`v0.4.0` и не описывают новые возможности `v0.5.0`: единые канонические URL (`/<project>/<repo>/...`, `/revisions/<rev>`), pure-Go C1-C4 трассировщик и 4 вида оснований ребер (`EdgeEvidenceKind`, `ReverseResolveC4`), `task_spec_links` / сценарии / `admissions`, 3 факта завершения (`0e838558`), сводку продолжения (`adea3ba4`), а также новые механизмы защиты и надежности.
2. **4 предсуществующих lint-замечания на `main`:**
   - `cmd/ctx-serve/github_installer_test.go:170` использует `%v` вместо `%w` для ошибки `os.Stat` (`errorlint`).
   - `cmd/ctx-serve/github_installer_test.go:205,217` используют `fmt.Errorf` со статическими строками без аргументов форматирования (`perfsprint`).
   - `internal/sources/confluence/client.go:398` использует `math/rand/v2` для джиттера retry/backoff, что вызывает срабатывание `gosec G404`.
   Эти 4 замечания мешают прохождению `make check` / `golangci-lint run ./...` в 100% зеленом статусе для выпуска `v0.5.0`.

## What Changes

1. **Релизные заметки `CHANGELOG.md` (Keep a Changelog) для `v0.5.0`:**
   - Создать `CHANGELOG.md` со структурированной и подтвержденной по `git log v0.4.0..HEAD` сводкой релиза `v0.5.0` по четырем направлениям:
     - **Security & Governance Hardening:** санитизация PAT в `/api/v1/sources`, RBAC для `/repos/register` и `/adrs/{id}/approve`, `WithActorIdentity` для `/mcp` -> OpenViking, allowlist `Host` в `/install.sh` + Windows `.exe`, защита от symlink escape и fail-closed shell allowlist, санитизация аудита Stop-gate, OOM-лимиты и редакция PII в заголовках коннекторов.
     - **PostgreSQL 17 & Sync Reliability:** `abstract_l0`/`overview_l1` в транзакции, `pending_delete` + `exposure='active'`, мульти-репозиторный `CreateRecoverySnapshot`, `AcceptTaskHandoff` с `agent_sessions` + ACL, устранение гонки `RunMigrations`, River `UniqueOpts` и структурированные классы ошибок в River-воркерах/реконсиляторе, отзыв по `.ctxignore`, пагинация + retry/backoff + общий `PublishPendingIntents` в Confluence DC.
     - **Сквозная связность C1-C4, Specs, Tasks и URLs (Волны 1-4 + `sdd-101`):** единые канонические адреса `/<project>/<repo>/...` и `/revisions/<rev>`, переходы C2/C3 -> Specs, `task_spec_links` + `admissions.task_id` + `TaskTraceabilityService` (`SDD-99`), pure-Go C1-C4 трассировщик с 4 типами `EdgeEvidenceKind` и `ReverseResolveC4` (`SDD-100`), ADR-линковка, 3 факта завершения (`0e838558`) и сводка продолжения (`adea3ba4`).
     - **CLI, Harness & Docker:** `ctx agent start` с `canonical_capabilities` и fail-fast обработкой ошибок фазы/синхронизации, `harness-hook` `EvalSymlinks`, исправление гонок `*SessionBinding` / `AuditSpool` и одноэкземплярный `flock` сокета демона, `ctx doctor` с параллельными проверками, параметр `ALPINE_IMAGE` и правки `deploy/docker/`, `embed_skills.go` (`references/*.md`), обновление зависимостей и выравнивание генератора GitHub Pages.

2. **Актуализация документации (`README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md`, `docs/ROADMAP.md`):**
   - Отразить возможности `v0.5.0`: канонические URL `/<project>/<repo>/...` и `/revisions/<rev>`, C1-C4 трассировщик и основания ребер (`EdgeEvidenceKind`, `ReverseResolveC4`), `task_spec_links` / сценарии / `admissions`, 3 факта завершения и сводка продолжения, новые гарантии безопасности и надежности.
   - Обновить статусы волн в `docs/ROADMAP.md` (включая завершенный `improve-git-pages-docs` и сквозную связность C1-C4/URLs) и витрину возможностей в `README.md` со ссылкой на `CHANGELOG.md`.
   - Сохранить 100% совместимость с генератором GitHub Pages (`go test -race -tags pagesgen ./scripts` без битых ссылок и предупреждений).

3. **Устранение 4 предсуществующих lint-замечаний:**
   - В `cmd/ctx-serve/github_installer_test.go`:
     - на строке 170: разделить случай `err == nil` (файл существует) и `err != nil` с оборачиванием ошибки через `%w` (исправление `errorlint`);
     - на строках 205 и 217: заменить `fmt.Errorf` со статической строкой на `errors.New` (исправление `perfsprint`).
   - В `internal/sources/confluence/client.go`:
     - на строке 398: заменить джиттер на `math/rand/v2` на stdlib-хелпер поверх `crypto/rand` (с сохранением диапазона `[0.5, 1.0]` и безопасного fallback при ошибке чтения энтропии), устранив `gosec G404` без изменения публичного API и с сохранением всех тестов `./internal/sources/confluence/...`.

## Boundaries & Constraints

- **Always:**
  - Изменять строго файлы из `owned_paths`: `CHANGELOG.md`, `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md`, `docs/ROADMAP.md`, `cmd/ctx-serve/github_installer_test.go`, `internal/sources/confluence/client.go`.
  - Сохранять стек pure Go (`go 1.26+`, единый `go.mod`), C3-границы `openspec/architecture.yaml` и границу OpenViking AGPL-3.0.
  - Использовать только проверенные факты из `git log v0.4.0..HEAD` и кодовой базы; не добавлять декоративные символы, секреты или сырые PII в документацию и спецификации.
  - Проверять совместимость документации с `scripts/gen_pages_test.go` (`go test -race -tags pagesgen ./scripts`) и герметичность тестов (`t.TempDir()`, без обращения к хостовому `~/.ctx` или `.worktrees/`).
- **Ask First:**
  - Изменение любых файлов вне `owned_paths` или расширение объема правок в `cmd/` / `internal/` сверх указанных 4 lint-замечаний.
  - Изменение структуры каталогов `docs/` или добавление новых разделов в `scripts/gen_pages.go`.
- **Never:**
  - Не трогать `AGENTS.md`, `openspec/architecture.yaml`, `internal/api/*`, `internal/service/*`, `internal/store/*`, `internal/contextpack/*`, `cmd/ctx/*`, `api/openapi.json`, `internal/hubclient/*`.
  - Не подавлять линтеры через `//nolint` там, где замечание устраняется чистым кодом (`%w`, `errors.New`, `crypto/rand`).
  - Не ослаблять проверки в `cmd/ctx-serve/github_installer_test.go` или `internal/sources/confluence/client_test.go`.

## Non-Goals

- Изменение бизнес-логики HTTP API, SSR Web UI, MCP, River-воркеров, схемы PostgreSQL 17, `ContextPack` или `cmd/ctx`.
- Реализация функциональности Волны 4 (выполняется в параллельной ветке) или модификация `scripts/gen_pages.go`.
- Создание git-тега `v0.5.0`, публикация GitHub Release или изменение CI/CD workflow.
