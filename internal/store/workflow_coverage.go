package store

import (
	"maps"
	"slices"
)

// Submission is immutable within its task. Its ID is the creating operation's revision.
type Submission struct {
	ID           string           `json:"id"`
	AssignmentID string           `json:"assignment_id"`
	Actor        string           `json:"actor"`
	Version      string           `json:"version"`
	Criterion    string           `json:"criterion"`
	Coverage     map[string]int64 `json:"coverage"`
	Result       string           `json:"result"`
	Check        string           `json:"check"`
}

func (w Workflow) coverage(keys []string) map[string]int64 {
	coverage := make(map[string]int64, len(keys))
	for _, k := range keys {
		coverage[k] = w.RequirementRevisions[k]
	}
	return coverage
}

func (w *Workflow) approveRequirements(version string) error {
	next := w.Versions[version]
	prior := w.Versions[w.Approved]
	for _, k := range next.Editorial {
		if _, ok := prior.Requirements[k]; !ok {
			return ErrWorkflowInput
		}
	}
	revisions := maps.Clone(w.RequirementRevisions)
	if revisions == nil {
		revisions = map[string]int64{}
	}
	for k, text := range next.Requirements {
		old, exists := prior.Requirements[k]
		if revisions[k] == 0 || !exists || (old != text && !slices.Contains(next.Editorial, k)) {
			revisions[k]++
		}
	}
	w.RequirementRevisions = revisions
	for id, a := range w.Assignments {
		if a.Status == "withdrawn" {
			continue
		}
		reasons := map[string]string{}
		removed := 0
		for _, k := range a.Requirements {
			switch {
			case next.Requirements[k] == "":
				removed++
				reasons[k] = "removed"
			case a.Coverage[k] == 0:
				reasons[k] = "unknown_coverage"
			case a.Coverage[k] != revisions[k]:
				reasons[k] = "changed"
			}
		}
		if len(reasons) > 0 {
			a.Status = "revisit"
			if removed > 0 && removed == len(a.Requirements) {
				a.Status = "withdrawn"
			}
			a.Revisit = reasons
			w.Assignments[id] = a
		}
	}
	return nil
}

func (a *Assignment) markUnknownCoverage() {
	a.Status = "revisit"
	a.Revisit = map[string]string{}
	for _, k := range a.Requirements {
		a.Revisit[k] = "unknown_coverage"
	}
}

// Older records retain their evidence. They need a new baseline before a fresh acceptance.
func (w *Workflow) readLegacyCoverage() {
	if w.Approved != "" && w.RequirementRevisions == nil {
		w.RequirementRevisions = map[string]int64{}
		for k := range w.Versions[w.Approved].Requirements {
			w.RequirementRevisions[k] = 1
		}
	}
	for id, a := range w.Assignments {
		if len(a.Coverage) > 0 || a.Status == "withdrawn" {
			continue
		}
		a.markUnknownCoverage()
		w.Assignments[id] = a
		w.Ready = false
	}
}
