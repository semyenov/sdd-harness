# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Policy Blocking of Simplified Human Governance and UI Shortcuts
`harnessd` `PolicyEngine` SHALL block agents from invoking the simplified human governance commands (`ctx approve`, `ctx reject`) and human interactive shortcuts (`ctx web`, `ctx start ... -o`).

#### Scenario: Agent attempts ctx approve or ctx reject
- **WHEN** an agent invokes a shell tool with `ctx approve ...` or `ctx reject ...`
- **THEN** `PolicyEngine` SHALL deny the tool call as a human-only governance bypass

#### Scenario: Agent attempts ctx web or ctx start -o
- **WHEN** an agent invokes a shell tool with `ctx web` or `ctx start feat-x -o`
- **THEN** `PolicyEngine` SHALL deny the tool call and direct the agent to use `ctx agent ...`
