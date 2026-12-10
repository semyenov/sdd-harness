# Tasks: Bi-Temporal Memory Metadata in OpenViking

- [x] Author OpenSpec change (`proposal.md`, `design.md`, `tasks.md`, `specs/bitemporal-memory/spec.md`)
- [x] Implement `TemporalRecord` and thread-safe `TemporalStore` (`Upsert`, `Supersede`, `ActiveAt`) in `internal/openviking/bitemporal.go`
- [x] Add unit tests in `internal/openviking/bitemporal_test.go` covering `Upsert`, `Supersede`, point-in-time queries, and concurrent access
- [x] Verify with `go test -race ./internal/openviking/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`
