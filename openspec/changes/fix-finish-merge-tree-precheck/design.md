# Design: fix-finish-merge-tree-precheck

## Architecture

This change operates entirely within component `ctxclient` (`internal/ctxclient`) and reuses existing read-only primitives from `internal/gitops` (`GitMergeTreeCheckRefs`, `GitHeadSHA`, `isGitAncestor`) and `internal/openspec` (via `tryResolveSemanticSpecMergeForRefs` in `internal/ctxclient/agent_finish_merge.go`). No new cross-component imports are introduced, preserving all C3 boundaries declared in `openspec/architecture.yaml`. OpenViking AGPL-3.0 boundaries are unaffected (no OpenViking calls are added or modified).

### Control Flow in `FinishChange`

1. `prepareFinishPreflight(ctx, opts)` resolves `absDir`, `change`, `mergeTarget` (`branch`, `mainRoot`, `mainBranch`), session binding, dirty status, and review snapshot.
2. When `commitRequested`, `preflightFinishCommit(...)` validates commit paths and dirty entries.
3. `checkFinishArchitectureGate(ctx, absDir)` validates C3 architecture boundaries.
4. **New step (BEFORE `ArchiveChange`):** When `opts.Merge && mergeTarget != nil`, `FinishChange` calls `preflightFinishMergeConflicts(ctx, absDir, mergeTarget)`.
5. Only if `preflightFinishMergeConflicts` returns `nil` does `FinishChange` proceed to `ArchiveChange`, post-archive validation/snapshot update, `commitFinishChanges`, and the existing `sdd-merge.lock` critical section.
6. Inside `sdd-merge.lock`, the existing post-commit `GitMergeTreeCheckRefs(ctx, mainRoot, mainBranch, branch)` + `tryResolveSemanticSpecMergeForRefs` check before `git merge --no-edit` remains intact as defense-in-depth (catching conflicts introduced by newly committed edits, archive spec deltas in `openspec/specs/`, or concurrent advances to `mainBranch`).

### Helper Contract: `preflightFinishMergeConflicts`

Located in `internal/ctxclient/agent_finish_paths.go` (kept focused and <= 120 LOC):

```go
func preflightFinishMergeConflicts(ctx context.Context, absDir string, target *finishMergeTarget) error
```

Behavior:
- If `target == nil`, return `nil`.
- Resolve the feature worktree's current `HEAD` commit via `GitHeadSHA(ctx, absDir)` (falling back to `target.branch` if empty).
- If `isGitAncestor(ctx, target.mainRoot, headRef, target.mainBranch)` is true (covering both `AlreadyMerged` retries and branches whose `HEAD` has not diverged from `mainBranch`), return `nil`.
- Run read-only `GitMergeTreeCheckRefs(ctx, target.mainRoot, target.mainBranch, headRef)` (`git merge-tree --write-tree --name-only -z <mainBranch> <headRef>`). Neither `mainRoot` nor `absDir` working trees, indexes, refs, or `.ctx/` files are modified.
- If `GitMergeTreeCheckRefs` returns a non-nil execution error (git exit code other than 0 or 1, e.g. invalid ref or I/O error), fail closed and return a wrapped error before archiving.
- If `mtRes.Clean` is true, return `nil`.
- If `!mtRes.Clean`:
  - Call `tryResolveSemanticSpecMergeForRefs(ctx, target.mainRoot, target.mainBranch, headRef, mtRes.ConflictFiles)` (read-only `git merge-base` + `git show` + `openspec.MergeBaselineSpec3Way`).
  - If `semanticErr != nil`, fail fast before archiving with an error naming the conflicting spec requirement/files and instructing `ctx agent merge-sync --dir <absDir>`.
  - If `len(resolvedSpecs) > 0` (all conflicts are cleanly mergeable `openspec/specs/<cap>/spec.md` deltas), return `nil` so `FinishChange` proceeds to archive, commit, and semantic merge.
  - Otherwise (one or more production/non-spec files conflict), fail fast before archiving and return an actionable error that:
    - states a merge conflict exists between `target.branch` and `target.mainBranch`,
    - explicitly notes that OpenSpec archive was skipped and `mainRoot`, feature worktree, and `.ctx/session.json` remain untouched,
    - lists conflicting file paths from `mtRes.ConflictFiles` (falling back to `mtRes.Output` when the slice is empty),
    - instructs the operator/agent to run `ctx agent merge-sync --dir <absDir>`.

### Failure Modes and Guarantees

