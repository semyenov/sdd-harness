# Capability: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Fail-Closed Multi-File Write-Path Extraction and C3 Scope Error Handling

In `internal/harness/policy_paths.go`, `extractWritePaths(toolName string, args map[string]any) []string` MUST extract every target path from single-path keys (`path`, `Path`, `file_path`, `TargetFile`, `filename`, `file`), slice arguments (`paths`, `files`), `apply_patch` directives (`*** Add File:`, `*** Update File:`, `*** Delete File:`, `*** Move to:`), and unified diff headers (`+++ b/`, `--- a/`, `+++`, `---`, excluding `/dev/null`) in deterministic deduplicated order. In `internal/harness/policy.go`, `PolicyEngine.Evaluate` MUST validate every extracted write path through `checkProtectedPathWrite`, `resolveInsideWorktree`, `EvaluateProductionWriteGuard`, `checkC3WriteScope`, `isSensitiveFile`, and compiled CEL rules (`review-no-write`, `spec-only-spec-paths`, `implement-freeze-approved-specs`, and extra rules), evaluating merge-conflict exemptions per path. When `isWrite == true` and `extractWritePaths` returns zero target paths, `PolicyEngine.Evaluate` MUST fail closed (`DecisionDeny`) whenever `phase != implement` or any path guard (SDD production gate, oversight protected-path guard, or C3 write-scope/freeze guard) is active. When `ResolveC3WriteScope` returns any error other than `os.ErrNotExist` (such as corrupt `openspec/architecture.yaml`), `PolicyEngine.Evaluate` MUST fail closed with `DecisionDeny` (`Status == StatusC3WriteScopeViolation`). In `internal/harness/file_overlap.go`, `Engine.CheckFileOverlapConflict` MUST inspect every extracted write path against active peer feature worktrees in the same repository group.

#### Scenario: Multi-file apply_patch touching a disallowed path is denied (negative)
- **GIVEN** an active session in `spec` phase (or in `implement` phase with a frozen `openspec/specs/` target or `credentials.json`)
- **WHEN** the agent invokes `apply_patch` whose payload edits an allowed file (`openspec/changes/demo/proposal.md`) and also includes `*** Update File: internal/harness/policy.go` or `*** Move to: openspec/specs/auth/spec.md`
- **THEN** `extractWritePaths` returns all target paths from the patch
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` because at least one extracted target violates phase, oversight, sensitive-file, or CEL rules

#### Scenario: Multi-file unified diff and slice paths are checked for worktree boundary, C3 scope, and file overlap (negative)
- **GIVEN** an active session in `implement` phase with C3 write-scope limited to `internal/harness` and a peer feature worktree that already touched `internal/harness/engine.go`
- **WHEN** the agent invokes `patch` with a unified diff containing `+++ b/../outside.txt` or `+++ b/cmd/ctx/main.go`, or invokes a write tool with `paths: ["internal/harness/policy.go", "internal/harness/engine.go"]`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` on the worktree escape or C3 out-of-scope target
- **AND** `Engine.CheckFileOverlapConflict` returns a conflict for `internal/harness/engine.go` with logical peer metadata and no host absolute paths

#### Scenario: Write tool with zero extractable target paths fails closed when guards are active (negative)
- **GIVEN** a worktree in `spec` phase, or in `implement` phase with `openspec/config.yaml` (SDD gate), oversight protection, or C3 write-scope active
- **WHEN** the agent invokes `apply_patch` or `edit_file` with empty or unparseable arguments from which `extractWritePaths` extracts zero paths
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` instead of failing open

#### Scenario: Corrupt openspec/architecture.yaml causes C3 write-scope resolution to fail closed (negative)
- **GIVEN** a worktree in `implement` phase with a pinned spec and a syntactically corrupt `openspec/architecture.yaml`
- **WHEN** `PolicyEngine.Evaluate` evaluates a write tool call without pre-populated `AllowedWritePaths`
- **THEN** `ResolveC3WriteScope` returns a non-`os.ErrNotExist` error
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "c3_write_scope_violation"` instead of silently ignoring the manifest error

#### Scenario: Valid multi-file apply_patch inside allowed scope passes policy and overlap checks
- **GIVEN** an active session in `implement` phase with valid `SpecSHA256`, C3 write-scope covering `internal/harness`, and no peer overlap
- **WHEN** the agent invokes `apply_patch` updating `internal/harness/policy.go` and `internal/harness/policy_paths.go`
- **THEN** `PolicyEngine.Evaluate` validates both paths and returns `DecisionAllow`
- **AND** `Engine.CheckFileOverlapConflict` returns no conflict

### Requirement: Wrapper-Flag-Aware Sensitive File Shell Read Detection

In `internal/harness/policy_shell.go`, a shared helper `skipShellWrappers(tokens []string) int` MUST advance past leading input redirections, environment assignments (`VAR=val`), and wrapper commands (`env`, `sudo`, `command`, `builtin`) together with their flags and flag arguments (including `env -i`, `env -u VAR`, `command --`, `sudo -n`, `sudo -u USER`, `builtin --`, and chained wrappers). `hasSensitiveFileShellRead` MUST invoke `skipShellWrappers` before classifying the target command so wrapper flags cannot bypass sensitive-file read blocks (`.env`, `.env.*` except `.env.example`, `credentials.json`, `*.key`, `*.pem`, `id_rsa`, `id_ed25519`).

