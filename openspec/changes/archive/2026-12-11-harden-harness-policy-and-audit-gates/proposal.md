---
wave: 1
owned_paths:
  - internal/harness/policy.go
  - internal/harness/policy_paths.go
  - internal/harness/file_overlap.go
  - internal/harness/oversight.go
  - internal/harness/policy_shell.go
  - internal/harness/audit_spool.go
  - internal/harness/engine.go
---
# Proposal: harden-harness-policy-and-audit-gates

## Why

Several fail-open bypasses and state-hygiene defects exist in `internal/harness`:

1. Multi-file write tools (`apply_patch`, `patch`, and slice-based write arguments) are not unpacked by `extractPath`, leaving `PolicyEngine.Evaluate` and `Engine.CheckFileOverlapConflict` blind to secondary or patch-embedded target paths; when zero paths are extracted from a write tool call, guards fail open, and `PolicyEngine.Evaluate` silently ignores non-`os.ErrNotExist` errors from `ResolveC3WriteScope` (such as corrupt `openspec/architecture.yaml`).
2. Shell oversight in `oversight.go` checks raw substrings in `checkProtectedPathShellMutation` (bypassed by quote-splitting such as `rm ".agents/""skills/ctx/SKILL.md"` or `echo x > "openspec/""architecture.yaml"`), and both `oversight.go` and `policy_shell.go` fail to skip shell wrapper flags (`env -i`, `env -u VAR`, `command --`, `sudo -n`, `builtin`) before evaluating obfuscation and sensitive-file read rules.
3. In `audit_spool.go`, `ReconcileAuditGap` can clear `globalBlocked` during a session-scoped reconcile even when corrupt or unresolved markers remain on disk, ignores `markersRoot.Remove` and `writeFileDurable` errors before clearing in-memory locks, and leaves `startupMarkerBlocked` stale; in `engine.go`, `PreTool` rollback after `EnqueueEvent` failure removes the marker without `AuditSpool` locking and calls `consumePendingAction` (which can pop an unrelated FIFO action), while `popPendingForSessionLocked` can leave stale entries in `pendingByCall` or `pendingByTool`.

## What Changes

- Update capability `harness-daemon-and-hooks` with fail-closed multi-file write-path extraction (`extractWritePaths`), fail-closed empty-target write rejection, fail-closed C3 scope parse error handling, multi-path file overlap checks, wrapper-flag-aware sensitive-file shell read detection (`skipShellWrappers`), fail-closed `AuditSpool.ReconcileAuditGap`, locked `AuditSpool.RemovePendingMarker`, exact `Engine.removePendingActionByID` rollback, and symmetric `popPendingForSessionLocked` map cleanup.
- Update capability `harness-oversight` with quote-aware protected-path shell mutation detection (`tokenizeShellArgsLoose`) and wrapper-flag-aware linear-time shell obfuscation detection (`skipShellWrappers`).

## Boundaries & Constraints

- **Always:** Enforce fail-closed decisions across all extracted write paths, keep shell oversight zero-regex and linear-time within the `<25 ms` `ctx hook` fast-path budget, preserve mutex-safe and durable (`os.OpenRoot` + `syncDir`) spool operations, and keep all tests hermetic (`t.TempDir()`).
- **Ask First:** Any change to public `hookwire` wire schema, CEL rule variable contracts, or operator CLI unlock workflows requires explicit human confirmation.
- **Never:** Bypass SDD phase gates, allow corrupt manifests or corrupt audit markers to fail open, log raw secrets/PII/prompts, or modify files outside the declared `owned_paths` and corresponding `internal/harness/*_test.go` files.

## Non-Goals

- Changing `hookwire` protocol envelopes or agent adapter wire formats (`internal/adapters/*`).
- Replacing native shell tokenization with an external shell parser or introducing non-Go runtimes.
- Altering control-plane HTTP APIs, PostgreSQL schemas, or `audit.v1` batch acknowledgement contracts.
