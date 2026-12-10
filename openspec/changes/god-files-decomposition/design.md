# Design: Декомпозиция god-files (>1000 строк) и модуляризация internal/harness

## Context

Измерение актуальных размеров ручных production-файлов (исключая автогенерируемые `*_gen.go`, `*_templ.go`, `icon_data.go`, `icon_defs.go` и `*_test.go`) показало 6 файлов объемом более 1000 строк:

1. `internal/api/templates/ui_enhance.js` — 3365 строк
2. `internal/api/thread_page.go` — 1148 строк
3. `internal/contextpack/pack.go` — 1145 строк
4. `internal/harness/recovery_cursor.go` — 1099 строк
5. `internal/api/decision_actions.go` — 1090 строк
6. `internal/api/server.go` — 1007 строк

Дополнительно в пакете `internal/harness` сосредоточено 29 production-файлов с размытыми границами между хранением курсора/снапшотов, форматированием уведомлений и обработкой SSE-потока.

## Goals / Non-Goals

### Goals

- Устранить все ручные production-файлы > 1000 строк в `cmd/` и `internal/`, приведя каждый декомпозированный файл к понятному объему (ориентир <= 600-800 строк) и единственной зоне ответственности.
- Сохранить 100% функциональной совместимости: все маршруты, шаблоны, DOM-атрибуты, JS-идентификаторы, сигнатуры экспортируемых типов/функций и существующие тесты продолжают работать без регрессий.
- Реализовать модульную сборку `ui_enhance.js` исключительно на чистом Go через `go:embed` с детерминированным порядком файлов и единым SHA-256 хешем для `/assets/ui_enhance.<hash>.js`.
- Повысить модульность `internal/harness`, выделив чистые переиспользуемые подпакеты и разделив `recovery_cursor.go` по ответственностям.

### Non-Goals

- Запрещено добавлять Node.js, Bun, TypeScript, esbuild, webpack или любые внешние сборщики JS.
- Не затрагиваются автогенерируемые файлы (`internal/hubclient/client_gen.go`, `internal/api/views/*_templ.go`, `internal/api/views/ui/icon/icon_*.go`).
- Не меняются схемы БД, OpenAPI-контракты, CLI-флаги и семантика хуков.

## Decisions

### 1. Чистая Go-сборка `ui_enhance.js` через `go:embed`

Вместо монолитного `internal/api/templates/ui_enhance.js` исходный код разбивается на упорядоченный набор модулей в `internal/api/templates/ui/`:

1. `00_core.js` — IIFE-оболочка/инициализация, тема (`THEME_KEY`, `applyTheme`, `syncThemeButtons`), навигация (`positionNavMore`, `bindNavMorePositioning`), относительные метки времени, `reinitEnhancedUI`, `hx-boost` guard, HTMX progress bar, `fallbackCopy`.
2. `10_cmdk.js` — Command Palette (`getCmdkEls`, `collectCmdkItems`, `renderCmdk`, `fetchCmdkSearch`, `openCmdk` и клавиатурные обработчики).
3. `20_inbox_triage.js` — клавиатурный триаж Inbox и split-preview (`isInboxTriagePage`, `loadInboxPreview`, `moveListFocus`, `focusInboxTriageAction`, `syncInboxTriageAfterSwap`).
4. `30_sse_refresh.js` — soft-refresh списков и задач (`SOFT_REFRESH_TARGETS`, `canAutoSoftRefresh`, `syncNavCountersFromHTML`, focus capture/restore) и SSE leader/follower поток (`describeSSEEvent`, `notifyUpdate`, `processLines`).
5. `40_thread_and_toc.js` — TOC scrollspy (`initTocScrollspy`) и черновики/composer треда (`THREAD_DRAFT_PREFIX`, `initThreadComposer`).
6. `50_annotations.js` — Click-to-Annotate (`initInlineAnnotations`, `createInlineAnnControls`, `openAnnotationForTarget`).
7. `60_doc_ui.js` — Action Dock (`initActionDock`, `initDecisionReceiptFocus`), вкладки документов (`DOC_TAB_PREFIX`, `initDocTabs`), pan/zoom архитектуры (`initArchPanZoom`), глобальные tooltips (`initTooltips`) и кнопки копирования кода (`initCodeCopyButtons`).
8. `70_notifications.js` — Notification Center и Desktop Push (`PUSH_STORAGE_KEY`, `initNotificationCenter`, `renderItems`).
9. `99_boot.js` — закрытие IIFE и подписка на события загрузки/HTMX-переходов.

Сборка в Go:
- `//go:embed templates/ui/*.js` в `internal/api`.
- Функция `buildUIEnhanceJS(fs.FS) ([]byte, error)` читает список файлов по явному упорядоченному срезу (или лексикографически отсортированным префиксам `00_`..`99_`), конкатенирует их с переводом строки `"\n"` и валидирует, что итоговый бандл не пуст.
- `internal/api/ui_assets.go` регистрирует собранный `[]byte` как ассет `ui_enhance` (`Ext: "js"`, `ContentType: "application/javascript; charset=utf-8"`), вычисляя SHA-256 от итогового бандла так же, как ранее.
- Переменная `uiEnhanceJS` в `internal/api/page_templates.go` инициализируется из той же функции сборки.
- Тесты, ранее читавшие `os.ReadFile("templates/ui_enhance.js")`, переводятся на чтение `uiEnhanceJS` (единый источник правды), что гарантирует тестирование ровно того кода, который отдается браузеру.

### 2. Декомпозиция `internal/api/thread_page.go` (1148 строк)

