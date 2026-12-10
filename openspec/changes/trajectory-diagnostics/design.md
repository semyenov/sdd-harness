# Design: trajectory-diagnostics

## Data Model

In `internal/contracts/trajectory_diagnose.go`:

- `TrajectoryEvent`:
  - `EventID string`
  - `ActionKind string` (`read`, `search`, `edit`, `test`, `verify`, `tool`)
  - `Target string`
  - `EffectLabel string` (`ok`, `error`, `blocked`, `no_op`)
  - `ErrorMessage string`
- `AntiPatternFinding`:
  - `Kind string` (`search_loop`, `reread_churn`, `verification_skip`)
  - `EventIDs []string`
  - `Target string`
  - `Count int`
  - `Message string`
- `TrajectoryDiagnosis`:
  - `AntiPatterns []AntiPatternFinding`
  - `RootCauseEventID string`
  - `RecoveredErrors int`
  - `UnresolvedErrors int`

## Algorithm (`DiagnoseTrajectory`)

`DiagnoseTrajectory(events []TrajectoryEvent) TrajectoryDiagnosis` performs a single deterministic pass over `events`:

1. **`search_loop`**:
   - Track consecutive `search` events.
   - Any non-`search` event flushes the current streak: if length >= 4, append a `search_loop` finding with all streak `EventIDs` and `Count`.
   - Flush any trailing streak after the loop.

2. **`reread_churn`**:
   - Track per-`Target` read event IDs (for non-empty `Target`).
   - On `edit` for a `Target`, flush that target's read list (if length >= 3, append a `reread_churn` finding) and reset its read list.
   - After the loop, flush remaining targets in deterministic first-seen order.

3. **`verification_skip`**:
   - Track the index, `EventID`, and `Target` of the last `edit` event, and whether any `test` or `verify` event occurred after it.
   - If at least one `edit` occurred and no `test` or `verify` followed the last `edit`, append a `verification_skip` finding referencing the last edit's `EventID` and `Target`.

4. **Error lifecycle**:
   - Maintain a slice of active unresolved error events.
   - On any event with `EffectLabel == "error"`, append it to the active unresolved slice.
   - On any `test` or `verify` event with `EffectLabel == "ok"`:
     - If `Target` is non-empty, mark active unresolved errors with matching `Target` as recovered (`RecoveredErrors++`) and remove them from the active slice.
     - If `Target` is empty, mark all active unresolved errors as recovered (`RecoveredErrors++`) and clear the active slice.
   - After the loop, `UnresolvedErrors` equals the number of remaining active errors, and `RootCauseEventID` is the `EventID` of the last remaining unresolved error (or `""` if none).
