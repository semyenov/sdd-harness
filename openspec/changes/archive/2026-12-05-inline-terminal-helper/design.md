# Проектирование: Inline terminal helper по умолчанию для ctx

## Context

`ctx` уже использует `charm.land/bubbletea/v2`, `charm.land/bubbles/v2/textinput` и `charm.land/lipgloss/v2` в `go.mod`. Использование Bubble Tea v2 с `v.AltScreen = false` дает полноценную интерактивность (стрелки, ввод текста, асинхронные операции без зависания) без полноэкранного перехвата терминала.

## Code Map

- `internal/tui/inlinehelper/helper.go` — `Config`, `Result`, `Model`, состояния (`modeMenu`, `modeWorktrees`, `modeStart`, `modeApprove`, `modeDone`, `modeSearch`), асинхронные команды `tea.Cmd`, обработка клавиш и функция `Run(cfg, in, out)`.
- `internal/tui/inlinehelper/view.go` — компактный рендер inline-блока (шапка, блок результата, текущее меню/форма, строка подсказок) с `AltScreen = false`.
- `internal/tui/inlinehelper/helper_test.go` — детерминированные юнит-тесты state machine (`Init`/`Update`/`View`): `AltScreen == false`, переключение агента `Tab`, возврат в меню после `sync`/`search`/`approve`, передача `Result.LaunchAgent` при выборе запуска агента и создании фичи.
- `cmd/ctx/main.go` — `HelperCmd` (скрытая команда для `ctx` без аргументов в TTY), обновление `runCLI` и `conciseUsage`.

## Decisions

1. **Inline-only (`v.AltScreen = false`)**: помощник рисует компактный блок прямо в текущем потоке терминала и при выходе очищает временное меню (оставляя при необходимости одну строку резюме о запуске агента).
2. **Нативный handoff TTY**: вместо вложенного PTY `Model` выставляет `Result{LaunchAgent: true, Agent: ..., WorkDir: ...}` и возвращает `tea.Quit`. После завершения `tea.Program` `HelperCmd` запускает `ChatCmd.Run(cli)` напрямую на `os.Stdin`/`os.Stdout`/`os.Stderr`.
3. **Цикл быстрых действий**: операции `sync`, `approve`, `reject`, `search`, `done`, `web`, `next` (не требующие агента) выполняются асинхронно внутри `Model`, показывают компактный результат, обновляют сводку `BuildBrief` и возвращают пользователя в меню до `q`/`Esc`/`Ctrl+C`.
4. **Старый TUI сохранен**: `ctx tui` и `ctx tui --opentui` остаются без изменений.

## Spec Change Log

- Исходная версия спецификации `inline-terminal-helper`.

## Review Triage Log

- Будет заполнен по результатам проверки.
