package api

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ADRC4Ref represents a parsed and resolved adrs.affects_c4 entry.
type ADRC4Ref struct {
	Raw      string
	Kind     string // repo | c2 | c3 | spec | unknown
	RepoID   string
	TargetID string
	Label    string
	URLPath  string
	Resolved bool
}

func isSafeADRRefValue(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 256 {
		return false
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "://") ||
		strings.HasPrefix(lower, "//") ||
		strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "vbscript:") ||
		strings.Contains(s, "..") ||
		strings.Contains(s, "\\") {
		return false
	}
	for _, r := range s {
		if r <= 0x1f || r == 0x7f {
			return false
		}
	}
	return true
}

func isSafeADRRefSegment(seg string) bool {
	s := strings.TrimSpace(seg)
	if s == "" || len(s) > 128 {
		return false
	}
	if strings.ContainsAny(s, "?#\\\t\r\n ") || strings.Contains(s, "..") {
		return false
	}
	for _, r := range s {
		if r <= 0x1f || r == 0x7f {
			return false
		}
	}
	return true
}

func isSafeADRRepoID(repoID string) bool {
	s := strings.TrimSpace(repoID)
	if s == "" || len(s) > 128 {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") || strings.Contains(s, "//") || strings.Contains(s, "..") {
		return false
	}
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if !isSafeADRRefSegment(p) {
			return false
		}
	}
	return true
}

// ResolveADRC4Ref parses canonical affects_c4 entries (repo:<repo_id>, c2:<repo_id>:<id>,
// c3:<repo_id>:<id>, spec:<repo_id>:<slug>) with deterministic backward-compatible bare ID
// resolution, returning a safe site-relative canonical URL when resolved.
func ResolveADRC4Ref(raw, defaultRepoID, projectID string, repos []store.RepositoryRecord, specs []store.SpecRecord) ADRC4Ref {
	trimmed := strings.TrimSpace(raw)
	base := ADRC4Ref{
		Raw:   trimmed,
		Kind:  "unknown",
		Label: trimmed,
	}
	if !isSafeADRRefValue(trimmed) {
		return base
	}

	prefix, rest, hasPrefix := strings.Cut(trimmed, ":")
	if hasPrefix {
		switch strings.ToLower(strings.TrimSpace(prefix)) {
		case "repo":
			repoID := strings.TrimSpace(rest)
			if !isSafeADRRepoID(repoID) {
				return base
			}
			return ADRC4Ref{
				Raw:      trimmed,
				Kind:     "repo",
				RepoID:   repoID,
				TargetID: repoID,
				Label:    trimmed,
				URLPath:  CanonicalRepoArchitectureURLForRepo(repoID, repos),
				Resolved: true,
			}

		case "c2":
			repoID, targetID := splitADRRepoAndTarget(rest, defaultRepoID)
			if !isSafeADRRepoID(repoID) || !isSafeADRRefSegment(targetID) || strings.Contains(targetID, "/") {
				return base
			}
			archBase := CanonicalRepoArchitectureURLForRepo(repoID, repos)
			return ADRC4Ref{
				Raw:      trimmed,
				Kind:     "c2",
				RepoID:   repoID,
				TargetID: targetID,
				Label:    trimmed,
				URLPath:  buildArchQueryURL(archBase, "", "c3", "", false, targetID) + "#c3-components",
				Resolved: true,
			}

		case "c3":
			repoID, targetID := splitADRRepoAndTarget(rest, defaultRepoID)
			if !isSafeADRRepoID(repoID) || !isSafeADRRefSegment(targetID) || strings.Contains(targetID, "/") {
				return base
			}
			archBase := CanonicalRepoArchitectureURLForRepo(repoID, repos)
			containerID := findComponentContainerID(repoID, targetID, repos)
			return ADRC4Ref{
				Raw:      trimmed,
				Kind:     "c3",
				RepoID:   repoID,
				TargetID: targetID,
				Label:    trimmed,
				URLPath:  buildArchQueryURL(archBase, "", "c3", "", false, containerID) + "#c3-components",
				Resolved: true,
			}

		case "spec":
			repoID, slug := splitADRRepoAndTargetAllowEmptyRepo(rest, defaultRepoID)
			if !isSafeADRRefSegment(slug) || strings.Contains(slug, "/") {
				return base
			}
			if repoID != "" && !isSafeADRRepoID(repoID) {
				return base
			}
			u := CanonicalSpecURL("", "", slug)
			if repoID != "" {
				u = CanonicalSpecURLForRepo(repoID, slug, repos)
			}
			return ADRC4Ref{
				Raw:      trimmed,
				Kind:     "spec",
				RepoID:   repoID,
				TargetID: slug,
				Label:    trimmed,
				URLPath:  u,
				Resolved: true,
			}
		}
	}

	// Backward compatibility: bare ID resolution.
	return resolveBareADRC4Ref(trimmed, defaultRepoID, projectID, repos, specs)
}

