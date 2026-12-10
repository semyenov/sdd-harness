package gitsource

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/security"
)

// DryRunIncludedFile описывает файл, который будет проиндексирован при синхронизации.
type DryRunIncludedFile struct {
	Path          string         `json:"path"`
	VikingURI     string         `json:"viking_uri"`
	SpecSlug      string         `json:"spec_slug,omitempty"`
	SizeBytes     int            `json:"size_bytes"`
	PIIRedactions map[string]int `json:"pii_redactions,omitempty"`
}

// DryRunBlockedFile описывает файл, заблокированный сканером секретов (без исходных значений).
type DryRunBlockedFile struct {
	Path     string                   `json:"path"`
	Findings []security.SecretFinding `json:"findings"`
}

// DryRunSummary агрегирует счетчики предпросмотра индексации.
type DryRunSummary struct {
	TotalMarkdown          int `json:"total_markdown"`
	IncludedCount          int `json:"included_count"`
	ExcludedAllowlistCount int `json:"excluded_allowlist_count"`
	ExcludedCtxIgnoreCount int `json:"excluded_ctxignore_count"`
	BlockedSecretCount     int `json:"blocked_secret_count"`
	PIIRedactedFilesCount  int `json:"pii_redacted_files_count"`
	PIIRedactionsTotal     int `json:"pii_redactions_total"`
}

// DryRunReport содержит полный read-only отчет предпросмотра Git-синхронизации.
type DryRunReport struct {
	RepoName            string               `json:"repo_name"`
	LocalPath           string               `json:"local_path"`
	Branch              string               `json:"branch"`
	CommitSHA           string               `json:"commit_sha"`
	Allowlist           []string             `json:"allowlist"`
	CtxIgnoreActive     bool                 `json:"ctxignore_active"`
	Included            []DryRunIncludedFile `json:"included"`
	ExcludedByAllowlist []string             `json:"excluded_by_allowlist"`
	ExcludedByCtxIgnore []string             `json:"excluded_by_ctxignore"`
	BlockedSecrets      []DryRunBlockedFile  `json:"blocked_secrets"`
	Summary             DryRunSummary        `json:"summary"`
}

// DryRun выполняет локальный read-only предпросмотр индексации Git-репозитория:
// применяет allowlist и .ctxignore, выполняет fail-closed сканирование секретов
// и подсчитывает маскирование PII по категориям без записи в Postgres, OpenViking или audit_events.
func DryRun(ctx context.Context, scanner *security.Scanner, cfg Config) (*DryRunReport, error) {
	if strings.TrimSpace(cfg.LocalPath) == "" {
		return nil, fmt.Errorf("git source local_path is required")
	}
	if scanner == nil {
		return nil, fmt.Errorf("secret scanner unavailable")
	}

	absPath, err := filepath.Abs(cfg.LocalPath)
	if err != nil {
		return nil, fmt.Errorf("resolve local_path: %w", err)
	}
	repoName := strings.TrimSpace(cfg.RepoName)
	if repoName == "" {
		repoName = filepath.Base(absPath)
	}
	ref := strings.TrimSpace(cfg.Branch)
	if ref == "" {
		ref = "HEAD"
	}

	commitSHA, err := gitOut(ctx, absPath, "rev-parse", ref)
	if err != nil {
		return nil, fmt.Errorf("resolve git ref %q: %w", ref, err)
	}
	commitSHA = strings.TrimSpace(commitSHA)

	treeOut, err := gitOut(ctx, absPath, "ls-tree", "-r", "--name-only", commitSHA)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}

	allowlist := cfg.Allowlist
	if len(allowlist) == 0 {
		allowlist = append([]string(nil), DefaultAllowlist...)
	}

	var ignorer *ctxIgnoreMatcher
	if rawIgnore, iErr := gitOut(ctx, absPath, "show", fmt.Sprintf("%s:.ctxignore", commitSHA)); iErr == nil {
		ignorer = parseCtxIgnore(rawIgnore)
	}

	rawRels := strings.Split(treeOut, "\n")
	baselineSlugs := make(map[string]bool)
	for _, r := range rawRels {
		r = strings.TrimSpace(r)
		if slug := detectBaselineSpecSlug(r); slug != "" {
			baselineSlugs[slug] = true
		}
	}

	report := &DryRunReport{
		RepoName:            repoName,
		LocalPath:           absPath,
		Branch:              ref,
		CommitSHA:           commitSHA,
		Allowlist:           append([]string(nil), allowlist...),
		CtxIgnoreActive:     ignorer != nil && len(ignorer.rules) > 0,
		Included:            []DryRunIncludedFile{},
		ExcludedByAllowlist: []string{},
		ExcludedByCtxIgnore: []string{},
		BlockedSecrets:      []DryRunBlockedFile{},
	}

	for _, rel := range rawRels {
		rel = strings.TrimSpace(rel)
		if rel == "" || !strings.HasSuffix(strings.ToLower(rel), ".md") {
			continue
		}
		report.Summary.TotalMarkdown++

		if !matchesAllowlist(rel, allowlist) {
			report.ExcludedByAllowlist = append(report.ExcludedByAllowlist, rel)
			report.Summary.ExcludedAllowlistCount++
			continue
		}
		if ignorer != nil && ignorer.Match(rel) {
			report.ExcludedByCtxIgnore = append(report.ExcludedByCtxIgnore, rel)
			report.Summary.ExcludedCtxIgnoreCount++
			continue
		}

		rawBody, err := gitOut(ctx, absPath, "show", fmt.Sprintf("%s:%s", commitSHA, rel))
		if err != nil {
			continue
		}

		if findings := scanner.DetectSecrets(rawBody); len(findings) > 0 {
			report.BlockedSecrets = append(report.BlockedSecrets, DryRunBlockedFile{
				Path:     rel,
				Findings: findings,
			})
			report.Summary.BlockedSecretCount++
			continue
		}

		sanitized, piiStats := security.RedactPIIWithStats(rawBody)
		specSlug := detectActiveSpecSlug(rel, baselineSlugs)
		vikingURI := fmt.Sprintf("viking://resources/git/%s/%s", repoName, rel)
		if specSlug != "" {
			vikingURI = fmt.Sprintf("viking://resources/specs/%s/%s", specSlug, path.Base(rel))
		}

		if len(piiStats) > 0 {
			report.Summary.PIIRedactedFilesCount++
			for _, cnt := range piiStats {
				report.Summary.PIIRedactionsTotal += cnt
			}
		}

		report.Included = append(report.Included, DryRunIncludedFile{
			Path:          rel,
			VikingURI:     vikingURI,
			SpecSlug:      specSlug,
			SizeBytes:     len(sanitized),
			PIIRedactions: piiStats,
		})
		report.Summary.IncludedCount++
	}

	sort.Strings(report.ExcludedByAllowlist)
	sort.Strings(report.ExcludedByCtxIgnore)
	return report, nil
}
