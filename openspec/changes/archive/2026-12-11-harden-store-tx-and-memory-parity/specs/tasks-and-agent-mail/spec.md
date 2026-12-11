# Capability: tasks-and-agent-mail

## ADDED Requirements

### Requirement: Handoff Session Ownership Enforcement and Full Task Reload Parity
`MemoryStore.AcceptTaskHandoff` SHALL invoke `m.upsertAgentSessionLocked` when transferring a lease to a target session (`SessionID != ""` and `ActingActorID == h.ToActorID`) before mutating handoff, task, subscription, or lease state. If the target `SessionID` is already owned by a different actor, `MemoryStore.AcceptTaskHandoff` MUST return `ErrConflict` without modifying the handoff status, task assignee, task revision, subscriptions, or lease, matching `PGStore.AcceptTaskHandoff`. `PGStore.AcceptTaskHandoff` SHALL reload the updated `contracts.Task` inside its transaction using `taskSelectBase` so the returned `AcceptTaskHandoffResult.Task` preserves `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount`, and `ProposalsCount`.

#### Scenario: AcceptTaskHandoff rejects cross-actor session hijack atomically and returns full task metadata
- **GIVEN** a task `T1` with `ProjectKey = "alpha"`, linked `SpecID` (`SpecSlug`), linked proposal, and a pinned confirmed material, an active lease on `wt-1` held by `dev-1`, an existing `agent_session` `"sess-dev1"` owned by `dev-1`, and an open handoff `H1` from `dev-1` to `dev-2` with `TransferLease = true`
- **WHEN** `dev-2` calls `AcceptTaskHandoff` with `SessionID = "sess-dev1"` on `MemoryStore`, and then `dev-2` calls `AcceptTaskHandoff` with `SessionID = "sess-dev2"` on `PGStore`
- **THEN** `MemoryStore` returns `ErrConflict` while leaving `H1` in status `open`, `T1.AssigneeActorID == "dev-1"`, and the lease unchanged; and `PGStore.AcceptTaskHandoff` with `"sess-dev2"` succeeds and returns `res.Task` with non-empty `ProjectKey`, `SpecID`, `SpecSlug`, `SourceProposalID`, `PinnedURIs`, `PinsCount == 1`, and `ProposalsCount == 1`

### Requirement: Deterministic Injectable Clock Usage in Handoffs and Task Mail
`PGStore` handoff operations (`CreateTaskHandoff`, `AcceptTaskHandoff`, `CompleteTaskHandoff`, `DeclineTaskHandoff` in `handoffs_postgres.go`) and task mail operations (`PostTaskMessage` timestamps and hourly quota cutoffs, `UpsertCapabilityMaintainer` in `task_mail_postgres.go`) SHALL read the current time exclusively via `s.nowUTC()` rather than calling `time.Now().UTC()` directly, ensuring full parity with `MemoryStore.nowUTC()` when a custom clock is installed via `SetClock`.

#### Scenario: Handoffs and task mail honor injected PGStore clock
- **GIVEN** a `PGStore` configured with `SetClock` returning a fixed timestamp `T0 = 2026-06-01T12:00:00Z`
- **WHEN** `CreateTaskHandoff`, `AcceptTaskHandoff`, `CompleteTaskHandoff`, `UpsertCapabilityMaintainer`, and `PostTaskMessage` (including 10 consult messages at `T0`, then advancing the injected clock to `T0 + 61m` and posting an 11th consult message) are executed
- **THEN** all persisted timestamps equal the injected clock values and the 11th consult message succeeds once the injected clock advances past the 1-hour quota window
