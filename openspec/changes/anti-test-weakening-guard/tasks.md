# Tasks: Anti-Test-Weakening Guard (Go AST)

- [x] Создать OpenSpec-изменение `openspec/changes/anti-test-weakening-guard/` (`proposal.md`, `design.md`, `tasks.md`, `specs/test-guard/spec.md`).
- [x] Реализовать `CheckTestWeakening` и типы находок в `internal/openspec/test_weakening_guard.go`.
- [x] Добавить unit-тесты в `internal/openspec/test_weakening_guard_test.go`, покрывающие все `Scenario:` и позитивные кейсы рефакторинга.
- [x] Прогнать `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
