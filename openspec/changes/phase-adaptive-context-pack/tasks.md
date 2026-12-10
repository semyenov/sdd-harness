# Tasks: phase-adaptive-context-pack (SDD-23)

1. [ ] Реализовать `internal/contextpack/phase_scope.go` (`ClassifyFreshness`, `ScoreForPhaseAndScope`, `FilterAndRankCandidates`).
2. [ ] Добавить unit-тесты `internal/contextpack/phase_scope_test.go`.
3. [ ] Прогнать `go test -race ./internal/contextpack/...`, `ctx agent spec validate`, `ctx agent arch check`.
4. [ ] Опубликовать `CHECKPOINT 2` и после приёмки закрыть `SDD-23` через `ctx agent close --change phase-adaptive-context-pack`.
