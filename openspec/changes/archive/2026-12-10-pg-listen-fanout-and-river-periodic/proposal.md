# Proposal: PG LISTEN/NOTIFY Fan-Out Broker and Incremental River Reconciliation

## Why

1. `PGStore.SubscribeEvents(ctx)` currently acquires a dedicated connection from `pgxpool.Pool` for every active SSE/event subscriber and holds it for the lifetime of the subscription. Under concurrent clients, this exhausts the connection pool and starves regular SQL queries.
2. `ReconcileAuthoritativeProjections` currently re-publishes every owned URI on every periodic River tick, even when the URI is already `confirmed` and unchanged, creating unnecessary load on OpenViking and the database.
3. `SyncSourceWorker.Work` and `ReconcilePublicationsWorker.Work` discard the underlying error via `errors.New(...)`, making root-cause inspection via `errors.Is`/`errors.As` impossible.

## What Changes

- Introduce a single-connection PostgreSQL `LISTEN/NOTIFY` fan-out broker (`pgEventFanout`) in `internal/store/postgres_fanout.go` wired into `PGStore`:
  - Lazy start on the first `SubscribeEvents(ctx)` call.
  - Uses one dedicated `pgx.Conn` (outside `pgxpool`) with exponential backoff auto-reconnect on disconnect.
  - Subscribers register buffered channels and unsubscribe on context cancellation or explicit cancel without consuming `pgxpool` connections.
  - Non-blocking delivery so slow subscribers cannot stall the broker or other subscribers.
  - Clean shutdown via `PGStore.Close()`.
- Make `ReconcileAuthoritativeProjections` incremental by default: skip URIs that are already `confirmed` and unchanged, processing only `pending`, `degraded`, or stale entries, while providing `ReconcileAuthoritativeProjectionsWithOptions` with a `FullSweep` flag for full convergence sweeps.
- Preserve underlying error causes in `SyncSourceWorker.Work` and `ReconcilePublicationsWorker.Work` using `%w` error wrapping while keeping worker error messages sanitized.

## Impact

- `internal/store/postgres.go`, `internal/store/postgres_fanout.go`, `internal/store/postgres_fanout_test.go`
- `internal/jobs/publication_reconciler.go`, `internal/jobs/publication_reconciler_test.go`
- `internal/jobs/sync_worker.go`, `internal/jobs/sync_worker_test.go`
