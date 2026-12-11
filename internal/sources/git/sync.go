// Package gitsource синхронизирует разрешенную Markdown-документацию и спецификации OpenSpec
// из Git-репозиториев с использованием нативного git CLI.
package gitsource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/adrparser"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// DefaultAllowlist задает стандартный список разрешенных путей для индексации Git-источников.
var DefaultAllowlist = []string{"AGENTS.md", "README.md", "docs/", "openspec/", "specs/"}

// Config описывает зарегистрированный источник Git-репозитория.
type Config struct {
	ProjectID string   `json:"project_id,omitempty"`
	RepoName  string   `json:"repo_name"`
	LocalPath string   `json:"local_path"`
	Branch    string   `json:"branch"`
	Allowlist []string `json:"allowlist"` // например ["AGENTS.md", "docs/", "openspec/"]
}

// SyncSummary сообщает о файлах, обработанных за один запуск синхронизации Git.
type SyncSummary struct {
	CommitSHA          string
	SyncedFiles        int
	SyncedADRs         int
	UpdatedSpecs       int
	BlockedSecret      int
	OwnershipConflicts int
	RevokedMaterials   int
	SupersededSpecs    int
	ClosedActionPages  int
}

type specSuperseder interface {
	SupersedeSpecForRepo(ctx context.Context, repoName, slug string) (*store.SpecRecord, bool, error)
}

