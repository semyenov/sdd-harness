# Tasks: harden-harness-policy-and-audit-gates

## Phase 1: Multi-File Write-Path Extraction and Fail-Closed Policy/C3/Overlap Gates

- [x] **1.1 Implement `extractWritePaths` in `internal/harness/policy_paths.go`**
  - Extract single-path keys, slice args (`paths`, `files`), `apply_patch` headers (`*** Add File:`, `*** Update File:`, `*** Delete File:`, `*** Move to:`), and unified diff headers (`+++ b/`, `--- a/`, ignoring `/dev/null`) in deterministic deduplicated order.
- [x] **1.2 Harden `PolicyEngine.Evaluate` in `internal/harness/policy.go`**
  - Validate every extracted write path through `checkProtectedPathWrite`, `resolveInsideWorktree`, `EvaluateProductionWriteGuard`, `checkC3WriteScope`, `isSensitiveFile`, and CEL rules (`review-no-write`, `spec-only-spec-paths`, `implement-freeze-approved-specs`) with per-path merge-conflict checks.
  - Return fail-closed `DecisionDeny` when `isWrite == true` and zero paths can be extracted while `phase != implement` or any path guard (SDD gate, oversight, C3 write-scope) is active.
  - Return fail-closed `DecisionDeny` (`StatusC3WriteScopeViolation`) when `ResolveC3WriteScope` returns any error other than `os.ErrNotExist`.
- [x] **1.3 Harden multi-file overlap checks in `internal/harness/file_overlap.go`**
  - Update `Engine.CheckFileOverlapConflict` to inspect every target path returned by `extractWritePaths`.

## Phase 2: Shell Oversight Quote-Splitting and Wrapper-Flag Hardening

- [x] **2.1 Add shared `skipShellWrappers` in `internal/harness/policy_shell.go`**
  - Implement `skipShellWrappers(tokens []string) int` handling `env -i`, `env -u VAR`, `command --`, `sudo -n`, `builtin`, env assignments, and chained wrappers, and wire it into `hasSensitiveFileShellRead`.
- [x] **2.2 Harden `internal/harness/oversight.go`**
  - Update `checkProtectedPathShellMutation` to tokenize/unquote shell arguments using `tokenizeShellArgsLoose` so quote-splitting cannot bypass protected control-plane path checks.
  - Wire `skipShellWrappers` (with `tokenizeShellArgsLoose`) into `hasBase64PipeToShell`, `hasEvalCommandSubstitution`, and `hasPythonInlineExec` while keeping linear-time zero-regex execution.

## Phase 3: Fail-Closed AuditSpool Reconciliation and Pending-Action Rollback Hygiene

- [x] **3.1 Harden `AuditSpool` in `internal/harness/audit_spool.go`**
  - Update `ReconcileAuditGap` so session-scoped reconcile (`sessionID != ""`) never clears `s.globalBlocked` while `s.hasUnresolvedMarkersLocked("")` is true, errors from `markersRoot.Remove` and `writeFileDurable` (and stamp prep) are propagated before mutating in-memory locks, and `s.startupMarkerBlocked` is cleared consistently (including in `CheckGateBlocked`).
  - Add locked `AuditSpool.RemovePendingMarker(actionID string) error` using `removeFileInDir` + `syncDir`.
- [x] **3.2 Harden pending-action rollback and map cleanup in `internal/harness/engine.go`**
  - Add `Engine.removePendingActionByID(sessionID, actionID string)` and call `spool.RemovePendingMarker(markerActionID)` + `e.removePendingActionByID(sessID, markerActionID)` on `EventPreTool` `EnqueueEvent` failure.
  - Update `Engine.popPendingForSessionLocked` to remove the popped `actionID` from both `pendingByCall` and `pendingByTool`.

## Phase 4: Automated Tests and Full Verification

- [x] **4.1 Add hermetic unit tests covering every OpenSpec scenario**
  - Add/update tests in `internal/harness/policy_paths_test.go`, `internal/harness/policy_fail_closed_test.go`, `internal/harness/c3_write_scope_test.go`, `internal/harness/file_overlap_test.go`, `internal/harness/oversight_test.go`, `internal/harness/policy_shell_test.go`, `internal/harness/audit_spool_root_test.go`, and `internal/harness/harness_test.go`.
- [x] **4.2 Run verification suite**
  - Run `go test -race ./internal/harness/...`, `make check`, and `ctx agent arch check --dir .`.