func splitADRRepoAndTarget(rest, defaultRepoID string) (string, string) {
	rest = strings.TrimSpace(rest)
	if idx := strings.LastIndex(rest, ":"); idx >= 0 {
		repoID := strings.TrimSpace(rest[:idx])
		target := strings.TrimSpace(rest[idx+1:])
		if repoID == "" {
			repoID = strings.TrimSpace(defaultRepoID)
		}
		return repoID, target
	}
	return strings.TrimSpace(defaultRepoID), rest
}

func splitADRRepoAndTargetAllowEmptyRepo(rest, defaultRepoID string) (string, string) {
	rest = strings.TrimSpace(rest)
	if idx := strings.LastIndex(rest, ":"); idx >= 0 {
		repoID := strings.TrimSpace(rest[:idx])
		target := strings.TrimSpace(rest[idx+1:])
		return repoID, target
	}
	return strings.TrimSpace(defaultRepoID), rest
}

func resolveBareADRC4Ref(bare, defaultRepoID, projectID string, repos []store.RepositoryRecord, specs []store.SpecRecord) ADRC4Ref {
	base := ADRC4Ref{Raw: bare, Kind: "unknown", Label: bare}
	wantProj := strings.ToLower(strings.TrimSpace(projectID))
	defRepo := strings.TrimSpace(defaultRepoID)

	// 1. Match registered repository by RepoID or RepoSlug.
	var matchedRepo *store.RepositoryRecord
	for i := range repos {
		r := repos[i]
		if wantProj != "" && strings.TrimSpace(r.ProjectID) != "" && !strings.EqualFold(r.ProjectID, wantProj) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(r.RepoID), bare) || (r.RepoSlug != "" && strings.EqualFold(r.RepoSlug, bare)) {
			cp := r
			matchedRepo = &cp
			break
		}
	}
	if matchedRepo != nil {
		return ADRC4Ref{
			Raw:      bare,
			Kind:     "repo",
			RepoID:   matchedRepo.RepoID,
			TargetID: matchedRepo.RepoID,
			Label:    bare,
			URLPath:  CanonicalRepoArchitectureURLForRepo(matchedRepo.RepoID, repos),
			Resolved: true,
		}
	}

	// Build candidate repositories for C2/C3 matching (ADR's own repo first, then same project).
	candidateRepos := orderedCandidateRepos(defRepo, wantProj, repos)

	// 2. Match C2 container ID.
	for _, r := range candidateRepos {
		m := parseArchManifestDTO(r.ArchitectureJSON)
		if m == nil {
			continue
		}
		for _, c := range m.Containers {
			if strings.EqualFold(strings.TrimSpace(c.ID), bare) {
				archBase := CanonicalRepoArchitectureURLForRepo(r.RepoID, repos)
				return ADRC4Ref{
					Raw:      bare,
					Kind:     "c2",
					RepoID:   r.RepoID,
					TargetID: c.ID,
					Label:    bare,
					URLPath:  buildArchQueryURL(archBase, "", "c3", "", false, c.ID) + "#c3-components",
					Resolved: true,
				}
			}
		}
	}

	// 3. Match C3 component ID.
	for _, r := range candidateRepos {
		m := parseArchManifestDTO(r.ArchitectureJSON)
		if m == nil {
			continue
		}
		for _, comp := range m.Components {
			if strings.EqualFold(strings.TrimSpace(comp.ID), bare) {
				archBase := CanonicalRepoArchitectureURLForRepo(r.RepoID, repos)
				return ADRC4Ref{
					Raw:      bare,
					Kind:     "c3",
					RepoID:   r.RepoID,
					TargetID: comp.ID,
					Label:    bare,
					URLPath:  buildArchQueryURL(archBase, "", "c3", "", false, strings.TrimSpace(comp.ContainerID)) + "#c3-components",
					Resolved: true,
				}
			}
		}
	}

	// 4. Match spec slug (preferring defaultRepoID, then unique match in project).
	var repoSpecMatch *store.SpecRecord
	var projectSpecMatches []store.SpecRecord
	for _, sp := range specs {
		if !strings.EqualFold(strings.TrimSpace(sp.Slug), bare) {
			continue
		}
		if defRepo != "" && strings.EqualFold(strings.TrimSpace(sp.RepoName), defRepo) {
			cp := sp
			repoSpecMatch = &cp
			break
		}
		if wantProj == "" || strings.TrimSpace(sp.ProjectID) == "" || strings.EqualFold(sp.ProjectID, wantProj) {
			projectSpecMatches = append(projectSpecMatches, sp)
		}
	}
	if repoSpecMatch != nil {
		return ADRC4Ref{
			Raw:      bare,
			Kind:     "spec",
			RepoID:   repoSpecMatch.RepoName,
			TargetID: repoSpecMatch.Slug,
			Label:    bare,
			URLPath:  CanonicalSpecURLForRepo(repoSpecMatch.RepoName, repoSpecMatch.Slug, repos),
			Resolved: true,
		}
	}
	if len(projectSpecMatches) == 1 {
		sp := projectSpecMatches[0]
		return ADRC4Ref{
			Raw:      bare,
			Kind:     "spec",
			RepoID:   sp.RepoName,
			TargetID: sp.Slug,
			Label:    bare,
			URLPath:  CanonicalSpecURLForRepo(sp.RepoName, sp.Slug, repos),
			Resolved: true,
		}
	}

	return base
}

