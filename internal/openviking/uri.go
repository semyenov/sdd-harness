package openviking

import "strings"

const projectsURIPrefix = "viking://resources/projects/"

func normalizeURISegment(v, fallback string) string {
	s := strings.Trim(strings.TrimSpace(v), "/")
	if s == "" {
		return fallback
	}
	return strings.ToLower(s)
}

func normalizeRelURIPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	return strings.Trim(p, "/")
}

// ProjectPrefixURI returns the canonical project-scoped OpenViking URI prefix.
func ProjectPrefixURI(projectID string) string {
	return projectsURIPrefix + normalizeURISegment(projectID, "default") + "/"
}

// ProjectPlatformURI builds viking://resources/projects/<project_id>/platform/<path>.
func ProjectPlatformURI(projectID, relPath string) string {
	base := ProjectPrefixURI(projectID) + "platform"
	if p := normalizeRelURIPath(relPath); p != "" {
		return base + "/" + p
	}
	return base + "/"
}

// ProjectRepoSpecURI builds viking://resources/projects/<project_id>/repos/<repo_id>/specs/<slug>/<file>.
func ProjectRepoSpecURI(projectID, repoID, slug, file string) string {
	repo := strings.Trim(strings.TrimSpace(repoID), "/")
	if repo == "" {
		repo = "default"
	}
	s := normalizeURISegment(slug, "default")
	base := ProjectPrefixURI(projectID) + "repos/" + repo + "/specs/" + s
	if f := normalizeRelURIPath(file); f != "" {
		return base + "/" + f
	}
	return base + "/"
}

// ProjectRepoDocsURI builds viking://resources/projects/<project_id>/repos/<repo_id>/docs/<path>.
func ProjectRepoDocsURI(projectID, repoID, relPath string) string {
	repo := strings.Trim(strings.TrimSpace(repoID), "/")
	if repo == "" {
		repo = "default"
	}
	base := ProjectPrefixURI(projectID) + "repos/" + repo + "/docs"
	if p := normalizeRelURIPath(relPath); p != "" {
		return base + "/" + p
	}
	return base + "/"
}

// ProjectExternalURI builds viking://resources/projects/<project_id>/external/<source_kind>/<path>.
func ProjectExternalURI(projectID, sourceKind, relPath string) string {
	kind := normalizeURISegment(sourceKind, "external")
	base := ProjectPrefixURI(projectID) + "external/" + kind
	if p := normalizeRelURIPath(relPath); p != "" {
		return base + "/" + p
	}
	return base + "/"
}

// NormalizeProvenanceRepo keeps provenance["repo"] and provenance["repo_id"] consistent.
func NormalizeProvenanceRepo(prov map[string]string) string {
	if prov == nil {
		return ""
	}
	repoID := strings.TrimSpace(prov["repo_id"])
	repo := strings.TrimSpace(prov["repo"])
	resolved := repoID
	if resolved == "" {
		resolved = repo
	}
	if resolved != "" {
		prov["repo_id"] = resolved
		prov["repo"] = resolved
	}
	return resolved
}

// ExtractRepoFromPath extracts <org>/<repo> (or <repo>) from unified or legacy OpenViking URIs.
func ExtractRepoFromPath(uri string) string {
	s := strings.TrimSpace(uri)
	if s == "" {
		return ""
	}
	marker := "/repos/"
	idx := strings.Index(s, marker)
	if idx < 0 {
		if strings.HasPrefix(s, "repos/") {
			s = s[len("repos/"):]
		} else {
			return ""
		}
	} else {
		s = s[idx+len(marker):]
	}
	parts := strings.Split(strings.Trim(s, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	// Stop markers that indicate the end of the repo identifier.
	isStop := func(seg string) bool {
		switch strings.ToLower(seg) {
		case "specs", "docs", "proposals", "changes", "architecture", "platform", "external":
			return true
		default:
			return false
		}
	}
	if len(parts) >= 2 && !isStop(parts[1]) {
		return strings.ToLower(parts[0] + "/" + parts[1])
	}
	return strings.ToLower(parts[0])
}
