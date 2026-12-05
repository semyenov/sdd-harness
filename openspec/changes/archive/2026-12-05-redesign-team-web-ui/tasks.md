# Tasks: Комплексный редизайн командного Web UI (`redesign-team-web-ui`)

## Фаза 1: Дизайн-система, оболочка AppShell, иконки, тосты и Command Palette

- [x] **1.1 Создать новую дизайн-систему в `ui/web/src/styles/app.css` и базовые компоненты (`Icons`, `CopyButton`, `ToastStack`, `CommandPalette`)**
  - Файлы: `ui/web/src/styles/app.css`, `ui/web/src/components/Icons.tsx`, `ui/web/src/components/CopyButton.tsx`, `ui/web/src/components/ToastStack.tsx`, `ui/web/src/components/CommandPalette.tsx`
  - Действие: реализовать темную/светлую тему (`data-theme`), сайдбар + верхнюю панель, защиту от переполнения (`min-width: 0`, `overflow-wrap: anywhere`), SVG-иконки, копирование в буфер, стек toast-уведомлений и `Cmd+K`/`Ctrl+K` палитру.
  - Проверка: `cd ui/web && bun run typecheck`

- [x] **1.2 Обновить `App.tsx` и `LoginPage.tsx` (сайдбар со счетчиками, тема, тосты, `Cmd+K`, межуровневая навигация)**
  - Файлы: `ui/web/src/App.tsx`, `ui/web/src/pages/LoginPage.tsx`
  - Действие: подключить AppShell с левым сайдбаром, счетчиками открытых задач и `pending` предложений, ручным переключателем темы, глобальными тостами, `CommandPalette` и колбэками перехода к спеке/созданию предложения из задачи; обновить экран входа.
  - Проверка: `cd ui/web && bun run typecheck`

## Фаза 2: Редизайн разделов «Задачи» и «Контекст (OpenViking)»

- [x] **2.1 Добавить утилиты дерева контекста и обновить `ContextPage.tsx` (хлебные крошки, фильтр дерева, L0/L1/L2, TOC, копирование, исправление overflow)**
  - Файлы: `ui/web/src/utils/contextTree.ts`, `ui/web/src/pages/ContextPage.tsx`
  - Действие: реализовать `buildBreadcrumbs`, `filterContextTree`, `collectDirUris`, `formatBytes`; убрать сырые бэктики, добавить хлебные крошки, поиск-фильтр по дереву, разворачивание/сворачивание всех веток, иконки, кнопки копирования URI/SHA-256 и блок оглавления `TOC`.
  - Проверка: `cd ui/web && bun run typecheck`

- [x] **2.2 Обновить `TasksPage.tsx` (переключатель Список/Канбан, степпер SDD-фазы, шкала бюджета `context/pack`, быстрые переходы)**
  - Файлы: `ui/web/src/pages/TasksPage.tsx`
  - Действие: добавить Канбан-доску с быстрой сменой статуса (`expected_revision` + `409 Conflict`), визуальный степпер SDD-фазы, прогресс-бар бюджета `context/pack` с разбивкой по причинам, кнопки перехода к спеке и создания предложения по задаче, убрать сырые бэктики и перевести уведомления на тосты.
  - Проверка: `cd ui/web && bun run typecheck`

## Фаза 3: Редизайн разделов «Governance» и «Мониторинг», тесты и верификация

- [x] **3.1 Обновить `GovernancePage.tsx` и `MonitoringPage.tsx`**
  - Файлы: `ui/web/src/pages/GovernancePage.tsx`, `ui/web/src/pages/MonitoringPage.tsx`
  - Действие: добавить сводные карточки и режим `Редактор / Превью` при создании предложения (с сохранением черновика при `422`), копирование SHA-256; добавить KPI-карточки мониторинга, фильтр/паузу/очистку SSE-ленты и вывод `output` шагов `admissions`; убрать сырые бэктики.
  - Проверка: `cd ui/web && bun run typecheck`

- [x] **3.2 Добавить модульные и компонентные тесты и выполнить полную верификацию**
  - Файлы: `ui/web/src/utils/contextTree.test.ts`, `ui/web/src/pages/GovernancePage.test.tsx`
  - Действие: покрыть `buildBreadcrumbs`, `filterContextTree`, `CommandPalette`, `ToastStack`, Канбан/Список, степпер SDD-фазы, хлебные крошки `ContextPage` и RBAC; прогнать `GIT_CONFIG_GLOBAL=/dev/null make check` и `make web-build`.
  - Проверка: `GIT_CONFIG_GLOBAL=/dev/null make check && make web-build`
