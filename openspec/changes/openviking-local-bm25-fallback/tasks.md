# Tasks: Local Pure-Go BM25 Degraded Fallback for OpenViking

- [x] Create OpenSpec change `openspec/changes/openviking-local-bm25-fallback/` (`proposal.md`, `design.md`, `tasks.md`, `specs/openviking-resilience/spec.md`)
- [x] Add `Degraded bool` field to `SemanticHit` in `internal/openviking/interfaces.go`
- [x] Implement pure-Go in-memory BM25 index in `internal/openviking/bm25_fallback.go`
- [x] Wire automatic cache warming and degraded failover in `internal/openviking/client.go` and `internal/openviking/search.go`
- [x] Add unit tests in `internal/openviking/bm25_fallback_test.go` covering BM25 ranking, filters, and failover on OpenViking errors
- [x] Verify with `go test -race ./internal/openviking/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`