#### Scenario: Sensitive file read behind shell wrappers with flags is denied (negative)
- **GIVEN** an active session in any SDD phase (`spec`, `implement`, or `review`)
- **WHEN** the agent invokes a shell tool with `env -i cat .env`, `env -u HOME rg SECRET credentials.json`, `sudo -n base64 server.key`, `command -- cat id_ed25519`, or `sudo -n env -i -u FOO command -- cat .env`
- **THEN** `skipShellWrappers` resolves the underlying command and `hasSensitiveFileShellRead` returns `true`
- **AND** `PolicyEngine.Evaluate` returns `DecisionDeny` blocking the sensitive-file read

#### Scenario: Benign read-only commands behind wrappers without sensitive targets are not misclassified
- **GIVEN** tokenized shell stages invoking `env -i cat README.md`, `env -u FOO grep -n main cmd/ctx/main.go`, or `command -- ls`
- **WHEN** `hasSensitiveFileShellRead` evaluates those commands
- **THEN** it returns `false` without false-positive sensitive-file blocks

### Requirement: Fail-Closed AuditSpool Reconciliation and Pending-Action Rollback Hygiene

In `internal/harness/audit_spool.go`, `AuditSpool.ReconcileAuditGap` MUST NOT clear `s.globalBlocked` when `sessionID != ""` if unresolved or corrupt markers still exist on disk (`s.hasUnresolvedMarkersLocked("") == true`). `ReconcileAuditGap` MUST propagate errors from `markersRoot.Remove` (other than `os.ErrNotExist`) and from persisting the reconciliation stamp (`os.MkdirAll`, `json.Marshal`, `writeFileDurable`) before clearing any in-memory block state (`s.globalBlocked`, `s.blockedSessions`, `s.blockedSince`, `s.startupMarkerBlocked`). `AuditSpool` MUST clear `s.startupMarkerBlocked` consistently whenever markers are reconciled globally or per session (including on global stamp recovery in `CheckGateBlocked`). `AuditSpool` MUST expose `RemovePendingMarker(actionID string) error` protected by `s.mu.Lock()` using `removeFileInDir(s.markersDir, actionID+".json")` and `syncDir(s.markersDir)` (treating `os.ErrNotExist` as non-fatal). In `internal/harness/engine.go`, `Engine` MUST roll back `EventPreTool` `EnqueueEvent` failures using `spool.RemovePendingMarker(markerActionID)` and `Engine.removePendingActionByID(sessID, markerActionID)` (never removing markers unlocked or popping an unrelated FIFO entry), and `Engine.popPendingForSessionLocked` MUST remove the matched `actionID` from both `pendingByCall` and `pendingByTool`.

#### Scenario: Session-scoped ReconcileAuditGap does not clear globalBlocked while corrupt or foreign markers remain (negative)
- **GIVEN** an `AuditSpool` that entered `globalBlocked == true` due to a corrupt marker file in `markers/` (or an unresolved marker for another session)
- **WHEN** `ReconcileAuditGap("sess-other", "operator-1", "partial reconcile")` is called for a specific session
- **THEN** `s.globalBlocked` remains `true` because `s.hasUnresolvedMarkersLocked("")` is still `true`
- **AND** `CheckGateBlocked("sess-other")` continues to return blocked fail-closed until a full global reconcile succeeds

#### Scenario: ReconcileAuditGap preserves fail-closed lock when marker removal or reconciliation stamp persistence fails (negative)
- **GIVEN** a blocked `AuditSpool` whose `markers/` entry cannot be removed or whose `reconciled/` stamp write fails (for example read-only directory permissions or path collision)
- **WHEN** `ReconcileAuditGap` is called
- **THEN** `ReconcileAuditGap` returns a non-nil error
- **AND** `s.globalBlocked` and `s.blockedSessions` remain intact so `CheckGateBlocked` continues denying gated actions

#### Scenario: Global ReconcileAuditGap clears markers, globalBlocked, and startupMarkerBlocked on success
- **GIVEN** an `AuditSpool` started with both valid and corrupt unresolved markers on disk (`globalBlocked == true` and populated `startupMarkerBlocked`)
- **WHEN** `ReconcileAuditGap("", "operator-1", "full operator unlock")` succeeds
- **THEN** all `.json` marker files (including corrupt ones) are removed from `markers/`, the global reconciliation stamp is durably written, and `globalBlocked`, `blockedSessions`, `blockedSince`, and `startupMarkerBlocked` are all cleared

#### Scenario: PreTool EnqueueEvent failure rolls back exact pending marker and in-memory entry without popping unrelated FIFO entries
- **GIVEN** an active session with an earlier pending action `action-1` queued for tool `edit_file` (empty `toolCallID`) and a second `EventPreTool` call for `edit_file` whose `WritePendingMarker` creates `action-2` but whose `EnqueueEvent` fails
- **WHEN** `Engine.Handle` rolls back the failed `EventPreTool` call
- **THEN** `spool.RemovePendingMarker("action-2")` removes only `action-2.json` under lock and syncs `markers/`
- **AND** `Engine.removePendingActionByID` removes only `action-2` from `pendingByCall` and `pendingByTool`, preserving `action-1` intact for its subsequent `PostToolUse`

#### Scenario: popPendingForSessionLocked cleans both pendingByCall and pendingByTool across call-ID and FIFO pops
- **GIVEN** an `Engine` with a pending action registered under both `pendingByCall` (`call-1 -> action-1`) and `pendingByTool` (`edit_file -> [action-1]`)
- **WHEN** `popPendingForSessionLocked` pops by `toolCallID == "call-1"` (even with `toolName == ""`) OR pops by `toolName == "edit_file"` with empty `toolCallID`
- **THEN** `action-1` is removed from BOTH `pendingByCall` and `pendingByTool` leaving no stale entries in either map
