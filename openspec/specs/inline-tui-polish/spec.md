# Capability: inline-tui-polish

## Requirements

### Requirement: Пятицветная семантическая палитра CTX
Тема встроенного TUI SHALL использовать пятицветную семантическую палитру (нейтральные оттенки Warm Stone, акцентный Terracotta для Brand/Cursor/Spinner, Emerald для OK, Amber для Warn, Crimson для Err), адаптированную для светлых и темных терминалов через `lipgloss.LightDark`.

#### Scenario: Светлая и темная темы используют семантическую палитру CTX
- **GIVEN** созданы темы `NewTheme(false)` и `NewTheme(true)`
- **WHEN** проверяются стили тем
- **THEN** Brand, Cursor и Spinner используют оттенки Terracotta, OK использует Emerald, Warn использует Amber, Err использует Crimson, а нейтральные стили используют оттенки Warm Stone, различающиеся между светлым и темным режимами

### Requirement: Нормализация горячих клавиш русской раскладки клавиатуры
Встроенный TUI SHALL нормализовать горячие клавиши русской раскладки клавиатуры (`й->q`, `о->j`, `л->k`, `к->r`, `а->f`, `ф->a`, `н->y`, `ч->x`, `г->u`, `щ->o`, `,->?`) во всех режимах навигации без изменения текстового ввода в режимах `modeStart` и `modeSearch`.

#### Scenario: Русские горячие клавиши работают в режимах навигации
- **GIVEN** встроенный TUI находится в режиме навигации (`modeMenu`, `modeApproveList`, `modeApproveDetail`, `modeWorktrees`, `modeUnlock`)
- **WHEN** пользователь нажимает клавишу-эквивалент в русской раскладке (например, `о`, `л`, `ф`, `к`, `,`, `й`)
- **THEN** TUI выполняет соответствующую навигацию или действие

#### Scenario: Русский текстовый ввод сохраняется в режимах ввода текста
- **GIVEN** встроенный TUI находится в режиме `modeStart` или `modeSearch`
- **WHEN** пользователь вводит русские символы (например, `о`, `л`, `й`)
- **THEN** символы передаются без изменений в виджет текстового ввода

### Requirement: Быстрая обработка из списка согласований и канонические ссылки
Встроенный TUI SHALL поддерживать прямые действия утверждения (`a`/`y`) и отклонения (`r`/`x`) из `modeApproveList`, удерживая фокус в `modeApproveList`, пока остаются ожидающие элементы, и SHALL отображать канонические URL ресурсов (`/proposals/{id}`, `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/timeline`).

#### Scenario: Быстрая обработка возвращает фокус в список согласований, пока остаются элементы
- **GIVEN** в `modeApproveList` есть два ожидающих элемента
- **WHEN** пользователь нажимает `a` или `r` на первом элементе и действие завершается
- **THEN** элемент обработан, результат содержит канонический URL, а фокус остается в `modeApproveList` для оставшегося элемента

### Requirement: Индикаторы снимка состояния в заголовке
Заголовок встроенного TUI (`renderHeader`) SHALL отображать компактные индикаторы для `discovery_state` (когда значение равно `needs_discovery` или `partial`), числа активных агентов и числа ожидающих контрольных точек (checkpoints).

#### Scenario: Заголовок отображает состояние discovery, активных агентов и ожидающие контрольные точки
- **GIVEN** снимок брифинга с `discovery_state=needs_discovery` (или `partial`), активными арендами агентов (leases) и ожидающими контрольными точками
- **WHEN** `View()` отрисовывает заголовок
- **THEN** заголовок включает компактные индикаторы состояния discovery, активных агентов и ожидающих контрольных точек

### Requirement: Упрощенный UX главного меню
Главное меню встроенного TUI SHALL опускать дублирующую статическую строку подвала `Команды: ctx open ...` и SHALL отображать не более 9 пунктов меню, чтобы каждый пункт был доступен через клавиши быстрого доступа `1-9`.

#### Scenario: Главное меню содержит не более 9 пунктов и не выводит дублирующую статическую строку команд
- **GIVEN** активны все условные пункты меню
- **WHEN** вычисляются `menuActions()` и `View()`
- **THEN** `menuActions()` возвращает не более 9 пунктов, а `View()` не содержит статической строки `Команды: ctx open`

### Requirement: Пошаговый индикатор четырехэтапного внедрения и контекстные действия
Встроенный TUI SHALL вычислять состояние четырехэтапного внедрения на основе `brief` и `workDir`:
1. Подключение к Hub (`brief.ControlPlane.Reachable`),
2. Инициализация репозитория (в `workDir` существует `.agents/hooks.json`, `.codex/hooks.json`, `.openspec` или `openspec/`),
3. Завершение Brownfield Discovery (`discovery_state` не равно ни `needs_discovery`, ни `partial`),
4. Готовность к работе (все три этапа завершены).

