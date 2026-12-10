# Tasks: Spec-Derived Property-Based Testing (Invariant Blocks)

- [x] Создать OpenSpec-изменение `openspec/changes/spec-derived-pbt-invariants/` (`proposal.md`, `design.md`, `tasks.md`, `specs/pbt-invariants/spec.md`).
- [x] Реализовать `ParseSpecInvariants` и `CheckInvariantTestCoverage` в `internal/openspec/invariant_spec.go`.
- [x] Добавить unit-тесты в `internal/openspec/invariant_spec_test.go`, покрывающие парсинг и AST-проверку покрытия.
- [x] Выполнить `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate` и `go run ./cmd/ctx agent arch check --dir .`.
