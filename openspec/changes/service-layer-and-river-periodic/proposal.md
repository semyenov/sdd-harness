# Proposal: Service Layer and River Periodic Workers

## Why

1. Proposal creation logic (RBAC checks, fail-closed secret scanning, PII redaction, `ProposalKind` validation, `repo_id` scoping, audit logging, and event stream emission) is currently duplicated between `internal/api` and `internal/mcp`, and depends on the full `store.Repository` god-interface.
2. Periodic background loops (OpenViking watchdog and PostgreSQL backup) need River-backed periodic workers (`river.NewPeriodicJob`) with deduplication (`UniqueOpts`) so that running more than one `ctx-serve` replica does not execute duplicate watchdog or backup ticks.

## What Changes

- Add C3 component `service` (`internal/service/...`) to `openspec/architecture.yaml` and allow `api` and `mcp` to import `service`.
- Introduce `internal/service` with `ProposalService` depending only on narrow interfaces (`store.SpecProposalStore`, `store.EventStreamStore`, `AuditEventWriter`, `*security.Scanner`) and implementing unified `CreateProposal(ctx, CreateProposalInput)`.
- Add `WatchdogPeriodicWorker` and `BackupPeriodicWorker` (with `WatchdogPeriodicArgs`, `BackupPeriodicArgs`, and `river.NewPeriodicJob` helpers) in `internal/jobs/periodic_workers.go`.

## Impact

- Affected specs: `openspec/specs/team-hub-and-auth/spec.md`
- Affected architecture: `openspec/architecture.yaml`
- Affected packages: `internal/service`, `internal/jobs`
