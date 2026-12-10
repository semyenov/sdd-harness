# Design: Stale Worktree Hygiene Detector (SDD-25)

## Architecture

`ClassifyStaleWorktrees` is a pure, deterministic classification function in package `gitops` (`internal/gitops/stale_worktrees.go`) with no filesystem or subprocess side effects. Callers gather worktree metadata and pass a slice of `WorktreeInfo` along with the reference timestamp `now` and inactivity threshold `staleAfter`.

## Data Types

```go
type WorktreeInfo struct {
	Path         string
	Branch       string
	LastActivity time.Time
	Dirty        bool
	MergedToMain bool
}

type StaleWorktreeReport struct {
	SafeToPrune    []WorktreeInfo
	NeedsAttention []WorktreeInfo
}
```

## Classification Rules

For each `item` in `items` (preserving input order):
1. Compute `stale := now.Sub(item.LastActivity) > staleAfter`.
2. If `!item.Dirty`:
   - If `item.MergedToMain || stale`, append `item` to `report.SafeToPrune`.
3. Else (`item.Dirty`):
   - If `stale`, append `item` to `report.NeedsAttention`.
   - Never append a dirty worktree to `report.SafeToPrune`, even if `item.MergedToMain` is true.

## Safety Invariants

- Dirty worktrees are never included in `SafeToPrune`.
- Active worktrees (`now.Sub(item.LastActivity) <= staleAfter`) that are not cleanly merged to `main` are omitted from both `SafeToPrune` and `NeedsAttention`.
- Repeated calls with identical inputs produce identical output order and contents.
