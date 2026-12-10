# control-plane Specification Delta

## ADDED Requirements

### Requirement: Single-Connection PG LISTEN/NOTIFY Fan-Out Broker
`PGStore.SubscribeEvents(ctx)` SHALL multiplex PostgreSQL `LISTEN sdd_events` notifications through a single dedicated connection per `PGStore` instead of acquiring a `pgxpool` connection per subscriber. The broker SHALL start lazily on the first subscriber, reconnect with exponential backoff on connection failure, deliver notifications without blocking on slow subscribers, unsubscribe on context cancellation, and shut down cleanly on `PGStore.Close()`.

#### Scenario: Multiple subscribers share one fan-out broker
- **WHEN** multiple callers invoke `SubscribeEvents(ctx)` on the same `PGStore`
- **THEN** all active subscribers receive broadcast event sequence numbers through their buffered channels without acquiring additional `pgxpool` connections

#### Scenario: Slow subscriber does not block fast subscribers
- **WHEN** one subscriber's buffered channel is full and a new notification arrives
- **THEN** the broker drops the notification for the full subscriber and delivers it to other subscribers without blocking

#### Scenario: Context cancellation unsubscribes and closes channel
- **WHEN** a subscriber's context is cancelled or its cancel function is invoked
- **THEN** the subscriber is removed from the broker and its channel is closed

#### Scenario: Broker close shuts down listener and subscribers
- **WHEN** `PGStore.Close()` is called
- **THEN** the background listener stops and all active subscriber channels are closed

### Requirement: Incremental Publication Reconciliation
`ReconcileAuthoritativeProjections` SHALL operate incrementally by default, skipping owned URIs that are already `confirmed` and unchanged, while supporting an optional full sweep mode (`ReconcileOptions{FullSweep: true}`) for full convergence.

#### Scenario: Incremental reconciliation skips confirmed unchanged URIs
- **WHEN** `ReconcileAuthoritativeProjections` runs and an owned URI is already `confirmed` with matching revision
- **THEN** `PutResource` is not called for that URI and `summary.Skipped` is incremented

#### Scenario: Full sweep re-publishes confirmed URIs
- **WHEN** `ReconcileAuthoritativeProjectionsWithOptions` runs with `FullSweep: true`
- **THEN** confirmed URIs are re-published to converge delayed remote writes

### Requirement: River Worker Error Cause Preservation
`SyncSourceWorker.Work` and `ReconcilePublicationsWorker.Work` SHALL preserve the underlying error cause in the returned error chain (`errors.Is`/`errors.As`) while keeping emitted error messages sanitized.

#### Scenario: Worker preserves error cause for inspection
- **WHEN** `SyncSourceWorker.Work` or `ReconcilePublicationsWorker.Work` fails
- **THEN** the returned error wraps the underlying cause so `errors.Is` matches the root error while `Error()` does not leak raw credentials
