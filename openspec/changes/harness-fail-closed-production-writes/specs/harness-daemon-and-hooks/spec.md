# Delta Spec: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Fail-Closed Production Writes in SDD Repositories
`PolicyEngine.Evaluate` MUST deny write tool calls targeting non-test production files under `cmd/` or `internal/` when `EnforceSDDGate` is enabled or `openspec/config.yaml` is present in `WorktreeRoot`, unless the session is in `oneshot` mode or bound to `phase=implement` with a non-empty `SpecSHA256`.

#### Scenario: Production write without session in SDD repo is denied
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `cmd/ctx/main.go` with empty phase and empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny`
- **AND** the denial reason instructs the agent to run `ctx agent start` and obtain `CHECKPOINT 1` approval

#### Scenario: Production write in implement phase with valid SpecSHA256 is allowed
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `internal/harness/policy.go` with `Phase=implement` and a non-empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`

#### Scenario: Production write in oneshot mode is allowed
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `cmd/ctx/main.go` with `Mode="oneshot"`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`

#### Scenario: Non-production write to openspec is allowed without implement binding
- **WHEN** `WorktreeRoot` contains `openspec/config.yaml`
- **AND** a write tool targets `openspec/changes/demo/proposal.md` with empty phase and empty `SpecSHA256`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionAllow`
