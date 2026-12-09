# Tasks: inline-tui-guided-rollout

- [x] Заполнить OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `specs/inline-tui-polish/spec.md`) и провалидировать изменение
- [x] Добавить определение 4 этапов внедрения (`rolloutState`) в `internal/tui/inlinehelper/helper.go`
- [x] Добавить компактный однострочный индикатор внедрения в `internal/tui/inlinehelper/view.go` со скрытием при полной готовности
- [x] Добавить рекомендуемые пункты меню и inline-команды (`initRepoCmd`, `discoverRepoCmd`) в `internal/tui/inlinehelper/update.go` и `internal/tui/inlinehelper/commands.go`
- [x] Добавить тесты для всех 4 состояний внедрения, скрытия при готовности и inline-действий в `internal/tui/inlinehelper/helper_test.go`
- [x] Выполнить `go vet ./...`, `go test -race ./internal/tui/...` и `ctx agent arch check`
