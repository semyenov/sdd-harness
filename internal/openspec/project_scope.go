package openspec

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	RepoRoleService      = "service"
	RepoRoleArchitecture = "architecture"
	RepoRoleAnalytics    = "analytics"

	TrustLevelCanonical        = "canonical"
	TrustLevelTaskEvidence     = "task_evidence"
	TrustLevelExternalEvidence = "external_evidence"
)

var ticketKeySegmentRe = regexp.MustCompile(`^[A-Z][A-Z0-9]+-[0-9]+$`)

// ResolveProjectID resolves canonical project_id with strict precedence:
// 1. openspec/config.yaml (project_id)
// 2. openspec/architecture.yaml (project_id)
// 3. lower(split_part(repo_id, '/', 1)) when repo_id has a non-empty leading segment before '/'
// 4. "default"
func ResolveProjectID(cfg *Config, arch *ArchitectureManifest, repoID string) string {
	if cfg != nil {
		if id := strings.ToLower(strings.TrimSpace(cfg.ProjectID)); id != "" {
			return id
		}
	}
	if arch != nil {
		if id := strings.ToLower(strings.TrimSpace(arch.ProjectID)); id != "" {
			return id
		}
	}
	trimmedRepo := strings.TrimSpace(repoID)
	if idx := strings.Index(trimmedRepo, "/"); idx > 0 {
		if ns := strings.ToLower(strings.TrimSpace(trimmedRepo[:idx])); ns != "" {
			return ns
		}
	}
	return "default"
}

// NormalizeRepoRole normalizes repo_role, defaulting empty values to "service".
func NormalizeRepoRole(role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "" {
		return RepoRoleService
	}
	return r
}

// ValidateRepoRole validates that role is empty or one of service | architecture | analytics.
func ValidateRepoRole(role string) error {
	r := NormalizeRepoRole(role)
	switch r {
	case RepoRoleService, RepoRoleArchitecture, RepoRoleAnalytics:
		return nil
	default:
		return fmt.Errorf("invalid repo_role %q: expected service, architecture, or analytics", role)
	}
}

// IsArchivedOrIgnoredPath reports whether relPath matches any archive_paths or ignore_paths glob.
func IsArchivedOrIgnoredPath(relPath string, cfg *Config) bool {
	if cfg == nil {
		return false
	}
	cleaned := normalizeSlashPath(relPath)
	if cleaned == "" {
		return false
	}
	for _, pattern := range cfg.ArchivePaths {
		if matchGlobPath(pattern, cleaned) {
			return true
		}
	}
	for _, pattern := range cfg.IgnorePaths {
		if matchGlobPath(pattern, cleaned) {
			return true
		}
	}
	return false
}

// ClassifyAnalyticsPath classifies a relative path inside a repository according to its role
// and archive/ignore rules.
func ClassifyAnalyticsPath(relPath string, cfg *Config) (ticketKey string, trustLevel string, excluded bool) {
	if IsArchivedOrIgnoredPath(relPath, cfg) {
		return "", "", true
	}
	cleaned := normalizeSlashPath(relPath)
	role := RepoRoleService
	if cfg != nil {
		role = NormalizeRepoRole(cfg.RepoRole)
	}
	if role != RepoRoleAnalytics {
		return "", TrustLevelCanonical, false
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) > 0 {
		first := parts[0]
		if strings.EqualFold(first, "Inbox") {
			return "", TrustLevelExternalEvidence, false
		}
		if ticketKeySegmentRe.MatchString(first) {
			return first, TrustLevelTaskEvidence, false
		}
	}
	return "", TrustLevelCanonical, false
}

func normalizeSlashPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	return p
}

func matchGlobPath(pattern, target string) bool {
	pat := normalizeSlashPath(pattern)
	if pat == "" {
		return false
	}
	if dirPat, isDir := strings.CutSuffix(pat, "/"); isDir {
		if dirPat == "" {
			return false
		}
		return matchGlob(dirPat, target) || matchGlob(dirPat+"/**", target)
	}
	if matchGlob(pat, target) {
		return true
	}
	if !strings.ContainsAny(pat, "*?[") {
		return strings.HasPrefix(target, pat+"/")
	}
	return false
}
