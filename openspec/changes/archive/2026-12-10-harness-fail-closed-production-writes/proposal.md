# Proposal: harness-fail-closed-production-writes

## Why

In SDD-governed repositories (marked by `openspec/config.yaml`), agents must not write production code under `cmd/` or `internal/` without an approved specification and an active `implement` phase binding. Previously, `PolicyEngine.Evaluate` only blocked writes when a session was explicitly in `review` or `spec` phase, leaving an unmanaged or unpinned session able to mutate production paths.

## What Changes

- Add a fail-closed production write guard in `internal/harness/policy.go` evaluated during `PolicyEngine.Evaluate`.
- Extend `ToolCheckInput` with `SpecSHA256`, `Mode`, and `EnforceSDDGate` fields.
- When `EnforceSDDGate` is set or `openspec/config.yaml` exists in `WorktreeRoot`, block write tool calls targeting non-test files under `cmd/` or `internal/` unless the session is in `oneshot` mode or bound to `phase=implement` with a non-empty `SpecSHA256`.
- Return `DecisionDeny` with status `sdd_gate_required` and an actionable reason pointing to `ctx agent start` and `CHECKPOINT 1`.
- Add hermetic unit tests in `internal/harness/policy_fail_closed_test.go`.

## Impact

- Affected specs: `harness-daemon-and-hooks`
- Affected code: `internal/harness/policy.go`, `internal/harness/policy_fail_closed_test.go`
- Existing unit tests using temporary directories without `openspec/config.yaml` remain unaffected.
