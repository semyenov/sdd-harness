# Tasks: IFC Taint-теги и capability-ворота в ctx hook

- [x] Создать OpenSpec-изменение `openspec/changes/ifc-taint-capability-gate/` (`proposal.md`, `design.md`, `tasks.md`, `specs/ifc-taint/spec.md`).
- [x] Реализовать типы IFC taint и `EvaluateIFCCapabilityGate` в `internal/harness/ifc_taint.go`.
- [x] Добавить опциональное поле `Taint *SessionTaintState` в `ToolCheckInput` и интегрировать `EvaluateIFCCapabilityGate` в `PolicyEngine.Evaluate` (`internal/harness/policy.go`).
- [x] Добавить unit-тесты и benchmark (`<1 ms`) в `internal/harness/ifc_taint_test.go`.
- [x] Выполнить проверку: `go test -race ./internal/harness/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
