# Capability: trajectory-diagnostics

Deterministic diagnosis of agent execution trajectories in `internal/contracts`, detecting repeatable anti-patterns and tracking error recovery versus unresolved root-cause errors.

## ADDED Requirements

### Requirement: Detect search_loop anti-pattern

`DiagnoseTrajectory` MUST emit a `search_loop` finding whenever 4 or more consecutive `search` events occur without an intervening `edit` or `verify` (or other non-`search` action).

#### Scenario: Four or more consecutive search events trigger search_loop
- **GIVEN** a trajectory containing 4 consecutive events with `ActionKind: "search"`
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` contains a finding with `Kind: "search_loop"` and `Count: 4`

#### Scenario: Three consecutive search events followed by edit do not trigger search_loop
- **GIVEN** a trajectory containing 3 consecutive `search` events followed by an `edit` event and a `test` event
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` does not contain `search_loop`

### Requirement: Detect reread_churn anti-pattern

`DiagnoseTrajectory` MUST emit a `reread_churn` finding whenever the same non-empty `Target` is read 3 or more times without an intervening `edit` on that `Target`.

#### Scenario: Reading the same target three times without edit triggers reread_churn
- **GIVEN** a trajectory with 3 `read` events targeting `internal/contracts/contracts.go` and no intervening `edit` on that target
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` contains a finding with `Kind: "reread_churn"`, `Target: "internal/contracts/contracts.go"`, and `Count: 3`

#### Scenario: Intervening edit resets the reread counter for a target
- **GIVEN** a trajectory with 2 `read` events on `file.go`, followed by an `edit` on `file.go`, followed by 2 more `read` events on `file.go` and a `verify` event
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` does not contain `reread_churn`

### Requirement: Detect verification_skip anti-pattern

`DiagnoseTrajectory` MUST emit a `verification_skip` finding whenever at least one `edit` event exists and no `test` or `verify` event occurs after the last `edit`.

#### Scenario: Edit without subsequent test or verify triggers verification_skip
- **GIVEN** a trajectory ending with an `edit` event (or followed only by `read`/`search`/`tool` events)
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` contains a finding with `Kind: "verification_skip"` referencing the last edit event

#### Scenario: Edit followed by test or verify does not trigger verification_skip
- **GIVEN** a trajectory with an `edit` event followed by a `test` or `verify` event
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `TrajectoryDiagnosis.AntiPatterns` does not contain `verification_skip`

### Requirement: Track error lifecycle and root-cause attribution

`DiagnoseTrajectory` MUST track `EffectLabel: "error"` events: when a subsequent `test` or `verify` event succeeds (`EffectLabel: "ok"`) for the same `Target` (or with an empty suite-wide `Target`), matching unresolved errors are marked recovered (`RecoveredErrors++`). Any remaining unresolved errors increment `UnresolvedErrors`, and the last unresolved error's `EventID` is recorded in `RootCauseEventID`.

#### Scenario: Error followed by ok test on the same target is marked recovered
- **GIVEN** a trajectory with an `error` event on `pkg/foo` followed by an `edit` and a `test` event with `EffectLabel: "ok"` on `pkg/foo`
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `RecoveredErrors` is `1`, `UnresolvedErrors` is `0`, and `RootCauseEventID` is empty

#### Scenario: Unresolved errors increment UnresolvedErrors and set RootCauseEventID to the last unresolved error
- **GIVEN** a trajectory with two `error` events (`ev-1`, `ev-2`) on `pkg/foo` and no subsequent `ok` `test` or `verify` event
- **WHEN** `DiagnoseTrajectory(events)` is called
- **THEN** `RecoveredErrors` is `0`, `UnresolvedErrors` is `2`, and `RootCauseEventID` is `"ev-2"`
