# Предложение: Улучшение inline terminal helper и CLI-форм на базе Charm v2 и huh/v2

## Why

Базовый `internal/tui/inlinehelper` уже работает в inline-режиме (`AltScreen=false`), но использует лишь малую часть возможностей стека Charm v2:
- захардкоженные ANSI-цвета ломают контраст на светлых терминалах;
- результаты быстрых действий (`sync`, `search`, `approve`, `check`) исчезают при следующем действии или выходе;
- при ожидании сети отображается статичный текст без спиннера и прогресса вкладки терминала;
- в полях ввода не проброшен нативный `tea.View.Cursor`, что ухудшает ввод кириллицы/IME;
- предпросмотр спецификаций и предложений перед утверждением обрезает сырой Markdown до 320 символов без прокрутки;
- отдельная команда `ctx approve` в терминале требует двух вызовов (`ctx approve`, затем `ctx approve <id>`) и ручного ввода `y`.

## What Changes

1. Перевести `internal/tui/inlinehelper` на идиоматичные паттерны Charm v2:
   - Адаптивная тема `LightDark` через `tea.RequestBackgroundColor`, `tea.BackgroundColorMsg` и `lipgloss.LightDark(isDark)`.
   - Сохранение завершенных результатов быстрых действий в обычный scrollback терминала через `tea.Println(...)`.
   - Живой спиннер (`bubbles/v2/spinner`), прогресс-бар и статус вкладки терминала (`tea.View.ProgressBar`, `tea.View.ProgramStatus`).
   - Нативный курсор терминала (`SetVirtualCursor(false)` + проброс `tea.View.Cursor` со смещением `(X, Y)`).
   - Рендеринг Markdown в `modeApproveDetail` через `charm.land/glamour/v2` с прокруткой в `bubbles/v2/viewport`.
   - Адаптивная строка подсказок через `bubbles/v2/help` + `bubbles/v2/key` (переключение полной справки по `?`) и табличное выравнивание колонок через `lipgloss/v2/table`.
2. Добавить зависимость `charm.land/huh/v2` и использовать ее для интерактивных inline-форм в `ctx approve` и `ctx reject` при запуске в TTY:
   - `ctx approve` без аргументов в TTY открывает inline-выбор (`huh.NewSelect`) с фильтрацией, предпросмотром Markdown (`glamour/v2`) и подтверждением (`huh.NewConfirm`), отправляя точный `expected_sha256` (+ `expected_revision`).
   - Вне TTY и при `-y`/`--json` сохраняется прежнее неинтерактивное поведение.

## Boundaries & Constraints

- **Always:**
  - Сохранять `AltScreen = false` в `inlinehelper` и нативный handoff TTY для агентов.
  - Отправлять точные `expected_sha256` и `expected_revision` во всех путях утверждения/отклонения.
  - Оставлять `cmd/harness-hook` полностью stdlib-only (никаких зависимостей Charm в `cmd/harness-hook`).
- **Ask First:**
  - Не менять поведение `ctx agent ...` (он остается строго неинтерактивным).
- **Never:**
  - Не вызывать `huh` вне интерактивного TTY.
  - Не печатать секреты, токены или `.context/session.json`.

## Impact

- `go.mod`, `go.sum` — добавлена зависимость `charm.land/huh/v2`.
- `internal/tui/inlinehelper/{theme.go,helper.go,view.go,helper_test.go}` — все 6 улучшений Charm v2.
- `cmd/ctx/human_cmd.go` — интерактивный `huh/v2` + `glamour/v2` в `ctx approve` / `ctx reject` при запуске в TTY.
