# Tasks: ctx-inline-hints-refresh

- [x] 1. Обновить `conciseUsage` и передачу `SockPath`/`StateDir` в `HelperCmd.Run` в `cmd/ctx/main.go`, обновить тесты `cmd/ctx/main_test.go`
- [x] 2. Добавить read-only действие `doctor` (`ctxclient.RunDoctor`), обновить `Hint` пунктов меню, компактную строку inline CLI-подсказок и индикатор волн в `internal/tui/inlinehelper/{helper.go,view.go}` и тесты `helper_test.go`
- [x] 3. Обновить inline-контракт `buildGuidanceBlock` и `deriveNextStepHint` в `internal/harness/engine.go` (с лимитом `<= 1800` байт) и тесты `internal/harness/harness_test.go`
- [x] 4. Пройти `ctx agent check`, `go build ./...`, `ctx agent spec validate`, аудит `cmd/harness-hook` (stdlib-only) и двойное ревью (`Blind Hunter` + `Edge Case Hunter`)