// Sync читает файлы из allowlist на точном commit_sha целевой ветки,
// выполняет fail-closed сканирование секретов и маскирование PII, сохраняет версии в Postgres,
// публикует в OpenViking viking://resources/{git,specs}/ и отправляет события дрейфа.
func Sync(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	sourceID string,
	cfg Config,
) (*SyncSummary, error) {
	if cfg.LocalPath == "" {
		return nil, errors.New("git source local_path is required")
	}
	cfg.LocalPath = resolveGitSourceLocalPath(cfg.LocalPath)
	ref := cfg.Branch
	if ref == "" {
		ref = "HEAD"
	}
	commitSHA, err := gitOut(ctx, cfg.LocalPath, "rev-parse", ref)
	if err != nil {
		_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
		return nil, fmt.Errorf("resolve git ref %q: %w", ref, err)
	}
	commitSHA = strings.TrimSpace(commitSHA)

	treeOut, err := gitOut(ctx, cfg.LocalPath, "-c", "core.quotepath=false", "ls-tree", "-r", "--name-only", commitSHA)
	if err != nil {
		_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}

	allowlist := cfg.Allowlist
	if len(allowlist) == 0 {
		allowlist = append([]string(nil), DefaultAllowlist...)
	}

	ignorer := loadCtxIgnoreFromCommit(ctx, cfg.LocalPath, commitSHA)
	specRepoName := resolveRepoIDFromCommit(ctx, cfg.LocalPath, commitSHA)

	rawRels := strings.Split(treeOut, "\n")
	presentPaths := make(map[string]bool, len(rawRels))
	baselineSlugs := make(map[string]bool)
	for _, r := range rawRels {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !matchesAllowlist(r, allowlist) {
			continue
		}
		if ignorer != nil && ignorer.Match(r, false) {
			continue
		}
		presentPaths[r] = true
		if slug := detectBaselineSpecSlug(r); slug != "" {
			baselineSlugs[slug] = true
		}
	}
	activeSpecSlugs := make(map[string]bool)
	for r := range presentPaths {
		if slug := detectActiveSpecSlug(r, baselineSlugs); slug != "" {
			activeSpecSlugs[slug] = true
		}
	}

	var sourceActiveMaterials []store.MaterialRecord
	activeByExternalKey := make(map[string]store.MaterialRecord)
	keyPrefix := fmt.Sprintf("git:%s:", cfg.RepoName)
	if allActive, listErr := repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed}); listErr == nil {
		for _, m := range allActive {
			if m.SourceID != sourceID {
				continue
			}
			if !strings.HasPrefix(m.ExternalKey, keyPrefix) {
				continue
			}
			sourceActiveMaterials = append(sourceActiveMaterials, m)
			activeByExternalKey[m.ExternalKey] = m
		}
	}

	summary := &SyncSummary{CommitSHA: commitSHA}
	var syncedEntries []openviking.DirectoryEntry
	type pendingPub struct {
		intentID string
		res      openviking.BatchResource
	}
	var pendingPubs []pendingPub
	for _, rel := range rawRels {
		rel = strings.TrimSpace(rel)
		if rel == "" || !strings.HasSuffix(strings.ToLower(rel), ".md") {
			continue
		}
		if !matchesAllowlist(rel, allowlist) {
			continue
		}
		if ignorer != nil && ignorer.Match(rel, false) {
			continue
		}

		rawBody, err := gitOut(ctx, cfg.LocalPath, "show", fmt.Sprintf("%s:%s", commitSHA, rel))
		if err != nil {
			continue
		}

		if scanner == nil {
			summary.BlockedSecret++
			_ = repo.RecordSourceSyncResult(ctx, sourceID, "secret scanner unavailable")
			return summary, errors.New("secret scanner unavailable")
		}
		sanitized, findings := scanner.SanitizeForIngestion(rawBody)
		if len(findings) > 0 {
			summary.BlockedSecret++
			_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    "system:git-sync",
				AgentKind:  "sync",
				SessionID:  sourceID,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "source.ingest",
				Decision:   "deny",
				Reason:     fmt.Sprintf("secret blocked (%s)", findings[0].RuleID),
				FilePath:   rel,
			}})
			continue
		}

		title := extractFirstHeading(sanitized, path.Base(rel))
		toc := security.ExtractMarkdownTOC(sanitized)
		specSlug := detectActiveSpecSlug(rel, baselineSlugs)

		vikingURI := fmt.Sprintf("viking://resources/git/%s/%s", cfg.RepoName, escapeVikingRelPath(rel))
		if specSlug != "" {
			vikingURI = fmt.Sprintf("viking://resources/specs/%s/%s", specSlug, escapeVikingRelPath(path.Base(rel)))
		}
		prov := map[string]any{
			"kind":       "git",
			"repo":       cfg.RepoName,
			"branch":     ref,
			"path":       rel,
			"commit_sha": commitSHA,
		}

		matInput := store.UpsertMaterialInput{
			SourceID:      sourceID,
			ExternalKey:   fmt.Sprintf("git:%s:%s", cfg.RepoName, rel),
			Zone:          contracts.ZoneConfirmed,
			VikingURI:     vikingURI,
			Title:         title,
			BodyText:      sanitized,
			Provenance:    prov,
			SourceVersion: commitSHA,
			TOC:           toc,
		}

		sha := store.HashBytes([]byte(sanitized))
		tKey := fmt.Sprintf("git:%s:%s:%s:%s", sourceID, matInput.ExternalKey, sha, commitSHA)
		if existing, isActive := activeByExternalKey[matInput.ExternalKey]; isActive && existing.BlobSHA256 == sha && existing.SourceVersion != "" {
			tKey = fmt.Sprintf("git:%s:%s:%s:%s", sourceID, matInput.ExternalKey, sha, existing.SourceVersion)
		}
		ingestIn := store.AtomicIngestInput{
			TransitionKey: tKey,
			Material:      matInput,
			EventKind:     contracts.EventContextUpdated,
			EventSummary:  fmt.Sprintf("Git doc %s/%s updated (%s)", cfg.RepoName, rel, commitSHA[:min(12, len(commitSHA))]),
			EventPayload: map[string]any{
				"viking_uri": vikingURI,
				"commit_sha": commitSHA,
			},
		}
		if specSlug != "" && strings.HasSuffix(rel, "/spec.md") {
			ingestIn.SpecRepoName = specRepoName
			ingestIn.SpecSlug = specSlug
			ingestIn.SpecTitle = title
			ingestIn.EventKind = contracts.EventSpecUpdated
			ingestIn.EventSummary = fmt.Sprintf("Spec %q updated at commit %s", specSlug, commitSHA[:min(12, len(commitSHA))])
			ingestIn.EventPayload = map[string]any{
				"slug":           specSlug,
				"current_sha256": sha,
				"commit_sha":     commitSHA,
				"viking_uri":     vikingURI,
			}
		}
		res, err := repo.CommitSourceVersion(ctx, ingestIn)
		if err != nil {
			if errors.Is(err, store.ErrOwnershipConflict) {
				summary.OwnershipConflicts++
				continue
			}
			_ = repo.RecordSourceSyncResult(ctx, sourceID, "source version commit failed")
			return nil, err
		}
		summary.SyncedFiles++
		if isADRPath(rel) {
			if adrStore, ok := repo.(store.ADRStore); ok {
				parsed := adrparser.ParseBytes(rel, []byte(sanitized), adrparser.Config{})
				projectID := strings.TrimSpace(cfg.ProjectID)
				if projectID == "" {
					projectID = "default"
				}
				adrRepoName := specRepoName
				if adrRepoName == "" {
					adrRepoName = cfg.RepoName
				}
				var sourceMatID string
				if res.Material != nil {
					sourceMatID = res.Material.ID
				}
				if _, _, adrErr := adrStore.UpsertADR(ctx, contracts.ADRUpsertInput{
					ProjectID:        projectID,
					Scope:            parsed.Scope,
					RepoName:         adrRepoName,
					SourcePath:       parsed.SourcePath,
					ADRNumber:        parsed.ADRNumber,
					TicketKey:        parsed.TicketKey,
					Title:            parsed.Title,
					Status:           parsed.Status,
					BodyMD:           parsed.BodyMD,
					AffectsC4:        parsed.AffectsC4,
					EvidenceRefs:     parsed.EvidenceRefs,
					DiagramRefs:      parsed.DiagramRefs,
					ParseWarnings:    parsed.ParseWarnings,
					SourceMaterialID: sourceMatID,
					CurrentSHA256:    parsed.SHA256,
				}); adrErr == nil {
					summary.SyncedADRs++
				}
			}
		}
		if res.Spec != nil && !res.Deduplicated {
			summary.UpdatedSpecs++
			if existingPages, lErr := repo.ListActionPages(ctx, store.ActionPageFilter{
				Kind:     store.ActionPageKindSpecApprove,
				TargetID: res.Spec.Slug,
				Status:   store.ActionPageStatusOpen,
				Limit:    20,
			}); lErr == nil {
				closeReason := fmt.Sprintf("Заменено новой ревизией спецификации (rev %d)", res.Spec.Revision)
				for _, ep := range existingPages {
					if !actionPageMatchesRepo(ep, specRepoName, cfg.RepoName) {
						continue
					}
					if ep.TargetRevision != res.Spec.Revision || ep.TargetSHA256 != res.Spec.CurrentSHA256 {
						_, _, _ = repo.CloseActionPage(ctx, ep.ID, "system", closeReason)
					}
				}
			}
		}
		syncedEntries = append(syncedEntries, openviking.DirectoryEntry{
			URI:           vikingURI,
			Title:         title,
			Zone:          string(contracts.ZoneConfirmed),
			SourceVersion: commitSHA,
		})
		if ov != nil && res.Intent != nil && (res.Intent.Status == store.PublicationPending || res.Intent.Status == store.PublicationDegraded) {
			pendingPubs = append(pendingPubs, pendingPub{
				intentID: res.Intent.ID,
				res: openviking.BatchResource{
					URI:      vikingURI,
					Title:    title,
					Markdown: sanitized,
					Meta:     prov,
				},
			})
		}
	}

	if ov != nil && len(pendingPubs) > 0 {
		if batchPub, ok := ov.(openviking.BatchPublisher); ok {
			items := make([]openviking.BatchResource, 0, len(pendingPubs))
			for _, p := range pendingPubs {
				items = append(items, p.res)
			}
			if err := batchPub.BatchPutResources(ctx, "viking://resources", items); err != nil {
				for _, p := range pendingPubs {
					_ = repo.MarkPublicationIntentResult(ctx, p.intentID, store.PublicationDegraded, "remote publication failed (outcome unknown)")
				}
				_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
				return nil, fmt.Errorf("publish to openviking: %w", err)
			}
			for _, p := range pendingPubs {
				_ = repo.MarkPublicationIntentResult(ctx, p.intentID, store.PublicationConfirmed, "")
			}
		} else {
			for _, p := range pendingPubs {
				if err := ov.PutResource(ctx, p.res.URI, p.res.Title, p.res.Markdown, p.res.Meta); err != nil {
					_ = repo.MarkPublicationIntentResult(ctx, p.intentID, store.PublicationDegraded, "remote publication failed (outcome unknown)")
					_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
					return nil, fmt.Errorf("publish to openviking: %w", err)
				}
				_ = repo.MarkPublicationIntentResult(ctx, p.intentID, store.PublicationConfirmed, "")
			}
		}
	}

	reconcileDeletedGitMaterials(ctx, repo, cfg.RepoName, specRepoName, sourceActiveMaterials, presentPaths, activeSpecSlugs, summary)

	if ov != nil && len(syncedEntries) > 0 {
		_ = openviking.PublishDirectoryOverviews(ctx, ov, syncedEntries)
		if waiter, ok := ov.(openviking.SyncWaiter); ok {
			waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = waiter.WaitProcessed(waitCtx)
			cancel()
		}
	}
	_ = repo.RecordSourceSyncResult(ctx, sourceID, "")
	return summary, nil
}

