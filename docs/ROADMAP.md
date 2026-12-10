# Дорожная карта концептуальных улучшений CTX (sdd-harness)

Документ фиксирует результаты сквозного концептуального аудита репозитория по 4 срезам (Context Graph, Backend/Storage, SDD Workflow/Agent DX, Web UI/Design System) и распределение инициатив по волнам.

## Волна 1 (в параллельном исполнении)

1. **`wire-layered-contextpack-and-adr-sync`** — замыкание 2-го поколения контекста в production-пайплайн:
   - Подключение `ApplyLayeredBudget` (L0-L3), `ExpandL1Neighbors`, `FilterAndRankCandidates`, `TrustLevel` и жесткой `project_id`/`ExtractRepoFromPath`-фильтрации в `internal/contextpack/pack.go`.
   - Подключение `internal/adrparser` в `internal/sources/git/sync.go` и выдача релевантных ADR в `ContextPack`.
   - Исправление дрейфа `sdd_propose_note` в `internal/mcp/server.go` (`CreateProposalForRepo` + `project_id`/`phase`/`path_scopes` в `sdd_get_context_pack` и `sdd_search_context`).
2. **`pg-listen-fanout-and-river-periodic`** — надежность control-plane и фоновых воркеров:
   - Единый PG `LISTEN/NOTIFY` Fan-Out Broker (1 выделенный `pgx.Conn` на процесс с авто-реконнектом) вместо `pool.Acquire` на каждый SSE-стрим.
   - Инкрементальный `ReconcileAuthoritativeProjections` (обработка только `pending`/`degraded` вместо полного перепаблиша всех URI каждые 2 минуты) и явный error wrapping в River-воркерах.
3. **`ui-token-bridge-and-nav-consolidation`** — дизайн-система и чистый UX:
   - Семантический токен-мост `internal/api/ui/input.css` <-> `templUI` (`--color-primary`, `--color-popover`, `--color-destructive` и др.) и пересборка `styles.css`.
   - Удаление дублирующих пиллов «Входящие/Агенты» и ручной кнопки Refresh из `ContentHeader` (`internal/api/views/nav.templ`).
   - Перевод `30_sse_refresh.js` на `morph:outerHTML` (Idiomorph) и исправление обновления видимого текста счетчиков навигации.
4. **`cli-canonical-taxonomy-and-brownfield-drafts`** — механическая дисциплина SDD и ускорение brownfield:
   - Структурированный список `canonical_capabilities` в `openspec/config.yaml` и механическая проверка в `ctx agent spec validate` (с флагом `new_capability: true`).
   - Детерминированная генерация черновиков `openspec/architecture.yaml` и каркаса `AGENTS.md` из `gotreesitter` AST (`ctx agent discover --generate-drafts`).

## Волна 2 (на будущее: архитектура и унификация)

5. **Выделение Application / Domain Service слоя (`internal/service/`)**:
   - Единая бизнес-логика поверх узких интерфейсов `store` (`SpecProposalStore`, `TaskMailStore`, `ADRStore`) для HTTP, SSR и MCP — единая точка для `Scanner`, RBAC, multi-repo валидации и `AuditEvent`.
6. **Разделение god-package `internal/api` (21.7k LOC)**:
   - Разделение на `internal/httpapi` (Huma REST + Auth/Middleware) и `internal/ui` (SSR pages + SVG + templates).
7. **Перевод оставшихся 4 `html/template` страниц на `templ` + единый Центр триажа (`/inbox`)**:
   - Миграция `inbox.html`, `thread.html`, `action_page.html`, `review_page.html` на `templ`, split-view + keyboard-first триаж, удаление неиспользуемых 15+ компонентов `views/ui/*`.
8. **Объединение `/timeline` + `/events` в единую «Активность» и HTMX OOB Swaps**:
   - Консолидация навигации с 10 до 6 якорных разделов; серверные partial-ответы + `hx-swap-oob="true"` для счетчиков.
9. **Единый Governance & Bi-Temporal Knowledge Gate на границе OpenViking**:
   - Обязательный `ValidateWriteProvenance` (no-write-up) в `openviking.Client` и персистентные bi-temporal поля (`valid_from`, `valid_until`, `superseded_by`) в PostgreSQL 17.
10. **Перевод `ovWatchdog` и `backupMgr` на River Periodic Jobs**:
    - Безопасность горизонтального масштабирования (`>1` реплики `ctx-serve`).

## Волна 3 (на будущее: экосистема и масштабирование)

11. **Консолидация агентского CLI (`ctx agent`) в 5 атомарных глаголов и Daemon-Driven Wakeup**:
    - Атомарные `ctx agent checkpoint` (авто-закрытие старой страницы + `--wait`) и `ctx agent finish` (авто-snapshot + закрытие задачи).
    - Перенос wakeup после ответа человека из фоновых `page wait` в `ctx daemon` (`additionalContext` для `agy`, `codex`, `pi-go`).
12. **Read-only коннектор Jira**:
    - Интеграция по шаблону `internal/sources/achat` и `owa` через River в `/proposals` с автопривязкой `TicketKey` к задачам и ADR.
13. **Консолидация 56 исторических директорий в `openspec/specs/`**:
    - Слияние одноразовых/тикетных папок обратно в 11 канонических доменов.
14. **Local-First / Solo Mode и Adaptive Ceremony**:
    - Штатный режим работы `ctx` без Docker/Hub с опциональным подключением к командному Hub позже; автовыбор `oneshot` vs `full-sdd` по C3 blast radius.
15. **Сокращение стоимости `MemoryStore` (~5k LOC)**:
    - Поэтапный переход интеграционных тестов на ephemeral Postgres или узкие сервисные моки.
