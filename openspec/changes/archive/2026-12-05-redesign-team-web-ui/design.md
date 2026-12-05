# Design: Комплексный редизайн командного Web UI (`redesign-team-web-ui`)

## Архитектура

Изменение затрагивает исключительно SPA-клиент `ui/web/src/` и его модульные тесты, опираясь на уже существующие и протестированные контракты `control-plane` (`ControlPlaneClient`, `startRecoverySSE`, `MarkdownView`, `ShaConfirmModal`).

```text
App.tsx (AppShell: Sidebar + Topbar + Theme + Cmd+K CommandPalette + ToastStack)
   |-- Global state: me, health, sseState, events, theme ("dark"|"light"),
   |                 navCounts ({ openTasks, pendingProposals }), toasts, paletteOpen
   |-- Cross-section navigation callbacks:
   |     onOpenSpec(slug) -> GovernancePage (specs tab, selected slug)
   |     onCreateProposalForTask(taskId, specId) -> GovernancePage (proposals tab, prefilled form)
   |
   |-- TasksPage.tsx      (List | Kanban views, SDD Phase Stepper, Pack Budget Bar, Pins, Dirty-form guard)
   |-- ContextPage.tsx    (Tree filter + Expand/Collapse, Breadcrumbs, L0/L1/L2 Segmented Control, Copy URI/SHA, TOC)
   |-- GovernancePage.tsx (Summary KPIs, Proposals Editor/Preview + 422 draft retention, Specs + SHA copy, Sources)
   |-- MonitoringPage.tsx (KPI cards, SSE category filter + Pause/Clear, Admissions with step output, Audit, Ownership)
```

### 1. Визуальная система и исправление переполнений (`ui/web/src/styles/app.css`)

- **Дизайн-токены (`data-theme="dark" | "light"`):** глубокая графитовая темная палитра (`#0b0f17` фон, `#111722` сайдбар/карточки, `#182132` приподнятые слои, мягкие 1px границы, акценты индиго/синий, изумрудный OK, янтарный WARN, коралловый DANGER) и чистая светлая палитра с ручным переключателем в шапке.
- **Компоновка AppShell:** фиксированный левый сайдбар (`236px` на десктопе, компактная горизонтальная панель на `<900px`), верхняя статусная полоса (`52px`) с кнопкой `Cmd+K` поиска, индикаторами `PG`/`OpenViking`/`SSE`, темой, ролью актора и кнопкой выхода.
- **Защита от переполнения длинных URI и Markdown:** на всех grid/flex-контейнерах задается `min-width: 0`, для заголовков, путей `viking://`, таблиц и `MarkdownView` применяются `overflow-wrap: anywhere` / `word-break: break-word` и аккуратный `overflow-x: auto` только для `<pre>` и широких таблиц.
- **Устранение артефактов:** все сырые бэктики `` ` `` в пользовательских текстах и кнопках заменяются либо на обычную русскую формулировку, либо на стилизованный `<code className="inline-code">`.

### 2. Новые переиспользуемые компоненты (`ui/web/src/components/`)

- `Icons.tsx`: компактные 16px SVG-иконки (`IconTasks`, `IconContext`, `IconGovernance`, `IconMonitoring`, `IconFolder`, `IconFile`, `IconSearch`, `IconCopy`, `IconCheck`, `IconSun`, `IconMoon`, `IconCommand`, `IconKanban`, `IconList`, `IconPlus`, `IconRefresh`, `IconSparkles`, `IconAlert`).
- `ToastStack.tsx`: стек всплывающих уведомлений в правом нижнем углу (`ok` / `warn` / `error`) с автоскрытием через 4.5s и ручным закрытием, не сдвигающий контент страницы.
- `CommandPalette.tsx`: модальный быстрый переход по `Cmd+K` / `Ctrl+K` (закрытие по `Esc`, навигация стрелками + `Enter`) с фильтрацией разделов, активных задач, спецификаций и системных команд (смена темы, переход в поиск).
- `CopyButton.tsx`: кнопка копирования в буфер обмена (`navigator.clipboard.writeText`) с кратковременным состоянием «Скопировано».

### 3. Улучшения по разделам и границы безопасности

- **Безопасность сохранена 100%:**
  - Никакие токены/секреты не пишутся в `localStorage`/`sessionStorage`; в `localStorage` под ключом `sdd_web_theme` хранится только `"dark"` или `"light"` (в `try/catch`).
  - `MarkdownView` сохраняет строгий allowlist `safeMarkdownUrlTransform` без `rehype-raw`.
  - RBAC (`viewer` / `member` / `admin`) соблюдается во всех новых элементах: смена статуса в Канбане, степпер SDD-фазы и «Создать предложение по задаче» скрыты/отключены для `viewer`; `approve`/`reject` и `ownership/transfer` строго только для `admin`.
- **Канбан-доска и степпер фазы в `TasksPage`:** смена статуса колонки или SDD-фазы вызывает `PATCH /api/v1/tasks/{id}` с `expected_revision` и корректно обрабатывает `409 Conflict` с перезагрузкой актуальной версии.
- **Хлебные крошки и фильтр дерева в `ContextPage`:**
  - `buildBreadcrumbs(uri)` разбивает `viking://resources/a/b/c` на кликабельные сегменты (`viking://resources`, `a`, `b`, `c`).
  - `filterContextTree(nodes, query)` рекурсивно фильтрует дерево, сохраняя родительские каталоги для совпавших листьев.

### 4. Затрагиваемые файлы

- `ui/web/src/styles/app.css`
- `ui/web/src/components/Icons.tsx`
- `ui/web/src/components/CopyButton.tsx`
- `ui/web/src/components/ToastStack.tsx`
- `ui/web/src/components/CommandPalette.tsx`
- `ui/web/src/utils/contextTree.ts` (чистые функции `buildBreadcrumbs`, `filterContextTree`, `collectDirUris`, `formatBytes`)
- `ui/web/src/App.tsx`
- `ui/web/src/pages/LoginPage.tsx`
- `ui/web/src/pages/TasksPage.tsx`
- `ui/web/src/pages/ContextPage.tsx`
- `ui/web/src/pages/GovernancePage.tsx`
- `ui/web/src/pages/MonitoringPage.tsx`
- `ui/web/src/utils/contextTree.test.ts`, `ui/web/src/pages/GovernancePage.test.tsx`

## Стратегия верификации

1. `cd ui/web && bun run typecheck && bun test && bun run build`:
   - Модульные тесты `contextTree.test.ts` (хлебные крошки, рекурсивный фильтр дерева, форматирование байт, отсутствие сырых бэктиков в компонентах).
   - Тесты компонентов и RBAC в `GovernancePage.test.tsx` (Канбан/Список, степпер фазы, `viewer` RBAC, `ContextPage` с хлебными крошками и фильтром, `CommandPalette`, `ToastStack`).
   - Проверка существующих тестов `MarkdownView.test.tsx`, `client.test.ts`, `sse.test.ts`.
2. Полная проверка репозитория: `GIT_CONFIG_GLOBAL=/dev/null make check`, `make web-build`, `make build-linux web-stage-fast`.
3. Визуальный и функциональный аудит отсутствия сырых бэктиков в JSX-строках UI и отсутствия записей секретов в `localStorage`/`sessionStorage`.
