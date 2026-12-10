# Tasks: openviking-provenance-gate-and-bitemporal

- [x] Create OpenSpec change artifacts in `openspec/changes/openviking-provenance-gate-and-bitemporal/`.
- [x] Add `WriteProvenance` alias and wire `ValidateWriteProvenance` into `Client.WriteResourceWithProvenance` (plus optional `EnforceProvenance` on `ClientConfig`).
- [x] Add unit tests in `internal/openviking/` verifying no-write-up blocking before HTTP calls and successful endorsed writes.
- [x] Add `ValidFrom`, `ValidUntil`, `SupersededBy` to `contracts.ADR` and `contracts.ADRUpsertInput`.
- [x] Add idempotent migration `internal/store/migrations/20261210090000_adr_bitemporal.sql`.
- [x] Update `internal/store/adrs_memory.go` and `internal/store/adrs_postgres.go` with bi-temporal fields and `SupersedeADR`.
- [x] Add unit tests in `internal/store/adrs_memory_test.go` for bi-temporal lifecycle and `SupersedeADR`.
- [x] Run `go vet` and `go test -race` on `internal/openviking/...`, `internal/contracts/...`, and `internal/store/...`.
