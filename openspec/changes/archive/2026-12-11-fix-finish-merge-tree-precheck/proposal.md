---
wave: 3
owned_paths:
  - internal/ctxclient/agent_ops.go
  - internal/ctxclient/agent_finish_paths.go
  - internal/ctxclient/agent_finish_test.go
---
# Proposal: fix-finish-merge-tree-precheck

## Why

Currently, `FinishChange` (`internal/ctxclient/agent_ops.go`) with `opts.Merge == true` archives the active OpenSpec change (`ArchiveChange`) and creates the archive/finalization commit before running `git merge-tree --write-tree` against the resolved target base branch. When `merge-tree` subsequently detects a conflict in a production file, `openspec/changes/<slug>/` has already been moved into `openspec/changes/archive/` and `.ctx/session.json` has already been reset to `phase=spec, spec=none`. That strands the agent in `phase=spec` where fail-closed SDD hooks block editing the conflicted production file during `ctx agent merge-sync`.

## What Changes

- Add a focused, read-only preflight helper `preflightFinishMergeConflicts` in `internal/ctxclient/agent_finish_paths.go` (<= 120 LOC) using native `git merge-tree --write-tree` via `GitMergeTreeCheckRefs`.
- Invoke `preflightFinishMergeConflicts` in `FinishChange` (`internal/ctxclient/agent_ops.go`) when `opts.Merge == true` (and feature `HEAD` is not already an ancestor of the target base branch) BEFORE calling `ArchiveChange` or creating any commit.
- On conflict detection, fail fast before archiving, leaving `openspec/changes/<slug>/`, `.ctx/session.json` (phase and pinned spec), feature `HEAD`, and `mainRoot` completely untouched, with an actionable error listing the conflicting files and instructing `ctx agent merge-sync --dir <wt>`.
- Preserve clean semantic spec-only merge compatibility (`tryResolveSemanticSpecMergeForRefs`) and preserve the existing post-commit `GitMergeTreeCheckRefs` check inside the merge lock as defense-in-depth.
- Add hermetic automated tests in `internal/ctxclient/agent_finish_test.go` covering conflict fail-fast, clean merge, `AlreadyMerged` ancestor skip, semantic spec conflict handling, `Merge=false` bypass, and post-commit defense-in-depth.

## Boundaries & Constraints

- **Always:** Keep `preflightFinishMergeConflicts` strictly read-only (`git merge-tree --write-tree` via `GitMergeTreeCheckRefs` without mutating `mainRoot` or the feature worktree), keep every new or extracted helper <= 120 LOC, use native `git` via `internal/gitops` with explicit argument slices, and keep all tests hermetic with `t.TempDir()`.
- **Ask First:** Any change to public CLI flags, HTTP/MCP contracts, `FinishChangeOptions`/`FinishChangeResult` schemas, or files outside `owned_paths`.
- **Never:** Modify Go files outside `owned_paths`, remove the post-commit `merge-tree` defense-in-depth guard inside `sdd-merge.lock`, weaken fail-closed SDD phase gates, or log raw secrets/PII.

## Non-Goals

- Changing `ctx agent merge-sync` behavior or adding automatic code-file conflict resolution.
- Modifying `internal/ctxclient/agent_ops_preflight.go` or `internal/gitops/git.go`.
- Altering `FinishChange` behavior when `opts.Merge == false`.
