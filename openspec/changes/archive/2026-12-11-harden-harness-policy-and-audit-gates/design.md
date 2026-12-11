# Design: harden-harness-policy-and-audit-gates

## Architecture

This change hardens three security and reliability boundaries inside `internal/harness` without introducing external dependencies or breaking the `<25 ms` fast-path hook latency budget.

### 1. Multi-File Write-Path Extraction and Fail-Closed Policy/C3/Overlap Evaluation

- `extractWritePaths(toolName string, args map[string]any) []string` in `internal/harness/policy_paths.go` extracts every candidate write target in deterministic deduplicated order from:
  - Single-path keys (`path`, `Path`, `file_path`, `TargetFile`, `filename`, `file`).
  - Slice arguments (`paths`, `files`) containing `[]string` or `[]any` strings.
  - Patch payloads (such as `patch`, `input`, `diff`, `content`, `patch_text`, `raw_input`) for `apply_patch`/`patch` tools, parsing `*** Add File:`, `*** Update File:`, `*** Delete File:`, `*** Move to:` directives as well as unified diff headers (`+++ b/<path>`, `--- a/<path>`, `+++ <path>`, `--- <path>`, excluding `/dev/null`).
- `PolicyEngine.Evaluate` in `internal/harness/policy.go`:
  - For `isWrite == true`, resolves all extracted targets via `extractWritePaths`.
  - Fails closed (`DecisionDeny`) when `len(rawPaths) == 0` and either `in.Phase != contracts.PhaseImplement` or any path guard is active (SDD production gate via `in.EnforceSDDGate || hasOpenSpecConfig(in.WorktreeRoot)` outside `oneshot`, oversight protected-path guard, or C3 write-scope/freeze guard).
  - Resolves C3 write scope via `ResolveC3WriteScope(in.WorktreeRoot, in.PinnedSpecPath, nil)` when `len(in.AllowedWritePaths) == 0 && in.Phase == contracts.PhaseImplement && in.WorktreeRoot != "" && in.PinnedSpecPath != ""`; any returned error other than `os.ErrNotExist` (for example corrupt `openspec/architecture.yaml`) immediately returns `DecisionDeny` with `Status: StatusC3WriteScopeViolation`.
  - Evaluates EVERY extracted write path sequentially through `checkProtectedPathWrite` (raw), `resolveInsideWorktree`, `checkProtectedPathWrite` (resolved), `EvaluateProductionWriteGuard`, `checkC3WriteScope`, `isSensitiveFile`, and all compiled CEL rules (`review-no-write`, `spec-only-spec-paths`, `implement-freeze-approved-specs`, and extra rules) with merge-conflict bypass evaluated per path. Any single violating target denies the entire tool call.
- `Engine.CheckFileOverlapConflict` in `internal/harness/file_overlap.go` inspects every path returned by `extractWritePaths(toolLower, req.ToolArgs)` against `e.touchedFiles` across peer active feature worktrees in the same repository group, failing closed on the first overlapping non-ignored target.

### 2. Quote-Aware Shell Oversight and Shared Wrapper-Flag Skipping

- `skipShellWrappers(tokens []string) int` (shared by `internal/harness/oversight.go` and `internal/harness/policy_shell.go`) iteratively advances past:
  - Leading input redirection tokens (`<` + target, `<target`) when present.
  - Leading `VAR=val` environment assignments.
  - Wrapper commands `env`, `sudo`, `command`, and `builtin` together with their known flags and flag arguments (e.g., `env -i`, `env -u VAR`, `env -C DIR`, `env --unset=VAR`, `env --`, `command -p`, `command --`, `sudo -n`, `sudo -u USER`, `sudo --user=USER`, `sudo --`, `builtin --`), as well as post-wrapper `VAR=val` assignments and chained wrappers.
