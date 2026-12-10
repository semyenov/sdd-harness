# Tasks: Spec-to-Code Drift Detection and Short-Term Rework Telemetry

- [x] Создать OpenSpec-изменение `openspec/changes/spec-drift-and-rework-telemetry/` (`proposal.md`, `design.md`, `tasks.md`, `specs/spec-drift/spec.md`)
- [x] Реализовать `DetectSpecDrift` и `ComputeShortTermChurn` в `internal/openspec/spec_drift.go`
- [x] Покрыть все сценарии и граничные случаи unit-тестами в `internal/openspec/spec_drift_test.go`
- [x] Проверить `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`