Разделение внутри пакета `internal/api` без изменения сигнатур:
- `internal/api/thread_page.go`: HTTP-обработчики `handleGetTaskThreadHTML`, `handlePostTaskThreadReplyHTML` и форматирование меток (`taskStatusLabel`, `messageKindLabel`, `displayActorName`, `normalizeThreadViewFilter`, `buildQuoteSnippet`, `formatRefVersionLabel`).
- `internal/api/thread_page_view.go`: `buildTaskThreadView`, `buildThreadPipelineSteps`, `threadPageRenderView`, `buildTaskThreadRenderView`.
- `internal/api/thread_page_timeline.go`: `orderedThreadMsg`, `threadTimelineBlock`, `buildThreadTimeline`, `orderThreadMessagesTree`.

### 3. Декомпозиция `internal/api/decision_actions.go` (1090 строк)

Разделение внутри пакета `internal/api`:
- `internal/api/decision_actions.go`: `sanitizePublishErrForLog`, `approveSpecCore`, `approveProposalCore`, `rejectProposalCore`, `openProposalDecisionPage`, `openSpecDecisionPage`.
- `internal/api/decision_routes.go`: `ProposalDecisionPageInput`, `SpecDecisionPageInput`, `registerDecisionActionRoutes`.
- `internal/api/proposals_page.go`: `registerProposalHTMLRoutes`, вспомогательные функции фильтрации/меток предложений и HTML-обработчики (`handleGetProposalsHTML`, `handleGetProposalDetailHTML`, `handleOpenProposalDecisionHTML`, `handleApproveProposalHTML`, `handleRejectProposalHTML`, `handleOpenSpecDecisionHTML`).

### 4. Декомпозиция `internal/api/server.go` (1007 строк)

Разделение внутри пакета `internal/api`:
- `internal/api/server.go`: `SyncEnqueuer`, `WatchdogStatusProvider`, `Dependencies`, `NewRouter`, `authenticateRequest`, `actorFromCtx`, `ActorFromContext`, `HealthBody`/`HealthOutput`/`MeOutput` и `registerActorRoutes`.
- `internal/api/routes_specs.go`: DTO и `registerSpecRoutes`.
- `internal/api/routes_search.go`: DTO и `registerSearchRoutes`, `registerContextPackRoutes`.
- `internal/api/routes_proposals.go`: DTO и `registerProposalRoutes`.
- `internal/api/routes_sources.go`: DTO и `registerSourceRoutes`.
- `internal/api/routes_audit.go`: DTO и `registerAdmissionAndAuditRoutes`.

### 5. Декомпозиция `internal/contextpack/pack.go` (1145 строк)

Разделение внутри пакета `internal/contextpack`:
- `internal/contextpack/pack.go`: `Request`, `MaterialItem`, `Response`, `Assemble`.
- `internal/contextpack/pack_ordering.go`: `OrderUShaped`, `uShapePriority`, `normalizeTier`, `preferMaterial`, `sortMaterialsDeterministic`, `matchesTargetURIs`, `selectTieredBody`, `truncateUTF8`, `materialRepoName`, `materialMatchesRepo`.
- `internal/contextpack/pack_arch_l1.go`: DTO `arch*L1DTO`, `buildC4L1ArchitectureOverview` и все `formatArch*` / `formatStoreRepoDeps` функции.

### 6. Декомпозиция `internal/harness/recovery_cursor.go` и модуляризация `internal/harness`

1. Выделение чистых внутренних подпакетов без циклических зависимостей:
   - `internal/harness/notice`: чистые функции форматирования и санитизации уведомлений (`FormatActionPageNotice`, `FormatTaskMessageNotice`, `FormatPeerConsultNotice`, `FormatTaskHandoffNotice`, `FormatWorkflowDecisionNotice`, `SanitizeToken`, `SanitizeSafeIdentifier`, `ExtractEventStringSlice`, `ExtractEventInt`). Не зависит от `Daemon` или состояния файловой системы.
   - `internal/harness/cursor`: типы `Checkpoint` (`CursorCheckpoint`), `InstalledSnapshot`, `RecoveryError` и атомарная файловая персистенция (`LoadCheckpoint`, `SaveCheckpoint`, `LoadInstalledSnapshot`).
2. В `internal/harness` сохраняются алиасы типов (`type CursorCheckpoint = cursor.Checkpoint`, `type InstalledSnapshot = cursor.InstalledSnapshot`, `type RecoveryError = cursor.RecoveryError`) и методы `*Daemon`, чтобы внешний API пакета `internal/harness` остался на 100% обратно совместимым.
3. Разделение оставшегося кода `recovery_cursor.go` в `internal/harness`:
   - `internal/harness/recovery_cursor.go`: методы чекпоинта/снапшота на `*Daemon` (делегирующие в `internal/harness/cursor`) и `ApplyEventEffectsDurably`.
   - `internal/harness/recovery_stream.go`: `ProcessSSEStreamFrame`, `RunRecoverySnapshot`, `CompleteRecoveryHandoff`, `parseRecoveryHTTPError`, `dispatchWake`, `SetWakeRouter`, `shouldDesktopNotify`, `isActiveWorktreeDir`.

## Risks / Trade-offs

- **Риск нарушения порядка объявлений в JS-бандле**: решается явным упорядоченным списком модулей `00_`..`99_` и проверкой синтаксиса/контрактов существующими тестами `internal/api/*_test.go` + новым unit-тестом на детерминированность сборки и отсутствие `innerHTML`.
- **Риск расхождения путей в `openspec/architecture.yaml`**: после добавления подпакетов `internal/harness/notice` и `internal/harness/cursor` необходимо выполнить `ctx agent arch check --dir .` и убедиться в отсутствии архитектурных нарушений.
- **Риск скрытых изменений поведения при переносе кода**: минимизируется строгим принципом pure refactoring (перенос функций без изменения бизнес-логики) и полным прогоном `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
