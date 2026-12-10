# Tasks: OpenViking Provenance Gate

- [x] Создать OpenSpec-спецификацию в `openspec/changes/openviking-provenance-gate/`.
- [x] Реализовать `ProvenanceMeta`, `ErrUntrustedWriteBlocked`, `ErrInvalidProvenance`, `ValidateWriteProvenance` и `TagTrustTier` в `internal/openviking/provenance_gate.go`.
- [x] Покрыть все сценарии спецификации unit-тестами в `internal/openviking/provenance_gate_test.go`.
- [x] Выполнить проверку `go test -race ./internal/openviking/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
