package openspec

import "testing"

func TestReconcileMergedInReviewTasks(t *testing.T) {
	inReview := []string{
		"my-feature",
		"auth-fix",
		"still-open",
		"exact-archive",
		"my-feature", // duplicate
	}
	archived := []string{
		"2026-12-10-my-feature",
		"exact-archive",
	}
	commits := []string{
		"feat(auth): implement auth-fix and add tests",
		"chore: unrelated commit",
	}

	got := ReconcileMergedInReviewTasks(inReview, archived, commits)
	if len(got) != 3 {
		t.Fatalf("expected 3 reconcile candidates, got %d: %+v", len(got), got)
	}

	// Sorted alphabetically by Slug: auth-fix, exact-archive, my-feature.
	if got[0].Slug != "auth-fix" || got[0].Source != "git_log" {
		t.Fatalf("unexpected candidate[0]: %+v", got[0])
	}
	if got[1].Slug != "exact-archive" || got[1].Source != "archive" || got[1].Match != "exact-archive" {
		t.Fatalf("unexpected candidate[1]: %+v", got[1])
	}
	if got[2].Slug != "my-feature" || got[2].Source != "archive" || got[2].Match != "2026-12-10-my-feature" {
		t.Fatalf("unexpected candidate[2]: %+v", got[2])
	}
}

func TestReconcileMergedInReviewTasks_Empty(t *testing.T) {
	if got := ReconcileMergedInReviewTasks(nil, []string{"2026-12-10-a"}, []string{"a"}); len(got) != 0 {
		t.Fatalf("expected empty result for nil inReviewSlugs, got %+v", got)
	}
}
