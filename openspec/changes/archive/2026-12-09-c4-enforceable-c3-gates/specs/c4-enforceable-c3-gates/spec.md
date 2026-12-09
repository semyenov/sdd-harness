# Capability: c4-enforceable-c3-gates

## ADDED Requirements

### Requirement: Automatic C3 fitness gate in RunChecks
`harness.RunChecks` SHALL automatically run `openspec.CheckArchitecture` as a deterministic `arch_fitness` check whenever `openspec/architecture.yaml` exists in the worktree, failing closed when C3 violations or manifest errors are detected.

#### Scenario: RunChecks fails closed on C3 forbidden import
- **GIVEN** a Go module worktree with `openspec/architecture.yaml` where component `a` imports forbidden component `b`
- **WHEN** `harness.RunChecks` is executed for the worktree
- **THEN** it returns `passed = false` with an `arch_fitness` check result describing `a ->` the forbidden import

#### Scenario: RunChecks passes on clean C3 boundaries
- **GIVEN** a Go module worktree with `openspec/architecture.yaml` and no C3 boundary violations
- **WHEN** `harness.RunChecks` is executed for the worktree
- **THEN** it returns `passed = true` with a passing `arch_fitness` check result

#### Scenario: RunChecks skips C3 check when architecture manifest is absent
- **GIVEN** a worktree without `openspec/architecture.yaml`
- **WHEN** `harness.RunChecks` is executed for the worktree
- **THEN** it skips the C3 fitness check without error and preserves existing check behavior

### Requirement: Pre-flight C3 fitness gate in FinishChange
`ctxclient.FinishChange` SHALL run `openspec.CheckArchitecture` during pre-flight before archiving, committing, or merging whenever `openspec/architecture.yaml` exists, failing closed on violations without mutating the worktree.

#### Scenario: FinishChange blocks on C3 violation before archiving
- **GIVEN** a Go module worktree with an active OpenSpec change and a C3 boundary violation in `openspec/architecture.yaml`
- **WHEN** `ctxclient.FinishChange` is executed
- **THEN** it returns an error listing the C3 violation and leaves the active change unarchived

#### Scenario: FinishChange proceeds when C3 boundaries are clean or manifest is absent
- **GIVEN** a worktree with an active OpenSpec change and either a clean Go module matching `openspec/architecture.yaml` or no `openspec/architecture.yaml`
- **WHEN** `ctxclient.FinishChange` is executed
- **THEN** the C3 pre-flight check succeeds and finalization proceeds normally

### Requirement: C3 fitness gate in harnessd Stop-gate
The `harnessd` Stop-gate in `phase=implement` SHALL enforce C3 architecture boundaries via `harness.RunChecks`, blocking Stop on violations while gracefully skipping when `openspec/architecture.yaml` is absent or `go` is not found in `PATH`.

#### Scenario: Stop-gate blocks Stop on C3 violation in implement phase
- **GIVEN** a session in `phase=implement` inside a Go module worktree with `openspec/architecture.yaml` and a forbidden cross-component import
- **WHEN** a `Stop` hook event is handled by `harness.Engine`
- **THEN** the engine returns `DecisionContinue` with a reason describing the `arch_fitness` C3 boundary violation

#### Scenario: Stop-gate admits Stop on clean Go module in implement phase
- **GIVEN** a session in `phase=implement` inside a Go module worktree with `openspec/architecture.yaml` and no C3 violations
- **WHEN** a `Stop` hook event is handled by `harness.Engine`
- **THEN** the engine returns `DecisionAllow` with status `admitted`

#### Scenario: Stop-gate skips C3 check when go binary is unavailable in PATH
- **GIVEN** a session in `phase=implement` inside a Go module worktree with `openspec/architecture.yaml` and an execution environment where `go` is not present in `PATH`
- **WHEN** a `Stop` hook event is handled by `harness.Engine`
- **THEN** the engine skips the `arch_fitness` check instead of entering an infinite Stop-gate failure loop
