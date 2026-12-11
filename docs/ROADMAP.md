# Дорожная карта концептуальных улучшений CTX (sdd-harness)

Документ фиксирует результаты сквозного концептуального аудита репозитория по 4 срезам (Context Graph, Backend/Storage, SDD Workflow/Agent DX, Web UI/Design System) и актуальный статус реализации по волнам.

> [!NOTE]
> Большинство архитектурных инициатив Волны 1 и Волны 2 уже реализованы в `main` и закреплены в [ADR-0001](./adr/ADR-0001-service-layer-and-narrow-store-ports.md), [ADR-0002](./adr/ADR-0002-pure-go-templ-ssr-and-doc-switcher.md) и [ADR-0003](./adr/ADR-0003-harness-policy-modularization-and-session-boundary.md).

## Волна 1 (реализовано)

1. **`[x]` `wire-layered-contextpack-and-adr-sync`** -- замыкание 2-го поколения контекста в production-пайплайн:
   - Подключение `ApplyLayeredBudget` (L0-L3), `ExpandL1Neighbors`, `FilterAndRankCandidates`, `TrustLevel` и жесткой `project_id`/`ExtractRepoFromPath`-фильтрации в `internal/contextpack/pack.go`.
   - Подключение `internal/adrparser` в `internal/sources/git/sync.go`, экран `/adrs` (и `/adrs/{id}`), MCP-инструменты `sdd_list_adrs` / `sdd_get_adr` и выдача релевантных ADR в `ContextPack`.
   - Исправление дрейфа `sdd_propose_note` в `internal/mcp/server.go` (`CreateProposalForRepo` + `project_id`/`phase`/`path_scopes` в `sdd_get_context_pack` и `sdd_search_context`).
2. **`[x]` `pg-listen-fanout-and-river-periodic`** -- надежность control-plane и фоновых воркеров:
   - Единый PG `LISTEN/NOTIFY` Fan-Out Broker (1 выделенный `pgx.Conn` на процесс с авто-реконнектом) вместо `pool.Acquire` на каждый SSE-стрим.
   - Инкрементальный `ReconcileAuthoritativeProjections` (обработка только `pending`/`degraded` вместо полного перепаблиша всех URI каждые 2 минуты) и явный error wrapping в River-воркерах.
3. **`[x]` `ui-token-bridge-and-nav-consolidation`** -- дизайн-система и чистый UX:
   - Семантический токен-мост `internal/api/ui/input.css` <-> `templUI` (`--color-primary`, `--color-popover`, `--color-destructive` и др.) и пересборка `styles.css`.
   - Удаление дублирующих пиллов "Входящие/Агенты" и ручной кнопки Refresh из `ContentHeader` (`internal/api/views/nav.templ`).
   - Перевод `30_sse_refresh.js` на `morph:outerHTML` (Idiomorph) и исправление обновления видимого текста счетчиков навигации.
4. **`[x]` `cli-canonical-taxonomy-and-brownfield-drafts`** -- механическая дисциплина SDD и ускорение brownfield:
   - Структурированный список `canonical_capabilities` в `openspec/config.yaml` и механическая проверка в `ctx agent spec validate` (с флагом `new_capability: true`).
   - Детерминированная генерация черновиков `openspec/architecture.yaml` и каркаса `AGENTS.md` из `go/ast` и pure-Go `gotreesitter` AST (`ctx agent discover --generate-drafts`).

## Волна 2 (архитектура и унификация -- в основном реализовано)

5. **`[x]` Выделение Application / Domain Service слоя (`internal/service/`)** ([ADR-0001](./adr/ADR-0001-service-layer-and-narrow-store-ports.md)):
   - Декомпозиция `store.Repository` на узкие доменные порты (`SpecProposalStore`, `TaskMailStore`, `ADRStore` и др.) и выделение `ProposalService`, `InboxService`, `ThreadService` для HTTP, SSR и MCP.
6. **`[x]` Полный перевод Web UI на чистый Go `templ` SSR и удаление legacy `html/template`** ([ADR-0002](./adr/ADR-0002-pure-go-templ-ssr-and-doc-switcher.md)):
   - Все экраны (`/inbox`, `/tasks/{id}`, `/pages/{id}`, `/reviews/{id}`, `/adrs`, `/specs`, `/proposals`, `/architecture`, `/team`) переведены на типобезопасный `templ`; добавлен синхронизированный верхний переключатель документов `[data-doc-tabs]` на `/pages/{id}` и мульти-репозиторный переключатель (scope `/projects`).
7. **`[x]` Модуляризация движка политик `internal/harness` и quote-aware shell allowlist** ([ADR-0003](./adr/ADR-0003-harness-policy-modularization-and-session-boundary.md)):
   - Разделение на `policy.go`, `policy_shell.go`, `policy_paths.go`, `engine_presence.go`, `engine_sessions.go` с границей сессии по `.git` worktree и детерминированным quote-aware разбором read-only shell-команд.
8. **`[x]` Единая "Активность" (`/timeline` + `/events`), River Periodic Jobs и Governance Gate на границе OpenViking**:
   - Консолидация навигации, `ovWatchdog` и `backupMgr` на River Periodic Jobs, а также bi-temporal поля и строгий `ValidateWriteProvenance` (no-write-up) в `openviking.Client`.
9. **`[ ]` Дальнейшее разделение `internal/api` на `internal/httpapi` и `internal/ui`**:
   - Плановое физическое разведение Huma REST + Auth/Middleware и SSR-страниц по мере расширения `internal/service/`.

## Волна 3 (экосистема, документация и масштабирование)

10. **`[x]` Атомарные глаголы `ctx agent checkpoint` / `ctx agent finish` и Daemon-Driven Wakeup**:
    - Атомарное авто-закрытие устаревшей страницы чекпоинта, `--wait`, авто-snapshot при `finish` и wakeup через `ctx daemon` (`additionalContext` для `agy`, `codex`, `pi-go`).
11. **`[x]` Read-only коннектор Jira и Local-First / Solo Mode**:
    - Интеграция read-only коннектора Jira в `/proposals` и штатный локальный режим `ctx init --local` без обязательного Hub на старте.
12. **`[ ]` Модернизация генератора GitHub Pages (`scripts/gen_pages.go`)**:
    - Включение `docs/ROADMAP.md` и `docs/adr/ADR-*.md`, YAML frontmatter бейджи, GitHub Alerts, правое оглавление (TOC), поиск `Cmd+K` (`_site/search-index.json`), кнопки "Копировать", мобильное меню и переключатель темы (OpenSpec `improve-git-pages-docs`).
13. **`[ ]` Консолидация оставшихся исторических директорий в `openspec/specs/`**:
    - Планомерное слияние исторических папок (`52` спецификации) обратно в `11` канонических доменов из `openspec/config.yaml`.
14. **`[ ]` Сокращение стоимости `MemoryStore`**:
    - Поэтапный переход интеграционных тестов на ephemeral PostgreSQL 17 и узкие сервисные моки поверх доменных портов из `ADR-0001`.
