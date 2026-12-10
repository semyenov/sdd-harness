# Design: PG LISTEN/NOTIFY Fan-Out Broker and Incremental River Reconciliation

## 1. PG LISTEN/NOTIFY Fan-Out Broker

### Architecture
- `PGStore` owns a `fanout *pgEventFanout` initialized in `NewPGStore`.
- `pgEventFanout` manages:
  - A map of subscriber channels (`map[uint64]chan int64`, buffer size 64).
  - Lazy startup: the background listener goroutine is started only when the first subscriber registers.
  - A single dedicated `pgx.Conn` opened via `pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())` so `pgxpool` connections are never held by subscribers.
  - Exponential backoff reconnect loop (`100ms` initial, doubling up to `10s`, reset on successful listen/notification) when the connection drops.
  - Non-blocking fan-out: `select { case ch <- seq: default: }` ensures a slow or stalled subscriber never blocks delivery to other subscribers.
  - Automatic cleanup: each subscription watches `ctx.Done()` and removes/closes its channel idempotently via `sync.Once`.
  - Graceful shutdown: `PGStore.Close()` cancels the listener context, closes all active subscriber channels, and waits for the listener goroutine to exit.

### Testability
- `pgEventFanout` accepts an injectable `listenFn func(ctx context.Context, emit func(int64)) error` and configurable backoff durations, allowing deterministic race-tested unit tests without a live PostgreSQL server.

## 2. Incremental Publication Reconciliation

- `ReconcileOptions` introduces `FullSweep bool`.
- `ReconcileAuthoritativeProjections` defaults to `FullSweep: false` (incremental).
- `ReconcileAuthoritativeProjectionsWithOptions` allows callers and tests to request `FullSweep: true`.
- In incremental mode, an owned URI whose `PublicationStatus == PublicationConfirmed`, whose material is neither `revoked` nor `private`, and whose ownership revision matches `mat.Revision` is skipped (`summary.Skipped++`) instead of calling `ov.PutResource`.
- Directory overview entries are still collected for confirmed materials so that if any other material was mutated (`mutated == true`), `.overview.md` is rebuilt accurately. If nothing was mutated, `PublishDirectoryOverviews` is skipped.

## 3. River Worker Error Wrapping

- `ReconcilePublicationsWorker.Work` wraps errors with `fmt.Errorf("publication reconciliation failed: %w", err)`.
- `SyncSourceWorker.Work` wraps errors with `fmt.Errorf("source sync failed: %w", &sanitizedCauseError{msg: "sync execution error", cause: err})` so `errors.Is`/`errors.As` preserve the original cause while `err.Error()` never leaks raw credentials into River logs or job tables.
