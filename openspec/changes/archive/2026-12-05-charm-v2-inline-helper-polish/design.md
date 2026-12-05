# Проектирование: Улучшение inline terminal helper и CLI-форм на базе Charm v2 и huh/v2

## Context

`sdd-harness` использует Charm v2 (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`) и добавляет `charm.land/huh/v2` для интерактивных inline-форм команд верхнего уровня `ctx`.

## Code Map

- `internal/tui/inlinehelper/theme.go` — адаптивная палитра `NewTheme(hasDark bool)` на базе `lipgloss.LightDark`, привязки клавиш `key.Binding` и `help.KeyMap` для каждого режима.
- `internal/tui/inlinehelper/helper.go` — `tea.RequestBackgroundColor` в `Init()`, обработка `tea.BackgroundColorMsg`, `spinner.Model`, `viewport.Model`, `help.Model`, `tea.Println` для фиксации результатов в scrollback, `SetVirtualCursor(false)` для нативного курсора.
- `internal/tui/inlinehelper/view.go` — `View()` с `AltScreen = false`, `ProgressBar`, `ProgramStatus`, пробросом `Cursor`, `glamour/v2` + `viewport` для `modeApproveDetail`, `lipgloss/v2/table` для списков worktree и утверждений, и `m.help.View(...)`.
- `internal/tui/inlinehelper/helper_test.go` — проверка `BackgroundColorMsg` (dark/light), `Cursor != nil` в текстовых режимах, `ProgressBar`/`ProgramStatus` во время `busy`, `tea.Println` команды после быстрых действий, прокрутки `viewport` в `modeApproveDetail` и `AltScreen == false`.
- `cmd/ctx/human_cmd.go` — интерактивный выбор и подтверждение в `ctx approve` и `ctx reject` через `huh.NewSelect` / `huh.NewConfirm` + `glamour/v2` в TTY с сохранением неинтерактивного поведения вне TTY.

## Decisions

1. **Прозрачный scrollback (`tea.Println`)**: успешные и ошибочные итоги быстрых действий печатаются через `tea.Println` над виджетом, а в самом виджете остается короткий статус последнего события — история терминала сохраняет результаты `search`, `sync`, `check`, `approve`, `done`, `web`.
2. **Адаптивность к теме терминала**: по умолчанию предполагается темная тема (`hasDark = true`), при получении `tea.BackgroundColorMsg` тема и стиль `glamour` (`"dark"`/`"light"`) мгновенно перестраиваются без блокирующего I/O.
3. **Нативный курсор (`View.Cursor`)**: для `slugInput`, `whyInput`, `searchInput` включен `SetVirtualCursor(false)` и вычисляется точное смещение `(X, Y)` строки ввода в отрендеренном фрагменте до поля.
4. **Безопасный `huh/v2` в TTY**: `huh.Form` запускается только когда `workbench.IsTerminal(inFile)` истинно и не заданы `--json`/`-y`; в тестах и скриптах без TTY используется детерминированный текстовый вывод/подтверждение.

## Spec Change Log

- Исходная версия спецификации `charm-v2-inline-helper-polish`.

## Review Triage Log

- Будет заполнен по результатам проверки.
