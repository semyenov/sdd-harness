# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Unconditional Availability of Pure ctx agent Commands Without Confirmation
`harnessd` SHALL allow single, unchained `ctx agent ...` shell commands across all SDD phases (`spec`, `implement`, `review`) and even when a session has an unresolved audit marker (without creating new crash markers, while still recording audit events), while strictly rejecting chained or redirected shell commands attempting to smuggle non-agent operations.

#### Scenario: Pure ctx agent command passes in review phase and during audit block
- **WHEN** an agent invokes a shell tool with `ctx agent audit explain "git commit checked"` or `ctx agent brief` while in `phase=review` or while an unresolved pre-action audit marker blocks the session
- **THEN** `harnessd` SHALL allow the command without creating a new pending marker and still enqueue the audit event

#### Scenario: Chained shell command smuggling after ctx agent is still denied
- **WHEN** an agent invokes `ctx agent brief && rm -rf /` or `ctx agent brief && git commit -m hack` in `phase=spec`
- **THEN** `isPureCtxAgentCommand` SHALL return false and `PolicyEngine` SHALL enforce all phase and destructive command blocks
