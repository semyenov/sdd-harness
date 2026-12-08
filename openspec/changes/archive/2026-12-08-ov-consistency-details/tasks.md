# Tasks: ov-consistency-details

- [x] 1. Добавить поле `Breakdown map[string]int` в `ConsistencyReport` (`internal/openviking/interfaces.go`) и расширить `parseConsistencyReport` в `internal/openviking/observer.go` для разбора категорий расхождений (`fs_only`, `vector_only`, `missing_in_vector`, `missing_in_fs`, `drifted`, `stale`, `unindexed`, `details`) и генерации `Summary`
- [x] 2. Добавить unit-тесты в `internal/openviking/observer_test.go` на все форматы ответа `CheckConsistency` и выполнить `go vet ./...`, `go test -race ./internal/openviking/...` и `ctx agent spec validate`
