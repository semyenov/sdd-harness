package gitops

import "time"

// WorktreeInfo describes the hygiene state of a single Git worktree.
type WorktreeInfo struct {
	Path         string
	Branch       string
	LastActivity time.Time
	Dirty        bool
	MergedToMain bool
}

// StaleWorktreeReport partitions worktrees into those safe to prune and those
// that require human attention because they have uncommitted changes.
type StaleWorktreeReport struct {
	SafeToPrune    []WorktreeInfo
	NeedsAttention []WorktreeInfo
}

// ClassifyStaleWorktrees classifies worktrees for hygiene and pruning:
//   - Clean (!Dirty) worktrees that are already merged to main (MergedToMain) or
//     inactive longer than staleAfter are placed in SafeToPrune.
//   - Dirty worktrees that are inactive longer than staleAfter are placed in
//     NeedsAttention and are never marked SafeToPrune.
//   - Active unmerged (or active dirty) worktrees are omitted from both lists.
func ClassifyStaleWorktrees(items []WorktreeInfo, now time.Time, staleAfter time.Duration) StaleWorktreeReport {
	var report StaleWorktreeReport
	for _, item := range items {
		stale := now.Sub(item.LastActivity) > staleAfter
		if !item.Dirty {
			if item.MergedToMain || stale {
				report.SafeToPrune = append(report.SafeToPrune, item)
			}
			continue
		}
		if stale {
			report.NeedsAttention = append(report.NeedsAttention, item)
		}
	}
	return report
}