- `checkProtectedPathShellMutation` in `internal/harness/oversight.go` splits mutating shell commands across top-level command separators and pipe stages, tokenizes/unquotes arguments with `tokenizeShellArgsLoose`, strips redirection/assignment prefixes (`>`, `>>`, `1>`, `2>`, `<`, `key=val`), and checks each unquoted candidate via `matchProtectedRawPath` / `matchProtectedRelPath` (in addition to raw substring checks). Quote-splitting (`".agents/""skills/ctx/SKILL.md"`, `"openspec/""architecture.yaml"`, `~/.ctx/"cre""dentials.json"`) is deterministically caught while read-only commands remain allowed.
- `hasBase64PipeToShell`, `hasEvalCommandSubstitution`, and `hasPythonInlineExec` in `internal/harness/oversight.go`, plus `hasSensitiveFileShellRead` in `internal/harness/policy_shell.go`, all call `tokenizeShellArgsLoose` + `skipShellWrappers` so wrapper flags cannot mask obfuscated execution or sensitive-file reads. All checks remain O(N) and regex-free for oversight.

### 3. Fail-Closed AuditSpool Reconciliation and Pending-Action Rollback Hygiene

- `AuditSpool.ReconcileAuditGap` in `internal/harness/audit_spool.go`:
  - Enqueues the `audit.reconcile` event first.
  - For global reconciliation (`sessionID == ""`), removes every `.json` marker file directly via `markersRoot.Remove(ent.Name())` without skipping unreadable/corrupt files; for session-scoped reconciliation (`sessionID != ""`), removes markers matching `sessionID`. Any non-`os.ErrNotExist` removal error is returned immediately without clearing in-memory blocks.
  - Calls `syncDir(s.markersDir)`, marshals and durably persists the reconciliation stamp (`os.MkdirAll` + `writeFileDurable`), propagating any error BEFORE mutating in-memory block maps or `globalBlocked`.
  - Clears `s.startupMarkerBlocked` consistently (`make(map[string]bool)` on global reconcile and in `CheckGateBlocked` global recovery; `delete(s.startupMarkerBlocked, sessionID)` on session-scoped reconcile).
  - On session-scoped reconcile (`sessionID != ""`), clears `s.globalBlocked` and removes `unlock_note.json` ONLY if `len(s.blockedSessions) == 0 && !s.hasUnresolvedMarkersLocked("")`, preventing a session-scoped reconcile from unlocking a corrupt-marker global lock.
- `AuditSpool.RemovePendingMarker(actionID string) error` provides mutex-protected marker removal via `removeFileInDir(s.markersDir, actionID+".json")` + `syncDir(s.markersDir)`, ignoring `os.ErrNotExist`.
- `Engine.removePendingActionByID(sessionID, actionID string)` in `internal/harness/engine.go` removes the exact `actionID` from both `e.pendingByCall` and `e.pendingByTool` under `e.mu.Lock()`. `Engine.Handle` uses `spool.RemovePendingMarker(markerActionID)` + `e.removePendingActionByID(sessID, markerActionID)` on `EventPreTool` `EnqueueEvent` failure instead of unlocked `os.Remove` + `consumePendingAction`.
- `Engine.popPendingForSessionLocked` removes the popped `actionID` from BOTH `e.pendingByCall` and `e.pendingByTool` regardless of whether lookup succeeded via `toolCallID` or `toolName` FIFO.

## Code Map

