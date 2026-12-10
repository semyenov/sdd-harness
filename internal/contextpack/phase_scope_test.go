package contextpack

import (
	"math"
	"testing"
	"time"
)

func TestClassifyFreshness(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		updatedAt time.Time
		want      string
	}{
		{
			name:      "2 days ago is fresh",
			updatedAt: now.Add(-2 * 24 * time.Hour),
			want:      FreshnessFresh,
		},
		{
			name:      "exactly 7 days ago is fresh",
			updatedAt: now.Add(-7 * 24 * time.Hour),
			want:      FreshnessFresh,
		},
		{
			name:      "14 days ago is aging",
			updatedAt: now.Add(-14 * 24 * time.Hour),
			want:      FreshnessAging,
		},
		{
			name:      "exactly 30 days ago is aging",
			updatedAt: now.Add(-30 * 24 * time.Hour),
			want:      FreshnessAging,
		},
		{
			name:      "45 days ago is stale",
			updatedAt: now.Add(-45 * 24 * time.Hour),
			want:      FreshnessStale,
		},
		{
			name:      "zero timestamp is stale",
			updatedAt: time.Time{},
			want:      FreshnessStale,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifyFreshness(tc.updatedAt, now)
			if got != tc.want {
				t.Fatalf("ClassifyFreshness(%v, %v) = %q, want %q", tc.updatedAt, now, got, tc.want)
			}
		})
	}
}

func TestScoreForPhaseAndScope(t *testing.T) {
	const eps = 1e-9

	tests := []struct {
		name       string
		item       PackCandidate
		phase      string
		pathScopes []string
		want       float64
	}{
		{
			name:  "spec phase boosts spec",
			item:  PackCandidate{Kind: "spec", BaseScore: 0.5},
			phase: "spec",
			want:  0.8,
		},
		{
			name:  "spec phase boosts decision",
			item:  PackCandidate{Kind: "decision", BaseScore: 0.5},
			phase: "spec",
			want:  0.8,
		},
		{
			name:  "spec phase does not boost doc",
			item:  PackCandidate{Kind: "doc", BaseScore: 0.5},
			phase: "spec",
			want:  0.5,
		},
		{
			name:       "implement phase boosts matching path scope and ast_symbol",
			item:       PackCandidate{Kind: "ast_symbol", Path: "internal/api/handler.go", BaseScore: 0.5},
			phase:      "implement",
			pathScopes: []string{"internal/api/"},
			want:       1.1,
		},
		{
			name:       "implement phase does not match sibling prefix",
			item:       PackCandidate{Kind: "doc", Path: "internal/api_v2/handler.go", BaseScore: 0.5},
			phase:      "implement",
			pathScopes: []string{"internal/api/"},
			want:       0.5,
		},
		{
			name:  "review phase boosts spec",
			item:  PackCandidate{Kind: "spec", BaseScore: 0.4},
			phase: "review",
			want:  0.7,
		},
		{
			name:  "review phase boosts test",
			item:  PackCandidate{Kind: "test", BaseScore: 0.4},
			phase: "review",
			want:  0.6,
		},
		{
			name:       "empty phase preserves BaseScore",
			item:       PackCandidate{Kind: "spec", Path: "internal/api/handler.go", BaseScore: 0.65},
			phase:      "",
			pathScopes: nil,
			want:       0.65,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ScoreForPhaseAndScope(tc.item, tc.phase, tc.pathScopes)
			if math.Abs(got-tc.want) > eps {
				t.Fatalf("ScoreForPhaseAndScope() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFilterAndRankCandidates_ImplementPathScope(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	items := []PackCandidate{
		{
			URI:       "viking://resources/other/doc.md",
			Title:     "Other package doc",
			Kind:      "doc",
			Path:      "internal/other/doc.md",
			BaseScore: 0.7,
			UpdatedAt: now.Add(-45 * 24 * time.Hour),
		},
		{
			URI:       "viking://resources/api/handler.go",
			Title:     "API handler",
			Kind:      "ast_symbol",
			Path:      "internal/api/handler.go",
			BaseScore: 0.5,
			UpdatedAt: now.Add(-2 * 24 * time.Hour),
		},
		{
			URI:       "viking://resources/api/router.go",
			Title:     "API router",
			Kind:      "doc",
			Path:      "internal/api/router.go",
			BaseScore: 0.5,
			UpdatedAt: now.Add(-14 * 24 * time.Hour),
		},
	}

	ranked := FilterAndRankCandidates(items, "implement", []string{"internal/api/"}, now)
	if len(ranked) != 3 {
		t.Fatalf("len(ranked) = %d, want 3", len(ranked))
	}

	if ranked[0].URI != "viking://resources/api/handler.go" || ranked[0].Freshness != FreshnessFresh {
		t.Fatalf("ranked[0] = (%s, %s), want (viking://resources/api/handler.go, fresh)", ranked[0].URI, ranked[0].Freshness)
	}
	if ranked[1].URI != "viking://resources/api/router.go" || ranked[1].Freshness != FreshnessAging {
		t.Fatalf("ranked[1] = (%s, %s), want (viking://resources/api/router.go, aging)", ranked[1].URI, ranked[1].Freshness)
	}
	if ranked[2].URI != "viking://resources/other/doc.md" || ranked[2].Freshness != FreshnessStale {
		t.Fatalf("ranked[2] = (%s, %s), want (viking://resources/other/doc.md, stale)", ranked[2].URI, ranked[2].Freshness)
	}
}

func TestFilterAndRankCandidates_DeterministicTieBreak(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	items := []PackCandidate{
		{URI: "viking://b", Kind: "doc", BaseScore: 0.5, UpdatedAt: now},
		{URI: "viking://a", Kind: "doc", BaseScore: 0.5, UpdatedAt: now},
		{URI: "viking://c", Kind: "doc", BaseScore: 0.5, UpdatedAt: now},
	}

	ranked := FilterAndRankCandidates(items, "", nil, now)
	wantURIs := []string{"viking://a", "viking://b", "viking://c"}
	for i, want := range wantURIs {
		if ranked[i].URI != want {
			t.Fatalf("ranked[%d].URI = %q, want %q", i, ranked[i].URI, want)
		}
	}
}
