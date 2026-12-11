# Capability: inline-tui-polish

## ADDED Requirements

### Requirement: Snapshot loading timeout budget and concurrent review fetch without starvation
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) loads the TUI snapshot, it SHALL allocate a context timeout budget sufficient for `ctxclient.BuildBrief` plus follow-up Hub review queries (at least `8s`, replacing the starved `3s` timeout).
When `brief.ControlPlane.Reachable` is true, `loadSnapshotCmd` SHALL fetch `ListProposals` and `ListSpecs` concurrently using `sync.WaitGroup` with bounded per-call timeouts and deterministic ordering (proposals followed by unapproved specs) so Hub latency does not starve review items.

#### Scenario: TUI snapshot succeeds and loads review items when Hub and brief calls take over 2 seconds
- **GIVEN** a local test git repository and an `httptest.Server` serving health, proposals, inbox, leases, and specs with moderate latency
- **WHEN** `Model.loadSnapshotCmd()` executes
- **THEN** `snapshotMsg` completes with `err == nil`, a non-nil `brief`, and both pending proposals and unapproved specs in `reviewItems`

### Requirement: Post-cleanup workDir reset to repository root in inline TUI
When `Model.runDoneOption` (`internal/tui/inlinehelper/modes.go`) completes `ctxclient.FinishChange` with `res.CleanedUp == true`, it SHALL emit `actionDoneMsg` with `refresh: true` and `goToMenu: true` so the TUI triggers a state refresh after deleting the active worktree.
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) runs on the Bubble Tea update loop and detects that `m.workDir` no longer exists on disk, it SHALL synchronously resolve the surviving main repository root (checking `m.cfg.WorkDir`, surviving `.git` ancestors of `m.workDir`, and `m.brief.LinkedWorktrees` via `ctxclient.ListWorktrees`), reset `m.workDir` to that repository root on the main goroutine without data races, and refresh the snapshot from the repository root so subsequent TUI operations do not run in a deleted directory.

#### Scenario: Finishing and cleaning up the active linked worktree resets m.workDir to the repository root
- **GIVEN** an inline TUI `Model` whose `m.workDir` points to a linked feature worktree `.worktrees/feat-demo` with a ready-to-finish change
- **WHEN** `runDoneOption(1)` executes `FinishChange` with `Merge: true, Cleanup: true` (`res.CleanedUp == true`) and the resulting `actionDoneMsg` is processed by `Model.Update`
- **THEN** `m.workDir` is reset to the surviving main repository root on disk
- **AND** `Model.Update` triggers a snapshot refresh against that repository root with no data race under `-race`