func orderedCandidateRepos(defaultRepoID, wantProject string, repos []store.RepositoryRecord) []store.RepositoryRecord {
	var primary, others []store.RepositoryRecord
	for _, r := range repos {
		if defaultRepoID != "" && strings.EqualFold(strings.TrimSpace(r.RepoID), defaultRepoID) {
			primary = append(primary, r)
			continue
		}
		if wantProject == "" || strings.TrimSpace(r.ProjectID) == "" || strings.EqualFold(strings.TrimSpace(r.ProjectID), wantProject) {
			others = append(others, r)
		}
	}
	return append(primary, others...)
}

func findComponentContainerID(repoID, componentID string, repos []store.RepositoryRecord) string {
	for _, r := range repos {
		if !strings.EqualFold(strings.TrimSpace(r.RepoID), strings.TrimSpace(repoID)) {
			continue
		}
		m := parseArchManifestDTO(r.ArchitectureJSON)
		if m == nil {
			return ""
		}
		for _, comp := range m.Components {
			if strings.EqualFold(strings.TrimSpace(comp.ID), strings.TrimSpace(componentID)) {
				return strings.TrimSpace(comp.ContainerID)
			}
		}
	}
	return ""
}

// ResolveADRTicketURL resolves an ADR's ticket_key to a canonical task URL (/project/tasks/key or /tasks/{id}).
func ResolveADRTicketURL(ctx context.Context, repo store.Repository, projectID, ticketKey string) string {
	key := strings.TrimSpace(ticketKey)
	if repo == nil || key == "" || !isSafeADRRefValue(key) || strings.Contains(key, "/") {
		return ""
	}
	proj := strings.TrimSpace(projectID)
	var task *contracts.Task
	if proj != "" {
		if t, err := repo.GetTaskByProjectTicket(ctx, proj, key); err == nil && t != nil {
			task = t
		}
	}
	if task == nil {
		if list, err := repo.ListTasks(ctx, store.TaskFilter{Query: key, Limit: 25}); err == nil {
			for i := range list {
				if !strings.EqualFold(strings.TrimSpace(list[i].TicketKey), key) {
					continue
				}
				if proj != "" && strings.EqualFold(strings.TrimSpace(list[i].ProjectKey), proj) {
					cp := list[i]
					task = &cp
					break
				}
				if task == nil {
					cp := list[i]
					task = &cp
				}
			}
		}
	}
	if task == nil {
		return ""
	}
	if canonical, ok := resolveCanonicalTaskURL(ctx, repo, task); ok && strings.HasPrefix(canonical, "/") {
		return canonical
	}
	if strings.TrimSpace(task.ProjectKey) != "" && isValidCanonicalSegment(task.ProjectKey) && !isReservedRootSegment(task.ProjectKey) && strings.TrimSpace(task.TicketKey) != "" {
		return CanonicalProjectTaskURL(task.ProjectKey, task.TicketKey)
	}
	return "/tasks/" + url.PathEscape(task.ID)
}

// Cross-entity ADR matching helpers used by /tasks/{id}, /specs/{slug}, and /architecture.

