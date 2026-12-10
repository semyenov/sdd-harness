# Design: harness-fail-closed-production-writes

## Context

`PolicyEngine.Evaluate` in `internal/harness/policy.go` is the central PreToolUse policy evaluator for harness hooks. It checks worktree path boundaries, protected paths, C3 write scopes, shell commands, and CEL phase rules.

## Decisions

1. **Opt-in / Repo-Detected Activation**: The fail-closed production write guard activates when `ToolCheckInput.EnforceSDDGate` is `true` OR when `<WorktreeRoot>/openspec/config.yaml` exists on disk. This ensures SDD repositories fail closed by default while keeping non-SDD workspaces and existing unit tests in `t.TempDir()` unaffected.
2. **Production Path Scope**: The guard applies to write tools (`isWriteTool`) targeting relative paths under `cmd/` or `internal/`, excluding `*_test.go` files. Writes to `openspec/`, `docs/`, or other non-production paths are not blocked by this guard.
3. **Allowed Conditions**:
   - `Mode == "oneshot"` (case-insensitive): explicitly exempted for one-shot tasks.
   - `Phase == contracts.PhaseImplement` AND non-empty `SpecSHA256`: session is bound to an approved spec.
4. **Denial Contract**: Blocked writes return `hookwire.Response{Decision: hookwire.DecisionDeny, Status: StatusSDDGateRequired, Reason: ProductionWriteDeniedReason}` directing the operator/agent to run `ctx agent start` and complete `CHECKPOINT 1`.
