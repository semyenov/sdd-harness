# Tasks: fix-openviking-proposal-publish

## Phase 1: Implementation

- [x] **1.1 Expand OpenViking path-busy detection, retry budget, and write timeout**
  - Update `isPathBusyErr` in `internal/openviking/resilience.go` to treat `HTTP 409` with `CONFLICT`, `resourcebusy`, `locked`, `path_busy`, or `busy` as retryable path-busy errors.
  - Increase `doWithPathBusyRetry` / `doSDKWriteRetry` default max attempts to `10` with `MaxInterval = 2s` while honoring `opCtx` deadline.
  - Increase `defaultWriteTimeout` in `internal/openviking/client.go` from `15s` to `30s`.
  - Verify: `go test -race ./internal/openviking/...`

- [x] **1.2 Add zero-PII logging and 503/502 error mapping in approveProposalCore**
  - Log `PutResource` failures in `internal/api/decision_actions.go` via `slog.WarnContext` with `proposal_id`, `viking_uri`, and sanitized `err` (no raw title, body, PII, or secrets).
  - Map `openviking.ErrPathBusy` and `openviking.ErrUnavailable` to `503 Service Unavailable` with a clear retryable message, keeping `502 Bad Gateway` for other errors and preserving recoverable `ProposalPublishing` retry.
  - Verify: `go test -race ./internal/api/...`

- [x] **1.3 Add OpenViking resilience unit tests**
  - Add unit tests in `internal/openviking/client_test.go` covering `isPathBusyErr` (`409 CONFLICT` / `ResourceBusyError` / `locked`), capped backoff retry, context deadline cancellation, `defaultWriteTimeout == 30s`, and circuit breaker non-tripping on `409`.
  - Verify: `go test -race -v ./internal/openviking/...`

- [x] **1.4 Add proposal publish API resilience tests and run full verification**
  - Create `internal/api/proposal_publish_resilience_test.go` covering `503` on `ErrPathBusy` / `ErrUnavailable`, `502` on other errors, zero-PII `slog.WarnContext` output, and idempotent retry from `ProposalPublishing` to `ProposalApproved`.
  - Run `go vet ./...`, `go test -race ./internal/openviking/... ./internal/api/...`, and `ctx agent spec validate --dir . --change fix-openviking-proposal-publish`.
