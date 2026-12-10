# Design: MAST Typed Handoff Protocol & Evidence Refs

## Types (`internal/contracts/handoff_evidence.go`)

- `DefaultMaxHandoffHops = 4`
- Evidence kinds:
  - `EvidenceKindCommit = "commit"`
  - `EvidenceKindTestRun = "test_run"`
  - `EvidenceKindFileDiff = "file_diff"`
  - `EvidenceKindSpecSHA = "spec_sha"`
- `EvidenceRef`:
  - `Kind string`
  - `Ref string`
  - `SHA256 string`
  - `Summary string`
- `TypedHandoffPayload`:
  - `FromAddress string`
  - `ToAddress string`
  - `TaskID string`
  - `Summary string`
  - `Evidence []EvidenceRef`
  - `HopCount int`
  - `Chain []string`

## Validation Rules (`ValidateTypedHandoff`)

1. **Payload integrity**: `FromAddress`, `ToAddress`, `TaskID`, and `Summary` must be non-empty after trimming. `HopCount` must be non-negative.
2. **Self-handoff & cycle detection**:
   - Normalize addresses with `strings.ToLower(strings.TrimSpace(...))`.
   - Reject if `FromAddress == ToAddress` (`ErrHandoffCycle`).
   - Reject if `ToAddress` already appears in `Chain` (`ErrHandoffCycle`).
3. **Hop bound (anti-cascade)**:
   - Effective limit is `maxHops`; if `maxHops <= 0`, default to `DefaultMaxHandoffHops` (`4`).
   - Reject if `HopCount > limit` or `len(Chain) > limit` (`ErrHandoffMaxHopsExceeded`).
4. **Evidence requirement**:
   - Reject if `len(Evidence) == 0` (`ErrMissingEvidence`).
   - Every `EvidenceRef` must have a recognized `Kind` (`commit`, `test_run`, `file_diff`, `spec_sha`) and a non-empty `Ref` (`ErrInvalidEvidenceRef`).
   - When `SHA256` is non-empty, it must be a valid 64-character hexadecimal string (`ErrInvalidEvidenceRef`).

## Sentinel Errors

All validation failures wrap exported sentinel errors so callers can inspect failure reasons via `errors.Is`:

- `ErrInvalidHandoffPayload`
- `ErrMissingEvidence`
- `ErrInvalidEvidenceRef`
- `ErrHandoffCycle`
- `ErrHandoffMaxHopsExceeded`
