# Proposal: refactor-tui-and-store-reliability-split

## Why

Two core packages have accumulated large monolithic files that mix multiple responsibilities and make code navigation, review, and maintenance harder:

- `internal/tui/inlinehelper/helper.go` (1371 lines) combines public API and model construction, main Bubble Tea event routing, sub-mode key handlers, asynchronous command builders, audit spool inspection, and helper utilities in one file.
- `internal/store/postgres_reliability.go` (1279 lines) combines base reliability transaction helpers, atomic source version ingest, URI ownership and publication intent management, `audit.v1` producer/batch ingest, stream state/pruning, and `recovery.v1` snapshot/lease/handoff logic in one file.

Decomposing both files into focused, domain-scoped files under ~500 lines each improves readability and maintainability without changing runtime behavior, public APIs, SQL queries, or package contracts.

## What Changes

- Split `internal/tui/inlinehelper/helper.go` into focused files within `package inlinehelper`:
  - `internal/tui/inlinehelper/helper.go` -- public API (`ErrNoTTY`, `IsTerminal`, `Config`, `Result`, `Model`, `New`, `Run`, `Result`, `Init`, `RenderMarkdown`), internal types, and pure model/string helpers.
  - `internal/tui/inlinehelper/update.go` -- `Model.Update`, scrollback/busy helpers, menu action builder, menu key handler, action dispatcher, and `runNextStep`.
  - `internal/tui/inlinehelper/modes.go` -- sub-mode key handlers (`updateWorktrees`, `updateStart`, `updateStartDone`, `updateApproveList`, `refreshPreviewViewport`, `updateApproveDetail`, `updateDone`, `runDoneOption`, `updateSearch`, `updateUnlock`).
  - `internal/tui/inlinehelper/commands.go` -- asynchronous `tea.Cmd` builders (`loadSnapshotCmd`, `startFeatureCmd`, `doctorCmd`, `syncCmd`, `approveItemCmd`, `rejectProposalCmd`) and read-only audit spool inspection (`inspectAuditSpoolReadOnly`).
- Split `internal/store/postgres_reliability.go` into focused files within `package store`:
  - `internal/store/postgres_reliability.go` -- base `PGStore` reliability helpers (`SetClock`, `SetBeforeCommitHook`, `now`, `lockStreamStateTx`, `appendEventTx`) and `CommitSourceVersion`.
  - `internal/store/postgres_publication.go` -- URI ownership and publication intent operations (`getURIOwnershipTx`, `TransferURIOwnership`, `GetURIOwnership`, `ListURIOwnership`, `ListURIOwnershipConflicts`, `ListPendingPublicationIntents`, `MarkPublicationIntentResult`).
  - `internal/store/postgres_audit_stream.go` -- `audit.v1` producer/batch operations (`ProvisionAuditProducer`, `GetAuditProducer`, `InsertAuditV1Batch`) and stream state/pruning operations (`GetStreamState`, `ValidateStreamCursor`, `PruneEvents`, `ResetStreamEpoch`).
  - `internal/store/postgres_recovery.go` -- `recovery.v1` snapshot, pagination, lease, and handoff operations (`CreateRecoverySnapshot`, `pgLeaseRow`, `loadValidLease`, `GetRecoveryPage`, `RenewRecoveryLease`, `ReleaseRecoveryLease`, `ValidateRecoveryHandoff`).

## Boundaries & Constraints

- **Always:** Preserve all existing public types, function/method signatures, SQL statements, transaction semantics, error values, and behavioral invariants. Keep every resulting split file at or below ~500 lines and formatted with `gofmt -s`.
- **Ask First:** Any behavioral change, public API change, SQL query modification, or changes outside `internal/tui/inlinehelper/` and `internal/store/`.
- **Never:** Modify `internal/api/*`, alter database schema or migrations, weaken security/audit fail-closed invariants, or bypass SDD phase gates.

## Non-Goals

- Refactoring `internal/tui/inlinehelper/view.go`, `theme.go`, or `helper_test.go`.
- Changing `PGStore` SQL queries, migrating reliability queries to `sqlc`, or modifying `internal/api/*`.
- Adding new TUI modes, keybindings, or store capabilities.
