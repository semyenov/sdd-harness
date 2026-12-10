// Package gitsource синхронизирует разрешенную Markdown-документацию и спецификации OpenSpec
// из Git-репозиториев с использованием нативного git CLI.
package gitsource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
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

	treeOut, err := gitOut(ctx, cfg.LocalPath, "ls-tree", "-r", "--name-only", commitSHA)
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
	baselineSlugs := make(map[string]bool)
	for _, r := range rawRels {
		r = strings.TrimSpace(r)
		if slug := detectBaselineSpecSlug(r); slug != "" {
			baselineSlugs[slug] = true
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

		vikingURI := fmt.Sprintf("viking://resources/git/%s/%s", cfg.RepoName, rel)
		if specSlug != "" {
			vikingURI = fmt.Sprintf("viking://resources/specs/%s/%s", specSlug, path.Base(rel))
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
		tKey := fmt.Sprintf("git:%s:%s:%s", sourceID, matInput.ExternalKey, sha)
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
