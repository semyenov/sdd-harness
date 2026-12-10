package openspec

import (
	"path/filepath"
	"sort"
	"strings"
)

const (
	// SpecDriftStatusClean indicates no orphan production code changes were found.
	SpecDriftStatusClean = "clean"
	// SpecDriftStatusOrphanChanges indicates production code was modified without companion spec updates.
	SpecDriftStatusOrphanChanges = "orphan_changes"
)

// SpecDriftReport summarizes spec-to-code drift for a set of changed files.
type SpecDriftReport struct {
	Status            string   `json:"status"`
	OrphanCodeFiles   []string `json:"orphan_code_files,omitempty"`
	ChangedSpecFiles  []string `json:"changed_spec_files,omitempty"`
	ExistingSpecCount int      `json:"existing_spec_count"`
}

// ChurnReport summarizes short-term file rework across a window of commits.
type ChurnReport struct {
	TotalEdits     int      `json:"total_edits"`
	UniqueFiles    int      `json:"unique_files"`
	ReworkRatio    float64  `json:"rework_ratio"`
	HighChurnFiles []string `json:"high_churn_files,omitempty"`
}

// DetectSpecDrift detects production code changes in cmd/ or internal/ (excluding *_test.go)
// that lack companion edits in openspec/specs/ or openspec/changes/.
func DetectSpecDrift(changedFiles []string, existingSpecs []string) SpecDriftReport {
	existingSet := make(map[string]struct{}, len(existingSpecs))
	for _, spec := range existingSpecs {
		if norm := normalizeDriftPath(spec); norm != "" {
			existingSet[norm] = struct{}{}
		}
	}

	prodSet := make(map[string]struct{})
	specSet := make(map[string]struct{})
	for _, raw := range changedFiles {
		norm := normalizeDriftPath(raw)
		if norm == "" {
			continue
		}
		if isSpecPath(norm) {
			specSet[norm] = struct{}{}
			continue
		}
		if isProductionCodePath(norm) {
			prodSet[norm] = struct{}{}
		}
	}

	changedSpecs := sortedDriftKeys(specSet)
	report := SpecDriftReport{
		Status:            SpecDriftStatusClean,
		ChangedSpecFiles:  changedSpecs,
		ExistingSpecCount: len(existingSet),
	}

	if len(prodSet) > 0 && len(changedSpecs) == 0 {
		report.Status = SpecDriftStatusOrphanChanges
		report.OrphanCodeFiles = sortedDriftKeys(prodSet)
	}

	return report
}

// ComputeShortTermChurn aggregates file edits across a window of commits and computes
// rework telemetry (fraction of unique files touched at least twice).
func ComputeShortTermChurn(commitFiles [][]string) ChurnReport {
	counts := make(map[string]int)
	totalEdits := 0

	for _, files := range commitFiles {
		seenInCommit := make(map[string]struct{}, len(files))
		for _, raw := range files {
			norm := normalizeDriftPath(raw)
			if norm == "" {
				continue
			}
			if _, dup := seenInCommit[norm]; dup {
				continue
			}
			seenInCommit[norm] = struct{}{}
			counts[norm]++
			totalEdits++
		}
	}

	uniqueFiles := len(counts)
	if uniqueFiles == 0 {
		return ChurnReport{}
	}

	var highChurn []string
	for path, count := range counts {
		if count >= 2 {
			highChurn = append(highChurn, path)
		}
	}
	sort.Strings(highChurn)

	return ChurnReport{
		TotalEdits:     totalEdits,
		UniqueFiles:    uniqueFiles,
		ReworkRatio:    float64(len(highChurn)) / float64(uniqueFiles),
		HighChurnFiles: highChurn,
	}
}

func normalizeDriftPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	slashed := filepath.ToSlash(trimmed)
	for strings.HasPrefix(slashed, "./") {
		slashed = strings.TrimPrefix(slashed, "./")
	}
	return slashed
}

func isSpecPath(p string) bool {
	return strings.HasPrefix(p, "openspec/specs/") || strings.HasPrefix(p, "openspec/changes/")
}

func isProductionCodePath(p string) bool {
	if strings.HasSuffix(p, "_test.go") {
		return false
	}
	return strings.HasPrefix(p, "cmd/") || strings.HasPrefix(p, "internal/")
}

func sortedDriftKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
