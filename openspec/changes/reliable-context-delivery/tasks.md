# Tasks

## 1. Publication recovery slice

- [ ] 1.1 Add PostgreSQL URI ownership, publication intents and atomic version, spec revision and logical event transactions; verify with `go test ./internal/store/...` and PostgreSQL migration/integration tests including rollback and concurrent claims.
- [ ] 1.2 Implement explicit administrative ownership transfer and sanitized collision status; verify with `go test ./internal/api/... ./internal/store/...` and database integration tests.
- [ ] 1.3 Retry and periodically reconcile sanitized projections, including delayed older remote writes and unknown outcomes; verify with `go test ./internal/sources/... ./internal/jobs/...` and a delayed-write fault-injection test.
- [ ] 1.4 If strict remote fencing is proposed, document and verify the actual remote conditional-write wire contract using an OpenViking integration test; otherwise verify eventual convergence and degraded reporting with `go test ./internal/jobs/... ./internal/api/...`.

## 2. Durable audit slice

- [ ] 2.1 Specify `audit.v1` canonical payload serialization and producer provisioning in a protocol test fixture; implement authenticated producer-scoped IDs, payload collision rejection and atomic versioned acknowledgement; verify with `go test ./internal/store/... ./internal/api/...` and PostgreSQL integration tests.
- [ ] 2.2 Implement restricted durable daemon spool, exact acknowledgement validation, retry and restart recovery; verify with `go test ./internal/harness/...` including malformed acknowledgement, disk-full and lost-response tests.
- [ ] 2.3 Implement durable pre-action markers, atomic resolution and startup scanning, plus distinct pre-action denial and post-action gap recovery across adapters; verify with `go test ./internal/harness/... ./internal/adapters/... ./cmd/harness-hook/...` including crash before post hook and unreadable marker storage.

## 3. Durable SSE slice

- [ ] 3.1 Implement commit-visibility-ordered cursor assignment for all event and snapshot writers; verify with PostgreSQL integration tests that pause one transaction while another attempts to commit and `go test ./internal/store/...`.
- [ ] 3.2 Implement stream epoch, retention watermark, HTTP 409 gap/reset, immutable paginated recovery snapshots, bounded leases and race-free replay handoff; verify with `go test ./internal/api/...` and PostgreSQL integration tests including concurrent mutation, lease expiry, noncontiguous IDs and pruning.
- [ ] 3.3 Apply event effects idempotently before cursor checkpoint and implement atomic snapshot installation and leased gap recovery; verify with `go test ./internal/harness/...` using injected crashes, partial pages, expired lease, incompatible server, reset and restart tests.

## 4. Scheduling and end-to-end verification

- [ ] 4.1 Propagate source registration and partial sync/fanout failures while retaining safe retries; verify with `go test ./internal/api/... ./internal/jobs/...` and a River/PostgreSQL integration test.
- [ ] 4.2 Cover every delta scenario with automated tests, including no-sensitive-data assertions; run `go test ./...` and the PostgreSQL-backed integration test artifact.
- [x] 4.3 Validate the change with `go run ./cmd/ctx spec validate --dir .` before implementation approval and archive.