func adrMatchesSpec(adr contracts.ADR, repoID, slug string, containerIDs, componentIDs map[string]bool) bool {
	wantSlug := strings.TrimSpace(slug)
	wantRepo := strings.TrimSpace(repoID)
	for _, raw := range adr.AffectsC4 {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		prefix, rest, hasPrefix := strings.Cut(ref, ":")
		if hasPrefix {
			switch strings.ToLower(strings.TrimSpace(prefix)) {
			case "spec":
				rRepo, rSlug := splitADRRepoAndTargetAllowEmptyRepo(rest, adr.RepoName)
				if strings.EqualFold(rSlug, wantSlug) && (wantRepo == "" || rRepo == "" || strings.EqualFold(rRepo, wantRepo)) {
					return true
				}
			case "c2":
				rRepo, rTarget := splitADRRepoAndTarget(rest, adr.RepoName)
				if containerIDs[strings.ToLower(rTarget)] && (wantRepo == "" || rRepo == "" || strings.EqualFold(rRepo, wantRepo)) {
					return true
				}
			case "c3":
				rRepo, rTarget := splitADRRepoAndTarget(rest, adr.RepoName)
				if componentIDs[strings.ToLower(rTarget)] && (wantRepo == "" || rRepo == "" || strings.EqualFold(rRepo, wantRepo)) {
					return true
				}
			}
			continue
		}
		if strings.EqualFold(ref, wantSlug) && (wantRepo == "" || adr.RepoName == "" || strings.EqualFold(adr.RepoName, wantRepo)) {
			return true
		}
		if containerIDs[strings.ToLower(ref)] || componentIDs[strings.ToLower(ref)] {
			if wantRepo == "" || adr.RepoName == "" || strings.EqualFold(adr.RepoName, wantRepo) {
				return true
			}
		}
	}
	return false
}

func adrMatchesRepo(adr contracts.ADR, repoID string) bool {
	wantRepo := strings.TrimSpace(repoID)
	if wantRepo == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(adr.RepoName), wantRepo) {
		return true
	}
	wantShort := repoShortName(wantRepo)
	wantOwner, _, hasOwner := strings.Cut(strings.ToLower(wantRepo), "/")
	sameProjectForBare := adr.ProjectID == "" || !hasOwner || strings.EqualFold(strings.TrimSpace(adr.ProjectID), wantOwner)
	for _, raw := range adr.AffectsC4 {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		prefix, rest, hasPrefix := strings.Cut(ref, ":")
		if hasPrefix {
			switch strings.ToLower(strings.TrimSpace(prefix)) {
			case "repo":
				if strings.EqualFold(strings.TrimSpace(rest), wantRepo) || (sameProjectForBare && wantShort != "" && strings.EqualFold(strings.TrimSpace(rest), wantShort)) {
					return true
				}
			case "c2", "c3", "spec":
				rRepo, _ := splitADRRepoAndTargetAllowEmptyRepo(rest, adr.RepoName)
				if strings.EqualFold(rRepo, wantRepo) {
					return true
				}
			}
		} else if strings.EqualFold(ref, wantRepo) || (sameProjectForBare && wantShort != "" && strings.EqualFold(ref, wantShort)) {
			return true
		}
	}
	return false
}

func adrMatchesC3Component(adr contracts.ADR, repoID, compID string) bool {
	wantComp := strings.TrimSpace(compID)
	wantRepo := strings.TrimSpace(repoID)
	if wantComp == "" {
		return false
	}
	for _, raw := range adr.AffectsC4 {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		prefix, rest, hasPrefix := strings.Cut(ref, ":")
		if hasPrefix {
			if strings.EqualFold(strings.TrimSpace(prefix), "c3") {
				rRepo, rTarget := splitADRRepoAndTarget(rest, adr.RepoName)
				if strings.EqualFold(rTarget, wantComp) && (wantRepo == "" || rRepo == "" || strings.EqualFold(rRepo, wantRepo)) {
					return true
				}
			}
			continue
		}
		if strings.EqualFold(ref, wantComp) && (wantRepo == "" || adr.RepoName == "" || strings.EqualFold(adr.RepoName, wantRepo)) {
			return true
		}
	}
	return false
}

func adrMatchesTask(adr contracts.ADR, task *contracts.Task, repoIDs map[string]bool) bool {
	if task == nil {
		return false
	}
	if strings.TrimSpace(task.TicketKey) != "" && strings.EqualFold(strings.TrimSpace(adr.TicketKey), strings.TrimSpace(task.TicketKey)) {
		return true
	}
	if strings.TrimSpace(task.SpecSlug) != "" {
		if adrMatchesSpec(adr, "", task.SpecSlug, nil, nil) {
			return true
		}
	}
	for repoID := range repoIDs {
		if adrMatchesRepo(adr, repoID) {
			return true
		}
	}
	return false
}

func sortADRsDeterministic(items []contracts.ADR) {
	sort.Slice(items, func(i, j int) bool {
		ai := contracts.IsActiveADRStatus(items[i].Status)
		aj := contracts.IsActiveADRStatus(items[j].Status)
		if ai != aj {
			return ai
		}
		ni, nj := 0, 0
		if items[i].ADRNumber != nil {
			ni = *items[i].ADRNumber
		}
		if items[j].ADRNumber != nil {
			nj = *items[j].ADRNumber
		}
		if ni != nj {
			return ni < nj
		}
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].ID < items[j].ID
	})
}
