# Tasks: Pure-Go мутационное тестирование (gremlins) как верификационный гейт

- [x] 1. Создать OpenSpec-изменение `openspec/changes/mutation-testing-gate/` (`proposal.md`, `design.md`, `tasks.md`, `specs/mutation-gate/spec.md`).
- [x] 2. Реализовать `MutationGateConfig`, `MutationResult`, `ParseGremlinsOutput` и `ShouldRunMutationGate` в `internal/harness/mutation_gate.go`.
- [x] 3. Добавить unit-тесты в `internal/harness/mutation_gate_test.go`, покрывающие все OpenSpec сценарии.
- [x] 4. Выполнить верификацию: `go test -race ./internal/harness/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
