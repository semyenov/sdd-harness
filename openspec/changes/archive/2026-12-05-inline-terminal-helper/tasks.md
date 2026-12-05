# Задачи: inline-terminal-helper

- [x] Реализовать `internal/tui/inlinehelper/helper.go` (state machine, асинхронные операции, нативный handoff `Result`)
- [x] Реализовать `internal/tui/inlinehelper/view.go` (компактный inline рендер с `AltScreen = false`)
- [x] Подключить inline helper действием по умолчанию для `ctx` в TTY в `cmd/ctx/main.go`, сохранив `ctx tui`
- [x] Написать тесты `internal/tui/inlinehelper/helper_test.go` и обновить тесты в `cmd/ctx/`
- [x] Прогнать `make check` и `go test -race -count=1 ./cmd/harness-hook/...`, пересобрать локально и в Docker