func isADRPath(rel string) bool {
	norm := strings.ToLower(strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/"))
	if !strings.HasSuffix(norm, ".md") {
		return false
	}
	parts := strings.Split(norm, "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "adr" {
			return true
		}
	}
	return false
}

func matchesAllowlist(rel string, allowlist []string) bool {
	for _, entry := range allowlist {
		entry = strings.TrimSpace(entry)
		if entry == "*" || entry == "." || entry == "./" {
			return true
		}
		entry = strings.TrimPrefix(entry, "./")
		if entry == "" {
			continue
		}
		if strings.HasSuffix(entry, "/") {
			if strings.HasPrefix(rel, entry) {
				return true
			}
		} else if rel == entry {
			return true
		}
	}
	return false
}

// detectBaselineSpecSlug возвращает "<capability>" для канонического openspec/specs/<capability>/spec.md.
func detectBaselineSpecSlug(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) == 4 && parts[0] == "openspec" && parts[1] == "specs" && parts[3] == "spec.md" {
		return parts[2]
	}
	return ""
}

// detectActiveSpecSlug возвращает "<capability>" для канонического openspec/specs/<capability>/spec.md
// или активного (неархивного) openspec/changes/<change>/specs/<capability>/spec.md, если базовая спецификация отсутствует.
func detectActiveSpecSlug(rel string, baselineSlugs map[string]bool) string {
	if strings.HasPrefix(rel, "openspec/changes/archive/") {
		return ""
	}
	if slug := detectBaselineSpecSlug(rel); slug != "" {
		return slug
	}
	parts := strings.Split(rel, "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "specs" && parts[i+2] == "spec.md" {
			slug := parts[i+1]
			if baselineSlugs[slug] {
				return ""
			}
			return slug
		}
	}
	return ""
}

