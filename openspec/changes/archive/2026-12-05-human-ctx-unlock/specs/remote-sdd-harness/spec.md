# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Policy Blocking of ctx unlock for AI Agents
`harnessd` `PolicyEngine` SHALL deny shell tool calls invoking `ctx unlock` so agents cannot self-reconcile fail-closed audit markers.

#### Scenario: Agent attempts ctx unlock
- **WHEN** an agent invokes a shell tool with `ctx unlock` or `ctx unlock -y`
- **THEN** `PolicyEngine` SHALL deny the call as a manual operator governance action
