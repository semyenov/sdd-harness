# Tasks

- [x] Create OpenSpec documents (`proposal.md`, `design.md`, `tasks.md`, `specs/control-plane/spec.md`)
- [x] Implement `pgEventFanout` in `internal/store/postgres_fanout.go` and wire it into `PGStore.SubscribeEvents` and `PGStore.Close` in `internal/store/postgres.go`
- [x] Add unit tests for `pgEventFanout` in `internal/store/postgres_fanout_test.go` (multiple subscribers, context cancellation, non-blocking slow subscriber, reconnect backoff, broker close)
- [x] Make `ReconcileAuthoritativeProjections` incremental by default with `ReconcileAuthoritativeProjectionsWithOptions` (`FullSweep`) in `internal/jobs/publication_reconciler.go` and add unit tests
- [x] Preserve underlying error causes with `%w` in `SyncSourceWorker.Work` and `ReconcilePublicationsWorker.Work` in `internal/jobs/sync_worker.go` and add unit tests
- [x] Run `go vet ./internal/store/... ./internal/jobs/...` and `go test -race ./internal/store/... ./internal/jobs/...`