func extractFirstHeading(md, fallback string) string {
	for line := range strings.SplitSeq(md, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(after)
		}
	}
	return fallback
}

func resolveRepoIDFromCommit(ctx context.Context, localPath, commitSHA string) string {
	raw, err := gitOut(ctx, localPath, "show", commitSHA+":openspec/architecture.yaml")
	if err != nil {
		return ""
	}
	m, err := openspec.ParseArchitecture([]byte(raw))
	if err != nil || m == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(m.RepoID))
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %v: %w (%s)", args, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func reconcileDeletedGitMaterials(
	ctx context.Context,
	repo store.Repository,
	cfgRepoName string,
	specRepoName string,
	sourceActiveMaterials []store.MaterialRecord,
	presentPaths map[string]bool,
	activeSpecSlugs map[string]bool,
	summary *SyncSummary,
) {
	if len(sourceActiveMaterials) == 0 {
		return
	}
	effectiveRepo := strings.TrimSpace(specRepoName)
	if effectiveRepo == "" {
		effectiveRepo = strings.TrimSpace(cfgRepoName)
	}
	reconciledSlugs := make(map[string]bool)
	for _, m := range sourceActiveMaterials {
		rel := materialRelativePath(m, cfgRepoName)
		if rel == "" || presentPaths[rel] {
			continue
		}
		if err := repo.RevokeMaterial(ctx, m.ID); err != nil {
			continue
		}
		summary.RevokedMaterials++

		specSlug := detectRemovedSpecSlug(rel)
		if specSlug == "" || activeSpecSlugs[specSlug] || reconciledSlugs[specSlug] {
			continue
		}
		reconciledSlugs[specSlug] = true

		if superseder, ok := repo.(specSuperseder); ok {
			if _, changed, err := superseder.SupersedeSpecForRepo(ctx, effectiveRepo, specSlug); err == nil && changed {
				summary.SupersededSpecs++
			}
		}

		if existingPages, lErr := repo.ListActionPages(ctx, store.ActionPageFilter{
			Kind:     store.ActionPageKindSpecApprove,
			TargetID: specSlug,
			Status:   store.ActionPageStatusOpen,
			Limit:    20,
		}); lErr == nil {
			const closeReason = "Файл спецификации удалён из Git"
			for _, ep := range existingPages {
				if !actionPageMatchesRepo(ep, specRepoName, cfgRepoName) {
					continue
				}
				if _, closed, cErr := repo.CloseActionPage(ctx, ep.ID, "system", closeReason); cErr == nil && closed {
					summary.ClosedActionPages++
				}
			}
		}
	}
}

