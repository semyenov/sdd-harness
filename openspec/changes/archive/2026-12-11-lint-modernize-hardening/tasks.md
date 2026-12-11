# Tasks: lint-modernize-hardening

- [x] Заменить `strings.Index` на `strings.Cut` в `cmd/ctx/apply_test.go:223`.
- [x] Перевести 3 горутины в `internal/harness/engine_race_test.go` на `wg.Go`.
- [x] Перевести цикл на `range` и 3 проверки на `slices.ContainsFunc` в `internal/harness/policy_shell.go`.
- [x] Прогнать `ctx agent check --dir .` и `ctx agent arch check --dir .` до 100% PASS.