Пока завершены не все три этапа, заголовок встроенного TUI SHALL отрисовывать компактный однострочный индикатор прогресса внедрения с использованием пятицветной семантической палитры темы, а главное меню SHALL выводить контекстное первое рекомендуемое действие для текущего незавершенного этапа (подсказка настройки/диагностики Hub, встроенный `ctx init` через `ctxclient.InitRepoHooks` или встроенный Brownfield Discovery через `openspec.DiscoverRepository`), сохраняя ограничение не более 9 пунктов меню и нормализацию русских горячих клавиш. Когда все три этапа завершены, индикатор внедрения и пункты меню, относящиеся только к внедрению, SHALL скрываться, чтобы не создавать визуальный шум.

#### Scenario: Недоступный Hub показывает активный шаг 1 и подсказку настройки
- **GIVEN** снимок брифинга с `ControlPlane.Reachable == false`
- **WHEN** вычисляются `View()` и `menuActions()`
- **THEN** заголовок отрисовывает компактный индикатор внедрения с Hub в качестве текущего шага, а меню выводит подсказку по настройке/диагностике Hub с командой `ctx setup --url ... --token-stdin`

#### Scenario: Доступный Hub при неинициализированном репозитории показывает активный шаг 2 и встроенное действие init
- **GIVEN** снимок брифинга с `ControlPlane.Reachable == true` и каталог `workDir` без `.agents/hooks.json`, `.codex/hooks.json`, `.openspec` или `openspec/`
- **WHEN** вычисляются `View()` и `menuActions()`
- **THEN** заголовок отрисовывает `[✓] Hub` и `[→] Init`, а первым рекомендуемым пунктом меню является `Инициализировать репозиторий (ctx init)`, запускающий `ctxclient.InitRepoHooks`

#### Scenario: Инициализированный репозиторий с требуемым discovery показывает активный шаг 3 и встроенное действие discover
- **GIVEN** снимок брифинга с `ControlPlane.Reachable == true`, инициализированный репозиторий и `DiscoveryState.Status`, равный `needs_discovery` или `partial`
- **WHEN** вычисляются `View()` и `menuActions()`
- **THEN** заголовок отрисовывает `[✓] Hub`, `[✓] Init` и `[→] Discovery`, а первым рекомендуемым пунктом меню является `Запустить Brownfield Discovery (ctx agent discover)`, запускающий `openspec.DiscoverRepository`

#### Scenario: Завершение всех этапов внедрения скрывает индикатор внедрения
- **GIVEN** снимок брифинга с `ControlPlane.Reachable == true`, инициализированный репозиторий и `DiscoveryState.Status`, равный `complete` (или `greenfield` / `nil`)
- **WHEN** вычисляются `View()` и `menuActions()`
- **THEN** заголовок опускает строку прогресса внедрения `Внедрение:`, и в меню не добавляются пункты настройки/инициализации/discovery, относящиеся только к внедрению

### Requirement: Snapshot loading timeout budget and concurrent review fetch without starvation
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) loads the TUI snapshot, it SHALL allocate a context timeout budget sufficient for `ctxclient.BuildBrief` plus follow-up Hub review queries (at least `8s`, replacing the starved `3s` timeout).
When `brief.ControlPlane.Reachable` is true, `loadSnapshotCmd` SHALL fetch `ListProposals` and `ListSpecs` concurrently using `sync.WaitGroup` with bounded per-call timeouts and deterministic ordering (proposals followed by unapproved specs) so Hub latency does not starve review items.

#### Scenario: TUI snapshot succeeds and loads review items when Hub and brief calls take over 2 seconds
- **GIVEN** a local test git repository and an `httptest.Server` serving health, proposals, inbox, leases, and specs with moderate latency
- **WHEN** `Model.loadSnapshotCmd()` executes
- **THEN** `snapshotMsg` completes with `err == nil`, a non-nil `brief`, and both pending proposals and unapproved specs in `reviewItems`

### Requirement: Post-cleanup workDir reset to repository root in inline TUI
When `Model.runDoneOption` (`internal/tui/inlinehelper/modes.go`) completes `ctxclient.FinishChange` with `res.CleanedUp == true`, it SHALL emit `actionDoneMsg` with `refresh: true` and `goToMenu: true` so the TUI triggers a state refresh after deleting the active worktree.
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) runs on the Bubble Tea update loop and detects that `m.workDir` no longer exists on disk, it SHALL synchronously resolve the surviving main repository root (checking `m.cfg.WorkDir`, surviving `.git` ancestors of `m.workDir`, and `m.brief.LinkedWorktrees` via `ctxclient.ListWorktrees`), reset `m.workDir` to that repository root on the main goroutine without data races, and refresh the snapshot from the repository root so subsequent TUI operations do not run in a deleted directory.

#### Scenario: Finishing and cleaning up the active linked worktree resets m.workDir to the repository root
- **GIVEN** an inline TUI `Model` whose `m.workDir` points to a linked feature worktree `.worktrees/feat-demo` with a ready-to-finish change
- **WHEN** `runDoneOption(1)` executes `FinishChange` with `Merge: true, Cleanup: true` (`res.CleanedUp == true`) and the resulting `actionDoneMsg` is processed by `Model.Update`
- **THEN** `m.workDir` is reset to the surviving main repository root on disk
- **AND** `Model.Update` triggers a snapshot refresh against that repository root with no data race under `-race`