func materialRelativePath(m store.MaterialRecord, cfgRepoName string) string {
	if m.Provenance != nil {
		if p, ok := m.Provenance["path"].(string); ok && strings.TrimSpace(p) != "" {
			return strings.TrimSpace(p)
		}
	}
	prefix := fmt.Sprintf("git:%s:", cfgRepoName)
	if after, ok := strings.CutPrefix(m.ExternalKey, prefix); ok {
		return strings.TrimSpace(after)
	}
	return ""
}

func detectRemovedSpecSlug(rel string) string {
	if strings.HasPrefix(rel, "openspec/changes/archive/") {
		return ""
	}
	if slug := detectBaselineSpecSlug(rel); slug != "" {
		return slug
	}
	parts := strings.Split(rel, "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "specs" && parts[i+2] == "spec.md" {
			return parts[i+1]
		}
	}
	return ""
}

func actionPageMatchesRepo(ep store.ActionPage, specRepoName, cfgRepoName string) bool {
	pageRepo := strings.ToLower(strings.TrimSpace(ep.RepoName))
	if pageRepo == "" {
		return true
	}
	if s := strings.ToLower(strings.TrimSpace(specRepoName)); s != "" && pageRepo == s {
		return true
	}
	if c := strings.ToLower(strings.TrimSpace(cfgRepoName)); c != "" && pageRepo == c {
		return true
	}
	return false
}

const defaultContainerReposDir = "/var/lib/sdd/repos"

func resolveGitSourceLocalPath(localPath string) string {
	trimmed := strings.TrimSpace(localPath)
	if trimmed == "" {
		return trimmed
	}
	if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
		return trimmed
	}
	base := filepath.Base(filepath.Clean(trimmed))
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return trimmed
	}
	reposDir := strings.TrimSpace(os.Getenv("SDD_REPOS_DIR"))
	if reposDir == "" {
		reposDir = defaultContainerReposDir
	}
	candidate := filepath.Join(reposDir, base)
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return trimmed
}

func escapeVikingRelPath(rel string) string {
	cleaned := strings.TrimPrefix(path.Clean(strings.ReplaceAll(rel, "\\", "/")), "/")
	if cleaned == "" || cleaned == "." {
		return ""
	}
	parts := strings.Split(cleaned, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}
