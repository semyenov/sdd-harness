package contextpack

import (
	"sort"
	"strings"
	"time"
)

const (
	// FreshnessFresh marks recently updated context items (<= 7 days).
	FreshnessFresh = "fresh"
	// FreshnessAging marks moderately old context items (> 7 days and <= 30 days).
	FreshnessAging = "aging"
	// FreshnessStale marks outdated context items (> 30 days or missing timestamp).
	FreshnessStale = "stale"
)

// PackCandidate represents a candidate context item before phase-adaptive ranking.
type PackCandidate struct {
	URI       string
	Title     string
	Kind      string // spec | decision | ast_symbol | test | doc
	Path      string
	BaseScore float64
	UpdatedAt time.Time
}

// RankedCandidate pairs a PackCandidate with its phase-adjusted score and freshness marker.
type RankedCandidate struct {
	PackCandidate
	FinalScore float64
	Freshness  string
}

// ClassifyFreshness classifies an item's freshness relative to now:
// fresh (<= 7d), aging (<= 30d), or stale (> 30d or zero updatedAt).
func ClassifyFreshness(updatedAt, now time.Time) string {
	if updatedAt.IsZero() {
		return FreshnessStale
	}
	age := now.Sub(updatedAt)
	if age <= 7*24*time.Hour {
		return FreshnessFresh
	}
	if age <= 30*24*time.Hour {
		return FreshnessAging
	}
	return FreshnessStale
}

// ScoreForPhaseAndScope computes the phase-adaptive, path-scoped score for a candidate.
// When phase is empty, BaseScore is returned unchanged for backward compatibility.
func ScoreForPhaseAndScope(item PackCandidate, phase string, pathScopes []string) float64 {
	score := item.BaseScore
	kind := strings.ToLower(strings.TrimSpace(item.Kind))

	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "spec":
		if kind == "spec" || kind == "decision" {
			score += 0.3
		}
	case "implement":
		if matchesAnyPathScope(item.Path, pathScopes) {
			score += 0.4
		}
		if kind == "ast_symbol" {
			score += 0.2
		}
	case "review":
		if kind == "spec" {
			score += 0.3
		}
		if kind == "test" {
			score += 0.2
		}
	}

	return score
}

// FilterAndRankCandidates scores candidates for the given phase and pathScopes,
// annotates each with its freshness marker, and sorts deterministically by
// FinalScore DESC, then URI ASC.
func FilterAndRankCandidates(items []PackCandidate, phase string, pathScopes []string, now time.Time) []RankedCandidate {
	ranked := make([]RankedCandidate, 0, len(items))
	for _, item := range items {
		ranked = append(ranked, RankedCandidate{
			PackCandidate: item,
			FinalScore:    ScoreForPhaseAndScope(item, phase, pathScopes),
			Freshness:     ClassifyFreshness(item.UpdatedAt, now),
		})
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].FinalScore != ranked[j].FinalScore {
			return ranked[i].FinalScore > ranked[j].FinalScore
		}
		return ranked[i].URI < ranked[j].URI
	})

	return ranked
}

func matchesAnyPathScope(itemPath string, pathScopes []string) bool {
	normPath := normalizeScopePath(itemPath)
	if normPath == "" || len(pathScopes) == 0 {
		return false
	}
	for _, scope := range pathScopes {
		normScope := normalizeScopePath(scope)
		if normScope == "" {
			continue
		}
		if normPath == normScope || strings.HasPrefix(normPath, normScope+"/") {
			return true
		}
	}
	return false
}

func normalizeScopePath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	p = strings.TrimPrefix(p, "/")
	p = strings.TrimRight(p, "/")
	return p
}