- `internal/harness/policy_paths.go` -- adds `extractWritePaths(toolName string, args map[string]any) []string` and helpers for `apply_patch` directives, unified diff headers, and slice args (`paths`/`files`).
- `internal/harness/policy.go` -- updates `PolicyEngine.Evaluate` to validate every path from `extractWritePaths`, fail closed on zero extracted write paths when guards are active, and fail closed on non-`os.ErrNotExist` `ResolveC3WriteScope` errors.
- `internal/harness/file_overlap.go` -- updates `Engine.CheckFileOverlapConflict` to check every path extracted by `extractWritePaths`.
- `internal/harness/oversight.go` -- updates `checkProtectedPathShellMutation` to use `tokenizeShellArgsLoose` against quote-splitting and updates `hasBase64PipeToShell`, `hasEvalCommandSubstitution`, and `hasPythonInlineExec` to use `skipShellWrappers`.
- `internal/harness/policy_shell.go` -- introduces shared `skipShellWrappers(tokens []string) int` and wires it into `hasSensitiveFileShellRead`.
- `internal/harness/audit_spool.go` -- hardens `ReconcileAuditGap` (no global unlock while unresolved/corrupt markers exist, propagate `markersRoot.Remove` and `writeFileDurable` errors before state mutation, clear `startupMarkerBlocked` consistently) and adds `RemovePendingMarker(actionID string) error`.
- `internal/harness/engine.go` -- adds `removePendingActionByID(sessionID, actionID string)`, uses `spool.RemovePendingMarker` + `removePendingActionByID` in `EventPreTool` rollback, and updates `popPendingForSessionLocked` to clean both `pendingByCall` and `pendingByTool`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-11 (Pass 1 -- Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=6 (3 high, 2 medium, 1 low), defer=2 (quote-split shell verbs / cd-split multi-command AST parsing; pre-existing 212-LOC Engine.Handle), reject=0`. Addressed all 6 `patch` findings:
  1. `policy_paths.go`: isolated `apply_patch` (`*** Begin Patch`) from unified-diff `--- `/`+++ ` parsing, added hunk-count tracking for unified diffs, parsed `diff --git` / `rename` / `copy` headers, unquoted C-escaped paths via `strconv.Unquote`, and stripped space/tab-separated trailing metadata on unquoted diff headers.
  2. `policy_shell.go` + `oversight.go`: added `unwrapShellTokens` expanding `env -S` / `--split-string` in place, added `sudo -R`/`--chroot`, `exec`, `nohup`, `nice`, `time`, leading fd redirections (`2>/dev/null`, `0<.env`), and attached `<` redirection checks (`0<.env`, `cat<.e''nv`).
  3. `oversight.go` + `policy.go`: caught `&>` / `&>>` in `reLeaseMutatingExtra`, split unspaced attached redirections (`x>path`), canonicalized paths with `filepath.Clean`, and skipped `checkProtectedPathShellMutation` when `isReadOnlyShellCommand` is true.
  4. `audit_spool.go`: normalized `sessionID = strings.TrimSpace(sessionID)`, persisted reconciliation stamp before deleting markers, preserved `globalBlocked` on unreadable markers and pure global locks (`MarkSessionBlocked("", ...)`).
  5. `engine.go`: prevented `popPendingForSessionLocked` from stealing `pendingByTool` entries bound to a different non-empty `toolCallID`.
  6. Closed all corresponding test coverage gaps and simplified `shouldFailClosedEmptyWritePath`.

## Verification Strategy

- Run `go test -race ./internal/harness/...` with hermetic `t.TempDir()` fixtures covering every positive and negative scenario below.
- Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.

### Scenario -> Test Mapping

| Capability | Scenario | Target Test |
| --- | --- | --- |
| `harness-daemon-and-hooks` | Multi-file `apply_patch` touching a disallowed path is denied (negative) | `internal/harness/policy_paths_test.go`: `TestExtractWritePathsAndPolicyMultiFileDeny` |
| `harness-daemon-and-hooks` | Multi-file unified diff and slice paths are checked for worktree boundary, C3 scope, and file overlap (negative) | `internal/harness/policy_paths_test.go`, `internal/harness/c3_write_scope_test.go`, `internal/harness/file_overlap_test.go`: `TestMultiFileUnifiedDiffAndSliceGuards`, `TestCheckFileOverlapConflictApplyPatchMultiFile` |
| `harness-daemon-and-hooks` | Write tool with zero extractable target paths fails closed when guards are active (negative) | `internal/harness/policy_fail_closed_test.go`: `TestWriteToolZeroExtractablePathsFailClosed` |
| `harness-daemon-and-hooks` | Corrupt `openspec/architecture.yaml` causes C3 write-scope resolution to fail closed (negative) | `internal/harness/c3_write_scope_test.go`: `TestPolicyEvaluateFailsClosedOnCorruptArchitectureYAML` |
| `harness-daemon-and-hooks` | Valid multi-file `apply_patch` inside allowed scope passes policy and overlap checks | `internal/harness/policy_paths_test.go`, `internal/harness/file_overlap_test.go`: `TestApplyPatchAllowedMultiFilePasses` |
| `harness-daemon-and-hooks` | Sensitive file read behind shell wrappers with flags is denied (negative) | `internal/harness/policy_shell_test.go`: `TestSensitiveFileShellReadWrapperFlagsDenied` |
| `harness-daemon-and-hooks` | Benign read-only commands behind wrappers without sensitive targets are not misclassified | `internal/harness/policy_shell_test.go`: `TestSkipShellWrappersBenignCommands` |
| `harness-daemon-and-hooks` | Session-scoped `ReconcileAuditGap` does not clear `globalBlocked` while corrupt or foreign markers remain (negative) | `internal/harness/audit_spool_root_test.go`: `TestReconcileAuditGapSessionDoesNotClearCorruptGlobalLock` |
| `harness-daemon-and-hooks` | `ReconcileAuditGap` preserves fail-closed lock when marker removal or reconciliation stamp persistence fails (negative) | `internal/harness/audit_spool_root_test.go`: `TestReconcileAuditGapPropagatesRemoveAndStampErrors` |
| `harness-daemon-and-hooks` | Global `ReconcileAuditGap` clears markers, `globalBlocked`, and `startupMarkerBlocked` on success | `internal/harness/audit_spool_root_test.go`: `TestReconcileAuditGapGlobalClearsStartupMarkerBlocked` |
| `harness-daemon-and-hooks` | `PreTool` `EnqueueEvent` failure rolls back exact pending marker and in-memory entry without popping unrelated FIFO entries | `internal/harness/audit_spool_root_test.go` / `internal/harness/harness_test.go`: `TestPreToolEnqueueFailureRollsBackExactPendingAction` |
| `harness-daemon-and-hooks` | `popPendingForSessionLocked` cleans both `pendingByCall` and `pendingByTool` across call-ID and FIFO pops | `internal/harness/harness_test.go`: `TestPopPendingForSessionLockedCleansBothMaps` |
| `harness-oversight` | Quote-split shell mutation targeting `.agents/skills/ctx/` is denied (negative) | `internal/harness/oversight_test.go`: `TestCheckProtectedPathShellMutationQuoteSplitting` |
| `harness-oversight` | Quote-split shell redirection targeting `openspec/architecture.yaml` is denied unless authorized (negative) | `internal/harness/oversight_test.go`: `TestCheckProtectedPathShellMutationQuoteSplitting` |
| `harness-oversight` | Quote-split shell mutation targeting `credentials.json` is denied (negative) | `internal/harness/oversight_test.go`: `TestCheckProtectedPathShellMutationQuoteSplitting` |
| `harness-oversight` | Read-only shell inspection of protected paths remains allowed | `internal/harness/oversight_test.go`: `TestCheckProtectedPathShellMutationQuoteSplitReadOnlyAllowed` |
| `harness-oversight` | Base64 pipe to shell wrapped with `env` or `sudo` flags is denied (negative) | `internal/harness/oversight_test.go`: `TestShellObfuscationWrapperFlagsDenied` |
| `harness-oversight` | Eval command substitution wrapped with `command` or `builtin` flags is denied (negative) | `internal/harness/oversight_test.go`: `TestShellObfuscationWrapperFlagsDenied` |
| `harness-oversight` | Python inline exec wrapped with `env` or `sudo` flags is denied (negative) | `internal/harness/oversight_test.go`: `TestShellObfuscationWrapperFlagsDenied` |
| `harness-oversight` | Benign wrapped commands are not blocked by obfuscation detection | `internal/harness/oversight_test.go`: `TestShellObfuscationWrapperFlagsBenignAllowed` |
