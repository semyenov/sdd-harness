# Design: refactor-tui-and-store-reliability-split

## Architecture

This change is a pure structural decomposition inside two existing Go packages (`internal/tui/inlinehelper` and `internal/store`). No package boundaries, exported types, exported method sets, or SQL queries change. Because all split files remain in the same Go packages, unexported helpers and struct fields remain directly accessible without introducing extra indirection or wrappers.

### `internal/tui/inlinehelper`

The existing `view.go` (352 lines) and `theme.go` already separate rendering and styling. `helper.go` (1371 lines) is decomposed along responsibility boundaries:

1. `helper.go` (~375 lines): public API (`ErrNoTTY`, `IsTerminal`, `Config`, `Result`, `Model`, `New`, `Run`, `Model.Result`, `Model.Init`, `RenderMarkdown`), internal state/message types, and pure model/formatting helpers.
2. `update.go` (~415 lines): top-level Bubble Tea message router (`Model.Update`), scrollback/busy helpers, main menu action list and dispatch (`menuActions`, `updateMenu`, `executeMenuAction`, `runNextStep`).
3. `modes.go` (~335 lines): interactive sub-mode handlers (`updateWorktrees`, `updateStart`, `updateStartDone`, `updateApproveList`, `refreshPreviewViewport`, `updateApproveDetail`, `updateDone`, `runDoneOption`, `updateSearch`, `updateUnlock`).
4. `commands.go` (~285 lines): asynchronous `tea.Cmd` constructors (`loadSnapshotCmd`, `startFeatureCmd`, `doctorCmd`, `syncCmd`, `approveItemCmd`, `rejectProposalCmd`) and read-only audit spool inspection (`inspectAuditSpoolReadOnly`).

### `internal/store`

`postgres_reliability.go` (1279 lines) is decomposed by reliability slice/domain on `PGStore`:

1. `postgres_reliability.go` (~440 lines): test/clock hooks (`SetClock`, `SetBeforeCommitHook`, `now`), stream ordering lock and event append helpers (`lockStreamStateTx`, `appendEventTx`), and atomic source version ingest (`CommitSourceVersion`).
2. `postgres_publication.go` (~265 lines): URI ownership and publication intent lifecycle (`getURIOwnershipTx`, `TransferURIOwnership`, `GetURIOwnership`, `ListURIOwnership`, `ListURIOwnershipConflicts`, `ListPendingPublicationIntents`, `MarkPublicationIntentResult`).
3. `postgres_audit_stream.go` (~245 lines): `audit.v1` producer binding and batch ingestion (`ProvisionAuditProducer`, `GetAuditProducer`, `InsertAuditV1Batch`) plus stream state, cursor validation, retention pruning, and epoch reset (`GetStreamState`, `ValidateStreamCursor`, `PruneEvents`, `ResetStreamEpoch`).
4. `postgres_recovery.go` (~400 lines): `recovery.v1` snapshot creation, lease validation/renewal/release, paginated snapshot reads, and handoff pin management (`CreateRecoverySnapshot`, `pgLeaseRow`, `loadValidLease`, `GetRecoveryPage`, `RenewRecoveryLease`, `ReleaseRecoveryLease`, `ValidateRecoveryHandoff`).

## Code Map

- `internal/tui/inlinehelper/helper.go` -- reduced to public API, model struct, constructor, lifecycle entrypoints, `RenderMarkdown`, and pure helpers.
- `internal/tui/inlinehelper/update.go` -- new file holding `Model.Update`, menu dispatch, and next-step execution.
- `internal/tui/inlinehelper/modes.go` -- new file holding sub-mode key handlers and preview viewport refresh.
- `internal/tui/inlinehelper/commands.go` -- new file holding asynchronous `tea.Cmd` builders and `inspectAuditSpoolReadOnly`.
- `internal/store/postgres_reliability.go` -- reduced to shared `PGStore` reliability helpers and `CommitSourceVersion`.
- `internal/store/postgres_publication.go` -- new file holding URI ownership and publication intent `PGStore` methods.
- `internal/store/postgres_audit_stream.go` -- new file holding `audit.v1` and stream state/pruning `PGStore` methods.
- `internal/store/postgres_recovery.go` -- new file holding `recovery.v1` snapshot, page, lease, and handoff `PGStore` methods.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Run `gofmt -s -w` on all modified/created Go files and verify every split file stays at or below ~500 lines.
- Run `go vet ./...` across the workspace.
- Run `go test -race -count=1 ./internal/tui/... ./internal/store/...` to verify all inline helper and store unit/integration tests pass without data races.
- Run `ctx agent arch check` and `ctx agent spec validate` in the worktree.
