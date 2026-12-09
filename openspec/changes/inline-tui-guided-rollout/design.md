# Design: inline-tui-guided-rollout

## Architecture

### Rollout state detection (`helper.go`)

В `internal/tui/inlinehelper/helper.go` добавляется структура `rolloutState` и метод `(m *Model) rolloutState() rolloutState`, вычисляющий 4 последовательных этапа внедрения по текущим `m.brief` и `m.workDir`:

- `HubReady`: `m.brief != nil && m.brief.ControlPlane.Reachable`.
- `RepoInitialized`: проверка наличия хотя бы одного из путей относительно `m.workDir`: `.agents/hooks.json`, `.codex/hooks.json`, `.openspec`, `openspec`.
- `DiscoveryReady`: `m.brief != nil` и (`m.brief.DiscoveryState == nil` либо `Status` не равен `needs_discovery` и `partial`).
- `Stage` (`rolloutStage`):
  - `rolloutNeedHub` — `!HubReady`
  - `rolloutNeedInit` — `HubReady && !RepoInitialized`
  - `rolloutNeedDiscovery` — `HubReady && RepoInitialized && !DiscoveryReady`
  - `rolloutReady` — все 3 этапа пройдены (`HubReady && RepoInitialized && DiscoveryReady`).

### Header progress bar (`view.go`)

В `renderHeader` после строки статуса выводится компактная однострочная полоса прогресса внедрения, **только если** `m.brief != nil` и `st.Stage != rolloutReady`:
- Пройденный шаг рендерится через `m.theme.OK` (`[✓] Hub`),
- Текущий активный шаг — через `m.theme.Cursor` / `m.theme.Warn` (`[→] Init`),
- Будущий шаг — через `m.theme.Muted` (`[ ] Discovery`).
- При `rolloutReady` строка внедрения не рендерится (zero noise).

### Contextual menu recommendations and inline actions (`update.go`, `commands.go`)

В `menuActions()` (с сохранением лимита не более 9 пунктов меню и приоритетом разблокировки аудита):
- При `rolloutNeedHub`: добавляется первый рекомендуемый пункт меню `Подключить Hub (ctx setup / ctx doctor)` с подсказкой `ctx setup --url ... --token-stdin`, запуск которого выполняет `doctorCmd()` и выводит подсказку по `ctx setup`.
- При `rolloutNeedInit`: добавляется первый рекомендуемый пункт меню `Инициализировать репозиторий (ctx init)`, который запускает `initRepoCmd()` -> `ctxclient.InitRepoHooks(ctx, ctxclient.InitRepoOptions{RepoDir: workDir})` и обновляет снимок состояния.
- При `rolloutNeedDiscovery`: добавляется первый рекомендуемый пункт меню `Запустить Brownfield Discovery (ctx agent discover)`, который запускает `discoverRepoCmd()` -> `openspec.DiscoverRepository(ctx, workDir)` и выводит компактный отчет (языки, модули, тесты, недостающие артефакты) прямо в TUI.
- При `rolloutReady`: дополнительные пункты внедрения не добавляются.

### Verification & Constraints

- Русская раскладка хоткеев (`normalizeNavKey`) и 5-цветная палитра `theme.go` остаются без изменений.
- Юнит-тесты в `internal/tui/inlinehelper/helper_test.go` покрывают все 4 состояния (`rolloutNeedHub`, `rolloutNeedInit`, `rolloutNeedDiscovery`, `rolloutReady`), скрытие баннера при готовности и отсутствие лишнего шума, а также выполнение `init` и `discover` из меню.
