# Tasks: fix-finish-merge-tree-precheck

## Phase 1: Preflight Merge-Tree Conflict Guard

- [x] **1.1 Add `preflightFinishMergeConflicts` helper in `internal/ctxclient/agent_finish_paths.go`**
  - Implement read-only `preflightFinishMergeConflicts(ctx, absDir, target)` (<= 120 LOC) using `GitHeadSHA`, `isGitAncestor`, `GitMergeTreeCheckRefs`, and `tryResolveSemanticSpecMergeForRefs`.
  - On non-resolvable conflict, fail fast with a clear actionable error listing conflicting file paths and instructing `ctx agent merge-sync --dir <absDir>`.
  - On unexpected git execution error, fail closed before any archive or commit mutation.
- [x] **1.2 Wire precheck before OpenSpec archive in `FinishChange` (`internal/ctxclient/agent_ops.go`)**
  - Invoke `preflightFinishMergeConflicts(ctx, absDir, mergeTarget)` when `opts.Merge && mergeTarget != nil` after `checkFinishArchitectureGate` and strictly before `if isActive { ArchiveChange(...) }`.
  - Preserve the existing post-commit `GitMergeTreeCheckRefs` and semantic spec merge check inside `sdd-merge.lock` as defense-in-depth.

## Phase 2: Hermetic Automated Tests and Verification

- [x] **2.1 Add hermetic tests in `internal/ctxclient/agent_finish_test.go`**
  - Cover all scenarios from `specs/ctx-cli-and-home/spec.md` using `t.TempDir()` and isolated git worktrees without touching host `~/.ctx` or repo `.worktrees/`:
    - `TestFinishChangeMergeTreePrecheckAbortsBeforeArchiveOnConflict` (verifying `openspec/changes/<slug>/`, `.ctx/session.json` phase/spec_slug/spec_sha256, feature `HEAD`, and `mainRoot` remain untouched, and error lists conflicting files + `ctx agent merge-sync --dir <wt>`)
    - `TestFinishChangeMergeTreePrecheckAllowsCleanMerge`
    - `TestFinishChangeMergeTreePrecheckSkipsAlreadyMergedAncestor`
    - `TestFinishChangeMergeTreePrecheckSemanticSpecHandling`
    - `TestFinishChangeWithoutMergeSkipsMergeTreePrecheck`
    - `TestFinishChangePostCommitMergeTreeDefenseInDepth`
- [x] **2.2 Run full verification suite**
  - Run `go test -race ./internal/ctxclient/...`
  - Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
  - Run `ctx agent arch check --dir .`
