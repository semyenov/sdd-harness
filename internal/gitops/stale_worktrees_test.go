package gitops

import (
	"reflect"
	"testing"
	"time"
)

func TestClassifyStaleWorktrees(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	staleAfter := 48 * time.Hour

	cleanMergedRecent := WorktreeInfo{
		Path:         "/repo/.worktrees/merged-recent",
		Branch:       "feat/merged-recent",
		LastActivity: now.Add(-2 * time.Hour),
		Dirty:        false,
		MergedToMain: true,
	}
	cleanStaleUnmerged := WorktreeInfo{
		Path:         "/repo/.worktrees/clean-stale",
		Branch:       "feat/clean-stale",
		LastActivity: now.Add(-72 * time.Hour),
		Dirty:        false,
		MergedToMain: false,
	}
	cleanActiveBoundary := WorktreeInfo{
		Path:         "/repo/.worktrees/clean-boundary",
		Branch:       "feat/clean-boundary",
		LastActivity: now.Add(-staleAfter),
		Dirty:        false,
		MergedToMain: false,
	}
	dirtyStale := WorktreeInfo{
		Path:         "/repo/.worktrees/dirty-stale",
		Branch:       "feat/dirty-stale",
		LastActivity: now.Add(-49 * time.Hour),
		Dirty:        true,
		MergedToMain: false,
	}
	dirtyMergedStale := WorktreeInfo{
		Path:         "/repo/.worktrees/dirty-merged-stale",
		Branch:       "feat/dirty-merged-stale",
		LastActivity: now.Add(-96 * time.Hour),
		Dirty:        true,
		MergedToMain: true,
	}
	dirtyActive := WorktreeInfo{
		Path:         "/repo/.worktrees/dirty-active",
		Branch:       "feat/dirty-active",
		LastActivity: now.Add(-1 * time.Hour),
		Dirty:        true,
		MergedToMain: false,
	}
	dirtyMergedActive := WorktreeInfo{
		Path:         "/repo/.worktrees/dirty-merged-active",
		Branch:       "feat/dirty-merged-active",
		LastActivity: now.Add(-1 * time.Hour),
		Dirty:        true,
		MergedToMain: true,
	}

	t.Run("clean merged recent is safe to prune", func(t *testing.T) {
		got := ClassifyStaleWorktrees([]WorktreeInfo{cleanMergedRecent}, now, staleAfter)
		if !reflect.DeepEqual(got.SafeToPrune, []WorktreeInfo{cleanMergedRecent}) {
			t.Fatalf("SafeToPrune = %+v, want [%+v]", got.SafeToPrune, cleanMergedRecent)
		}
		if len(got.NeedsAttention) != 0 {
			t.Fatalf("NeedsAttention = %+v, want empty", got.NeedsAttention)
		}
	})

	t.Run("clean stale unmerged is safe to prune", func(t *testing.T) {
		got := ClassifyStaleWorktrees([]WorktreeInfo{cleanStaleUnmerged}, now, staleAfter)
		if !reflect.DeepEqual(got.SafeToPrune, []WorktreeInfo{cleanStaleUnmerged}) {
			t.Fatalf("SafeToPrune = %+v, want [%+v]", got.SafeToPrune, cleanStaleUnmerged)
		}
		if len(got.NeedsAttention) != 0 {
			t.Fatalf("NeedsAttention = %+v, want empty", got.NeedsAttention)
		}
	})

	t.Run("active clean unmerged at exact boundary is untouched", func(t *testing.T) {
		got := ClassifyStaleWorktrees([]WorktreeInfo{cleanActiveBoundary}, now, staleAfter)
		if len(got.SafeToPrune) != 0 || len(got.NeedsAttention) != 0 {
			t.Fatalf("got = %+v, want both lists empty", got)
		}
	})

	t.Run("dirty stale requires attention and never safe to prune", func(t *testing.T) {
		got := ClassifyStaleWorktrees([]WorktreeInfo{dirtyStale, dirtyMergedStale}, now, staleAfter)
		if len(got.SafeToPrune) != 0 {
			t.Fatalf("SafeToPrune = %+v, want empty", got.SafeToPrune)
		}
		want := []WorktreeInfo{dirtyStale, dirtyMergedStale}
		if !reflect.DeepEqual(got.NeedsAttention, want) {
			t.Fatalf("NeedsAttention = %+v, want %+v", got.NeedsAttention, want)
		}
	})

	t.Run("active dirty worktrees are untouched", func(t *testing.T) {
		got := ClassifyStaleWorktrees([]WorktreeInfo{dirtyActive, dirtyMergedActive}, now, staleAfter)
		if len(got.SafeToPrune) != 0 || len(got.NeedsAttention) != 0 {
			t.Fatalf("got = %+v, want both lists empty", got)
		}
	})

	t.Run("mixed input preserves order and partitions cleanly", func(t *testing.T) {
		items := []WorktreeInfo{
			cleanActiveBoundary,
			dirtyStale,
			cleanMergedRecent,
			dirtyActive,
			cleanStaleUnmerged,
			dirtyMergedStale,
			dirtyMergedActive,
		}
		got := ClassifyStaleWorktrees(items, now, staleAfter)
		wantPrune := []WorktreeInfo{cleanMergedRecent, cleanStaleUnmerged}
		wantAttention := []WorktreeInfo{dirtyStale, dirtyMergedStale}
		if !reflect.DeepEqual(got.SafeToPrune, wantPrune) {
			t.Fatalf("SafeToPrune = %+v, want %+v", got.SafeToPrune, wantPrune)
		}
		if !reflect.DeepEqual(got.NeedsAttention, wantAttention) {
			t.Fatalf("NeedsAttention = %+v, want %+v", got.NeedsAttention, wantAttention)
		}
	})

	t.Run("empty input returns empty report", func(t *testing.T) {
		got := ClassifyStaleWorktrees(nil, now, staleAfter)
		if len(got.SafeToPrune) != 0 || len(got.NeedsAttention) != 0 {
			t.Fatalf("got = %+v, want empty report", got)
		}
	})
}
