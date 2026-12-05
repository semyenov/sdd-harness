# Задачи: charm-v2-inline-helper-polish

- [x] Добавить `charm.land/huh/v2` в `go.mod` / `go.sum`
- [x] Создать `internal/tui/inlinehelper/theme.go` с адаптивной палитрой `lipgloss.LightDark` и `bubbles/v2/key` + `help.KeyMap`
- [x] Обновить `internal/tui/inlinehelper/{helper.go,view.go}`: `tea.RequestBackgroundColor`, `tea.Println`, `spinner`, `ProgressBar`/`ProgramStatus`, нативный `v.Cursor`, `glamour/v2` + `viewport`, `lipgloss/v2/table`, `help`
- [x] Подключить `huh/v2` (`NewSelect`, `NewConfirm`) и `glamour/v2` для TTY-режима `ctx approve` и `ctx reject` в `cmd/ctx/human_cmd.go`
- [x] Обновить тесты, прогнать `make check` + `go test -race -count=1 ./cmd/harness-hook/...`, проверить в реальном PTY и пересобрать локально и в Docker
