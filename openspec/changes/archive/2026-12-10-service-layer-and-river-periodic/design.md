# Design: Service Layer and River Periodic Workers

## Context

`ctx-serve` exposes proposal creation through both Huma v2 REST API (`internal/api`) and Streamable HTTP MCP (`internal/mcp`). Both paths must enforce identical security and domain invariants: rejecting `viewer` actors, failing closed when the secret scanner is unavailable or detects secrets, redacting PII, validating `ProposalKind`, persisting `repo_id` via `CreateProposalForRepo`, and emitting both `AuditEvent` and `contracts.EventProposalCreated`.

In multi-replica `ctx-serve` deployments (>1 replica), in-process ticker goroutines for OpenViking watchdog checks and PostgreSQL backups would fire once per replica. Moving their execution units into River workers with `river.NewPeriodicJob` and `UniqueOpts` allows PostgreSQL-backed leader election and deduplication across replicas.

## Decisions

1. **Narrow dependencies in `internal/service`**:
   - `ProposalService` accepts `store.SpecProposalStore`, `store.EventStreamStore`, a narrow 1-method `AuditEventWriter` interface (`InsertAuditEvents`), and `*security.Scanner`.
   - It never imports `internal/api`, `internal/mcp`, or depends on the composite `store.Repository`.
   - `openspec/architecture.yaml` registers `service` with `allowed_imports: [contracts, security, store]` and adds `service` to `allowed_imports` of `api` and `mcp`.

2. **Unified `CreateProposal` invariants**:
   - Rejects empty actor ID or `contracts.RoleViewer` with `ErrForbidden`.
   - Fails closed with `ErrScannerUnavailable` when scanner is nil.
   - Rejects empty title/body or unsupported `ProposalKind` with `ErrInvalidInput` (defaulting empty kind to `contracts.ProposalNote`).
   - Runs `SanitizeForIngestion` on title and body; any finding returns `ErrSecretDetected` without leaking the secret value.
   - Persists via `CreateProposalForRepo` with `repo_id`, then records `AuditEvent` (`proposal.created`) and appends `contracts.EventProposalCreated`.

3. **River periodic workers in `internal/jobs/periodic_workers.go`**:
   - `WatchdogPeriodicArgs` (`Kind: "openviking_watchdog_tick"`) and `BackupPeriodicArgs` (`Kind: "postgres_backup_tick"`) implement `river.JobArgs` and `InsertOpts()` with `UniqueOpts{ByPeriod: ...}`.
   - `WatchdogPeriodicWorker` and `BackupPeriodicWorker` embed `river.WorkerDefaults[...]` and delegate to injected `Run func(context.Context) error` callbacks, failing fast if `Run` is nil.
   - `NewWatchdogPeriodicJob` and `NewBackupPeriodicJob` construct `*river.PeriodicJob` instances ready for `river.Config.PeriodicJobs`.