- **Precheck conflict detected:** `FinishChange` returns `(nil, err)` before `ArchiveChange` runs. `openspec/changes/<slug>/` stays in place, `openspec/changes/archive/` receives no new directory, `.ctx/session.json` preserves its original `phase` (`implement` or `review`), `spec_slug`, and `spec_sha256`, feature `HEAD` SHA is unchanged, and `mainRoot` has no dirty files and no `MERGE_HEAD`.
- **Git command error in precheck:** Fail-closed; `FinishChange` aborts before archiving.
- **Uncommitted-only branch (`HEAD` is ancestor of `mainBranch`) or archive-introduced spec conflict:** Precheck returns `nil`; the preserved post-commit `GitMergeTreeCheckRefs` check inside `sdd-merge.lock` catches the conflict before `git merge` and keeps `mainRoot` clean.
- **Security / PII:** Error messages include only branch names, worktree paths, and git-relative conflict file paths; no secrets, tokens, or PII are logged.

## Code Map

- `internal/ctxclient/agent_finish_paths.go` -- add `preflightFinishMergeConflicts` helper (<= 120 LOC) performing read-only ancestor skip, `GitMergeTreeCheckRefs` precheck, semantic spec compatibility check, and actionable conflict error formatting.
- `internal/ctxclient/agent_ops.go` -- call `preflightFinishMergeConflicts(ctx, absDir, mergeTarget)` in `FinishChange` when `opts.Merge && mergeTarget != nil` right before `if isActive { ArchiveChange(...) }`, preserving the post-commit `GitMergeTreeCheckRefs` check inside `sdd-merge.lock`.
- `internal/ctxclient/agent_finish_test.go` -- new hermetic test suite covering precheck conflict fail-fast, state preservation (`openspec/changes/<slug>/`, `.ctx/session.json`, `HEAD`, `main`), clean merge, `AlreadyMerged` ancestor skip, semantic spec conflict handling, `Merge=false` bypass, and post-commit defense-in-depth.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **Pass 1 (2026-12-11):** `intent_gap=0, bad_spec=0, patch=2 (1 medium, 1 low), defer=2 (uncommitted-working-tree conflict precheck conflicts with pre-existing agent_ops_test.go:1108-1175 Committed==true contract; pre-existing 326-LOC FinishChange), reject=0`.
  - Patched (medium): Pinned `mainRef` to immutable `GitHeadSHA(ctx, target.mainRoot)` once at the top of `preflightFinishMergeConflicts` and passed it to `isGitAncestor`, `GitMergeTreeCheckRefs`, and `tryResolveSemanticSpecMergeForRefs` while keeping `target.mainBranch` in human-readable error messages.
  - Patched (low): Passed `isActive bool` into `preflightFinishMergeConflicts` so already-archived `--merge` retries emit `"перед слиянием в <mainBranch>"` instead of claiming OpenSpec archiving was skipped, covered by `TestFinishChangeMergeTreePrecheckArchivedChangeWording`.

## Verification Strategy

All tests in `internal/ctxclient/agent_finish_test.go` MUST be hermetic using `t.TempDir()`, temporary git repos/worktrees, and isolated `CTX_HOME`/`HOME` without touching host `~/.ctx` or repo `.worktrees/`.

### Scenario -> Test Mapping

| Spec Scenario | Test Function (`internal/ctxclient/agent_finish_test.go`) | Kind |
| --- | --- | --- |
| Production file conflict aborts FinishChange before archive and preserves session | `TestFinishChangeMergeTreePrecheckAbortsBeforeArchiveOnConflict` | Negative / Fail-fast |
| Clean diverged feature branch passes precheck and merges cleanly | `TestFinishChangeMergeTreePrecheckAllowsCleanMerge` | Positive |
| Already-merged branch skips precheck failure and completes idempotently | `TestFinishChangeMergeTreePrecheckSkipsAlreadyMergedAncestor` | Positive / Edge |
| Semantic spec-only conflicts allow clean merge while true spec conflicts fail before archive | `TestFinishChangeMergeTreePrecheckSemanticSpecHandling` | Positive & Negative |
| FinishChange without Merge skips merge-tree precheck | `TestFinishChangeWithoutMergeSkipsMergeTreePrecheck` | Negative / Scope |
| Post-commit merge-tree check still guards archive-induced or uncommitted conflicts | `TestFinishChangePostCommitMergeTreeDefenseInDepth` | Negative / Defense |

Verification commands:
- `go test -race ./internal/ctxclient/...`
- `make check`
- `ctx agent spec validate --dir . --change fix-finish-merge-tree-precheck`
- `ctx agent arch check --dir .`
