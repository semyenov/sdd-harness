# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Bounded SSE response header timeout and non-200 body draining
When `Client.StreamEvents` (`internal/ctxclient/sse.go`) opens an SSE stream, it MUST use a cloned `*http.Transport` configured with a bounded `ResponseHeaderTimeout` (default `15s`, overridable via `SSEOptions.ResponseHeaderTimeout`) without mutating `http.DefaultTransport` or the caller's `Client.HTTP.Transport`, so stalled servers that accept TCP without sending HTTP headers trigger timeout and reconnect instead of blocking forever.
When `streamOnce` or `ListEventsOnce` receives a non-200 (or `>= 400`) HTTP response, it SHALL read a capped error body (up to `4096` bytes), drain any small remainder up to a safe cap before closing `resp.Body` for connection reuse, and populate `*APIError.Body` with the trimmed non-empty response body (falling back to `resp.Status`).

#### Scenario: Stalled SSE response headers trigger timeout and reconnect
- **GIVEN** an `httptest.Server` whose first `/api/v1/events` request blocks before writing response headers and whose second request streams a valid SSE event
- **WHEN** `Client.StreamEvents` runs with a short `ResponseHeaderTimeout` and `InitialBackoff`
- **THEN** the first attempt times out and emits `SSEReconnecting`
- **AND** the second attempt connects and delivers the SSE event

#### Scenario: Non-200 SSE response drains capped body and surfaces error text
- **GIVEN** an `httptest.Server` returning HTTP `503` with response body `backend overloaded` on `/api/v1/events`
- **WHEN** `streamOnce` or `ListEventsOnce` calls `/api/v1/events`
- **THEN** the returned `*APIError` has `StatusCode == 503` and `Body` containing `backend overloaded`
- **AND** the response body is drained and closed within the bounded read cap

### Requirement: Parallel post-health Hub queries in BuildBrief
When `BuildBriefWithOptions` (`internal/ctxclient/brief.go`) receives a healthy response from `client.Health`, it SHALL execute the three independent post-health Hub queries (`client.ListProposals` for pending proposals, `GET /api/v1/inbox?scope=mine`, and `GET /api/v1/leases?active_only=true`) concurrently using `sync.WaitGroup`.
Each goroutine MUST apply its own bounded per-call timeout (`1500ms`) derived from `ctx` and MUST write exclusively to its own local variable, assigning results to `cpSummary` and `activeLeases` only after `Wait()` completes so execution is race-free under `go test -race`.

#### Scenario: BuildBrief runs post-health Hub queries concurrently without data races
- **GIVEN** an `httptest.Server` where `/api/v1/proposals`, `/api/v1/inbox`, and `/api/v1/leases` each delay `150ms` before returning valid JSON payloads
- **WHEN** `BuildBrief` runs against that server under `-race`
- **THEN** `PendingProposals`, `OpenInboxCount`, and `ActiveLeases` are all populated accurately
- **AND** total post-health wall time is materially shorter than the sum of all three sequential delays
