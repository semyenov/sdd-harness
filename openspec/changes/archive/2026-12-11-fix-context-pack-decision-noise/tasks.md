# Tasks: fix-context-pack-decision-noise

- [x] 1. Обновить `internal/contextpack/pack.go`: вычислять `query` до шага `team_decision` и выполнять безусловный подмес до 3 `teamDecisions` только при `query == ""`.
- [x] 2. Добавить тесты в `internal/contextpack/pack_test.go` для обоих сценариев (`query != ""` без нерелевантных `team_decision` и `query == ""` с подмесом `team_decision`) и проверить существующие тесты `internal/contextpack/...`.
- [x] 3. Прогнать `go test -race ./internal/contextpack/...`, `ctx agent spec validate` и `ctx agent arch check`.
