# Tasks: C3 Write-Scope Guard

- [x] Создать OpenSpec-изменение `openspec/changes/c3-write-scope-guard/` (`proposal.md`, `design.md`, `tasks.md`, `specs/c3-write-scope/spec.md`).
- [x] Добавить `AllowedWritePaths []string` и `FreezeContracts bool` в `ToolCheckInput` в `internal/harness/policy.go`.
- [x] Реализовать `internal/harness/c3_write_scope.go` с проверкой разрешённых префиксов записи и заморозки `openspec/specs/`.
- [x] Интегрировать проверку в `PolicyEngine.Evaluate` в `internal/harness/policy.go`.
- [x] Добавить unit-тесты в `internal/harness/c3_write_scope_test.go`, покрывающие все сценарии OpenSpec.
- [x] Прогнать `go test -race ./internal/harness/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
