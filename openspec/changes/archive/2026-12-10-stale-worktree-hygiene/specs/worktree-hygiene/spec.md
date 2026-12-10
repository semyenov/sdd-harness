# Worktree Hygiene Specification

## ADDED Requirements

### Requirement: Classify clean merged or stale worktrees as safe to prune

`ClassifyStaleWorktrees` SHALL classify any worktree with `Dirty == false` into `SafeToPrune` when either `MergedToMain == true` or `now.Sub(LastActivity) > staleAfter`, preserving input order.

#### Scenario: Clean worktree merged to main is safe to prune even if recently active
- GIVEN a `WorktreeInfo` with `Dirty: false`, `MergedToMain: true`, and `LastActivity` within `staleAfter` of `now`
- WHEN `ClassifyStaleWorktrees` is called
- THEN the worktree is included in `SafeToPrune`
- AND `NeedsAttention` is empty

#### Scenario: Clean worktree inactive longer than staleAfter is safe to prune
- GIVEN a `WorktreeInfo` with `Dirty: false`, `MergedToMain: false`, and `now.Sub(LastActivity) > staleAfter`
- WHEN `ClassifyStaleWorktrees` is called
- THEN the worktree is included in `SafeToPrune`
- AND `NeedsAttention` is empty

#### Scenario: Active clean unmerged worktree is kept untouched
- GIVEN a `WorktreeInfo` with `Dirty: false`, `MergedToMain: false`, and `now.Sub(LastActivity) <= staleAfter`
- WHEN `ClassifyStaleWorktrees` is called
- THEN `SafeToPrune` is empty
- AND `NeedsAttention` is empty

### Requirement: Protect dirty stale worktrees from silent pruning

`ClassifyStaleWorktrees` SHALL never place a worktree with `Dirty == true` into `SafeToPrune`, and SHALL place any worktree with `Dirty == true` and `now.Sub(LastActivity) > staleAfter` into `NeedsAttention`.

#### Scenario: Dirty stale worktree requires attention and is not safe to prune
- GIVEN a `WorktreeInfo` with `Dirty: true` and `now.Sub(LastActivity) > staleAfter`
- WHEN `ClassifyStaleWorktrees` is called
- THEN the worktree is included in `NeedsAttention`
- AND `SafeToPrune` is empty

#### Scenario: Dirty merged stale worktree still requires attention
- GIVEN a `WorktreeInfo` with `Dirty: true`, `MergedToMain: true`, and `now.Sub(LastActivity) > staleAfter`
- WHEN `ClassifyStaleWorktrees` is called
- THEN the worktree is included in `NeedsAttention`
- AND `SafeToPrune` is empty

#### Scenario: Active dirty worktree is neither pruned nor flagged
- GIVEN a `WorktreeInfo` with `Dirty: true` and `now.Sub(LastActivity) <= staleAfter`
- WHEN `ClassifyStaleWorktrees` is called
- THEN `SafeToPrune` is empty
- AND `NeedsAttention` is empty
