# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Non-Bypassing Unlock Draft Note in AuditSpool
`AuditSpool` SHALL persist optional agent-drafted unlock notes bound to the current unresolved marker IDs and clear them automatically upon operator reconciliation, without weakening fail-closed marker enforcement.

#### Scenario: Saving an unlock note keeps session blocked until operator reconciles
- **WHEN** `AuditSpool.SaveUnlockNote` stores a draft explanation for active markers
- **THEN** `AuditSpool.UnresolvedMarkers` SHALL still report the markers and fail-closed blocking SHALL remain active until `ReconcileAuditGap` is invoked by the operator
