package openspec

import (
	"path/filepath"
	"sort"
	"strings"
)

// ReconcileCandidate represents an in_review task slug that appears to have already been
// archived or merged into main.
type ReconcileCandidate struct {
	Slug   string `json:"slug"`
	Source string `json:"source"` // "archive" or "git_log"
	Match  string `json:"match"`
}

// ReconcileMergedInReviewTasks deterministically identifies in_review task slugs that
// already appear in openspec/changes/archive/ (exact or YYYY-MM-DD-<slug> naming) or
// in merged commit subjects on main.
func ReconcileMergedInReviewTasks(inReviewSlugs []string, archivedSlugs []string, mergedCommitSubjects []string) []ReconcileCandidate {
	if len(inReviewSlugs) == 0 {
		return nil
	}

	// Build normalized archive lookup: stripped slug -> original archived entry.
	archiveBySlug := make(map[string]string, len(archivedSlugs))
	for _, raw := range archivedSlugs {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		base := filepath.Base(entry)
		lowerBase := strings.ToLower(base)
		archiveBySlug[lowerBase] = entry
		if stripped := stripArchiveDatePrefix(lowerBase); stripped != "" {
			if _, exists := archiveBySlug[stripped]; !exists {
				archiveBySlug[stripped] = entry
			}
		}
	}

	// Clean commit subjects once.
	type subjectEntry struct {
		orig  string
		lower string
	}
	subjects := make([]subjectEntry, 0, len(mergedCommitSubjects))
	for _, s := range mergedCommitSubjects {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		subjects = append(subjects, subjectEntry{
			orig:  trimmed,
			lower: strings.ToLower(trimmed),
		})
	}

	seen := make(map[string]struct{}, len(inReviewSlugs))
	var out []ReconcileCandidate

	for _, rawSlug := range inReviewSlugs {
		slug := strings.TrimSpace(rawSlug)
		if slug == "" {
			continue
		}
		lowerSlug := strings.ToLower(slug)
		if _, dup := seen[lowerSlug]; dup {
			continue
		}
		seen[lowerSlug] = struct{}{}

		if match, ok := archiveBySlug[lowerSlug]; ok {
			out = append(out, ReconcileCandidate{
				Slug:   slug,
				Source: "archive",
				Match:  match,
			})
			continue
		}

		for _, subj := range subjects {
			if strings.Contains(subj.lower, lowerSlug) {
				out = append(out, ReconcileCandidate{
					Slug:   slug,
					Source: "git_log",
					Match:  subj.orig,
				})
				break
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Slug < out[j].Slug
	})
	return out
}

// stripArchiveDatePrefix strips a leading "YYYY-MM-DD-" prefix if present.
func stripArchiveDatePrefix(name string) string {
	if len(name) <= 11 {
		return ""
	}
	if name[4] != '-' || name[7] != '-' || name[10] != '-' {
		return ""
	}
	for _, idx := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if name[idx] < '0' || name[idx] > '9' {
			return ""
		}
	}
	return name[11:]
}
