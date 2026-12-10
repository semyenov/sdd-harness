# Capability: typed-handoff

Typed inter-agent handoff payloads in `internal/contracts` require verifiable evidence references and enforce cycle and hop-count limits to prevent MAST failure cascades.

## ADDED Requirements

### Requirement: Typed handoff payload requires verifiable evidence references

`ValidateTypedHandoff` MUST reject any `TypedHandoffPayload` that has no `Evidence` entries (`ErrMissingEvidence`) or contains an `EvidenceRef` with an unrecognized `Kind` (outside `commit`, `test_run`, `file_diff`, `spec_sha`), an empty `Ref`, or a malformed `SHA256` digest (`ErrInvalidEvidenceRef`).

#### Scenario: Handoff with valid evidence passes validation
- **GIVEN** a `TypedHandoffPayload` with non-empty `FromAddress`, `ToAddress`, `TaskID`, `Summary`, `HopCount` within limit, acyclic `Chain`, and at least one valid `EvidenceRef` (e.g. `Kind: "commit"`, `Ref: "a1b2c3d"`)
- **WHEN** `ValidateTypedHandoff(payload, 4)` is called
- **THEN** it returns `nil`

#### Scenario: Handoff without evidence is rejected
- **GIVEN** a `TypedHandoffPayload` with an empty `Evidence` slice
- **WHEN** `ValidateTypedHandoff(payload, 4)` is called
- **THEN** it returns an error wrapping `ErrMissingEvidence`

#### Scenario: Handoff with invalid evidence kind or malformed SHA256 is rejected
- **GIVEN** a `TypedHandoffPayload` containing an `EvidenceRef` with an unsupported `Kind` or a non-64-hex `SHA256`
- **WHEN** `ValidateTypedHandoff(payload, 4)` is called
- **THEN** it returns an error wrapping `ErrInvalidEvidenceRef`

### Requirement: Anti-cascade cycle detection and hop limit enforcement

`ValidateTypedHandoff` MUST prevent MAST ping-pong loops and unbounded handoff cascades by rejecting payloads where `ToAddress` already appears in `Chain` (case-insensitively) or equals `FromAddress` (`ErrHandoffCycle`), and by rejecting payloads where `HopCount` or `len(Chain)` exceeds `maxHops` (defaulting to `4` when `maxHops <= 0`) (`ErrHandoffMaxHopsExceeded`).

#### Scenario: Cycle in handoff chain is rejected
- **GIVEN** a `TypedHandoffPayload` where `ToAddress` (`codex@wt-1`) is already present in `Chain` (`["codex@wt-1", "agy@wt-2"]`)
- **WHEN** `ValidateTypedHandoff(payload, 4)` is called
- **THEN** it returns an error wrapping `ErrHandoffCycle`

#### Scenario: Self-handoff is rejected as a cycle
- **GIVEN** a `TypedHandoffPayload` where `FromAddress` and `ToAddress` are the same address
- **WHEN** `ValidateTypedHandoff(payload, 4)` is called
- **THEN** it returns an error wrapping `ErrHandoffCycle`

#### Scenario: Handoff exceeding default or explicit max hops is rejected
- **GIVEN** a `TypedHandoffPayload` with `HopCount: 5` and `maxHops: 0` (defaulting to `4`)
- **WHEN** `ValidateTypedHandoff(payload, 0)` is called
- **THEN** it returns an error wrapping `ErrHandoffMaxHopsExceeded`
