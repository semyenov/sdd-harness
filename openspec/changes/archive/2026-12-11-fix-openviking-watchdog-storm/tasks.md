# Tasks: fix-openviking-watchdog-storm

- [x] 1. Обновить `internal/openviking/client.go`: добавить `scanTimeout()` и передавать `TreeOptions{LevelLimit: 16, NodeLimit: 10000, IncludeAbstract: false, IncludeOverview: false}` с `scanTimeout()` в `Client.Tree`.
- [x] 2. Обновить `internal/openviking/observer.go`: использовать `c.scanTimeout()` в `Client.CheckConsistency`.
- [x] 3. Обновить `internal/openviking/watchdog.go`: нормализовать URI в `findMissingMaterials` и добавить защиту от урезанного `Tree` (`Glob` fallback + пробный `Stat` против ложной массовой перезаливки).
- [x] 4. Добавить unit-тесты в `internal/openviking/watchdog_test.go` и прогнать `go test -race ./internal/openviking/...`, `ctx agent spec validate`, `ctx agent arch check`.
