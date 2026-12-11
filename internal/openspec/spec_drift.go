package openspec

import (
	"cmp"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const (
	// SpecDriftStatusClean indicates no orphan production code changes were found.
	SpecDriftStatusClean = "clean"
	// SpecDriftStatusOrphanChanges indicates production code was modified without companion spec updates.
	SpecDriftStatusOrphanChanges = "orphan_changes"
)

// ComponentSpecDrift summarizes spec-to-code drift for a C3 component with declared specs[].
type ComponentSpecDrift struct {
	ComponentID   string   `json:"component_id"`
	ExpectedSpecs []string `json:"expected_specs,omitempty"`
	ChangedSpecs  []string `json:"changed_specs,omitempty"`
	OrphanFiles   []string `json:"orphan_files,omitempty"`
}

// SpecDriftReport summarizes spec-to-code drift for a set of changed files.
type SpecDriftReport struct {
	Status            string               `json:"status"`
	OrphanCodeFiles   []string             `json:"orphan_code_files,omitempty"`
	ChangedSpecFiles  []string             `json:"changed_spec_files,omitempty"`
	ExistingSpecCount int                  `json:"existing_spec_count"`
	ComponentDrift    []ComponentSpecDrift `json:"component_drift,omitempty"`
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
	return DetectSpecDriftWithManifest(changedFiles, existingSpecs, nil)
}

// DetectSpecDriftWithManifest detects production code changes lacking companion spec updates.
// When manifest is provided and a changed production file maps to a C3 component declaring specs[],
// at least one of those mapped spec slugs must be updated in openspec/specs/<slug>/... or
// openspec/changes/<change>/specs/<slug>/spec.md. Components with empty specs[] and unmapped files
// preserve backward-compatible repository-wide fallback behavior.
func DetectSpecDriftWithManifest(changedFiles []string, existingSpecs []string, manifest *ArchitectureManifest) SpecDriftReport {
	existingSet := make(map[string]struct{}, len(existingSpecs))
	for _, spec := range existingSpecs {
		if norm := normalizeDriftPath(spec); norm != "" {
			existingSet[norm] = struct{}{}
		}
	}

	prodSet := make(map[string]struct{})
	specSet := make(map[string]struct{})
	changedSlugSet := make(map[string]struct{})
	for _, raw := range changedFiles {
		norm := normalizeDriftPath(raw)
		if norm == "" {
			continue
		}
		if isSpecPath(norm) {
			specSet[norm] = struct{}{}
			if slug := extractChangedSpecSlug(norm); slug != "" {
				changedSlugSet[slug] = struct{}{}
			}
			continue
		}
		if isProductionCodePath(norm) {
			prodSet[norm] = struct{}{}
		}
	}

	changedSpecs := sortedDriftKeys(specSet)
	changedSlugs := sortedDriftKeys(changedSlugSet)
	report := SpecDriftReport{
		Status:            SpecDriftStatusClean,
		ChangedSpecFiles:  changedSpecs,
		ExistingSpecCount: len(existingSet),
	}

	if len(prodSet) == 0 {
		return report
	}

	if manifest == nil || len(manifest.Components) == 0 {
		if len(changedSpecs) == 0 {
			report.Status = SpecDriftStatusOrphanChanges
			report.OrphanCodeFiles = sortedDriftKeys(prodSet)
		}
		return report
	}

	orphanSet := make(map[string]struct{})
	compOrphans := make(map[string][]string)
	compByID := make(map[string]C3Component, len(manifest.Components))
	for _, c := range manifest.Components {
		compByID[c.ID] = c
	}

	for prodFile := range prodSet {
		relPkg := path.Dir(prodFile)
		if relPkg == "" {
			relPkg = "."
		}
		comp, matched := findComponentForPkg(manifest, relPkg)
		if matched && len(comp.Specs) > 0 {
			covered := false
			for _, expectedSlug := range comp.Specs {
				if _, ok := changedSlugSet[strings.TrimSpace(expectedSlug)]; ok {
					covered = true
					break
				}
			}
			if !covered {
				orphanSet[prodFile] = struct{}{}
				compOrphans[comp.ID] = append(compOrphans[comp.ID], prodFile)
			}
			continue
		}
		// Обратная совместимость: компонент без specs[] или не сопоставлен с C3.
		if len(changedSpecs) == 0 {
			orphanSet[prodFile] = struct{}{}
		}
	}

	if len(orphanSet) > 0 {
		report.Status = SpecDriftStatusOrphanChanges
		report.OrphanCodeFiles = sortedDriftKeys(orphanSet)
	}
	if len(compOrphans) > 0 {
		report.ComponentDrift = make([]ComponentSpecDrift, 0, len(compOrphans))
		for compID, files := range compOrphans {
			slices.Sort(files)
			expected := slices.Clone(compByID[compID].Specs)
			slices.Sort(expected)
			report.ComponentDrift = append(report.ComponentDrift, ComponentSpecDrift{
				ComponentID:   compID,
				ExpectedSpecs: expected,
				ChangedSpecs:  slices.Clone(changedSlugs),
				OrphanFiles:   files,
			})
		}
		slices.SortFunc(report.ComponentDrift, func(a, b ComponentSpecDrift) int {
			return cmp.Compare(a.ComponentID, b.ComponentID)
		})
	}

	return report
}

func extractChangedSpecSlug(normPath string) string {
	if rest, ok := strings.CutPrefix(normPath, "openspec/specs/"); ok {
		if slug, _, found := strings.Cut(rest, "/"); found {
			return strings.TrimSpace(slug)
		}
		return ""
	}
	if rest, ok := strings.CutPrefix(normPath, "openspec/changes/"); ok {
		parts := strings.Split(rest, "/")
		// openspec/changes/<change>/specs/<slug>/spec.md
		if len(parts) >= 4 && parts[1] == "specs" {
			return strings.TrimSpace(parts[2])
		}
	}
	return ""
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
