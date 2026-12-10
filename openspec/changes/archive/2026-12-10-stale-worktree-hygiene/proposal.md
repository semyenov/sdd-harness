# Proposal: Stale Worktree Hygiene Detector (SDD-25)

## Problem Statement

Long-running multi-agent and developer workflows create temporary Git worktrees for isolated tasks. Over time, abandoned or completed worktrees accumulate on disk. Automatically deleting worktrees without checking their state risks losing uncommitted work, while leaving merged or stale clean worktrees indefinitely wastes disk space and clutters `git worktree list`.

## Proposed Solution

Add a pure-Go stale worktree classifier in `internal/gitops/stale_worktrees.go`:
- Define `WorktreeInfo` (`Path`, `Branch`, `LastActivity`, `Dirty`, `MergedToMain`) and `StaleWorktreeReport` (`SafeToPrune`, `NeedsAttention`).
- Implement `ClassifyStaleWorktrees(items []WorktreeInfo, now time.Time, staleAfter time.Duration) StaleWorktreeReport`:
  - Clean (`!Dirty`) worktrees that are either already merged into `main` (`MergedToMain`) or inactive longer than `staleAfter` are classified into `SafeToPrune`.
  - Dirty (`Dirty`) worktrees that are inactive longer than `staleAfter` are classified into `NeedsAttention` and are never marked safe to prune.
  - Active, unmerged worktrees (and active dirty worktrees) are left out of both lists.

## Scope

- `openspec/changes/stale-worktree-hygiene/`
- `internal/gitops/stale_worktrees.go`
- `internal/gitops/stale_worktrees_test.go`

## Non-Goals

- Invoking `git worktree remove` or `git worktree prune` directly from the classifier.
- Automatic silent deletion of dirty worktrees.
