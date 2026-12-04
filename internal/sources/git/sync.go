// Package gitsource синхронизирует разрешенную Markdown-документацию и спецификации OpenSpec
// из Git-репозиториев с использованием нативного git CLI.
package gitsource

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// Config описывает зарегистрированный источник Git-репозитория.
type Config struct {
	RepoName  string   `json:"repo_name"`
	LocalPath string   `json:"local_path"`
	Branch    string   `json:"branch"`
	Allowlist []string `json:"allowlist"` // например ["AGENTS.md", "docs/", "openspec/"]
}

// SyncSummary сообщает о файлах, обработанных за один запуск синхронизации Git.
type SyncSummary struct {
	CommitSHA          string
	SyncedFiles        int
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
	scanner *harness.Scanner,
	sourceID string,
	cfg Config,
) (*SyncSummary, error) {
	if cfg.LocalPath == "" {
		return nil, fmt.Errorf("git source local_path is required")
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
		allowlist = []string{"AGENTS.md", "README.md", "docs/", "openspec/", "specs/"}
	}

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
	for _, rel := range rawRels {
		rel = strings.TrimSpace(rel)
		if rel == "" || !strings.HasSuffix(strings.ToLower(rel), ".md") {
			continue
		}
		if !matchesAllowlist(rel, allowlist) {
			continue
		}

		rawBody, err := gitOut(ctx, cfg.LocalPath, "show", fmt.Sprintf("%s:%s", commitSHA, rel))
		if err != nil {
			continue
		}

		if scanner == nil {
			summary.BlockedSecret++
			_ = repo.RecordSourceSyncResult(ctx, sourceID, "secret scanner unavailable")
			return summary, fmt.Errorf("secret scanner unavailable")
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
		toc := harness.ExtractMarkdownTOC(sanitized)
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

		if relRepo, ok := repo.(store.ReliabilityRepository); ok {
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
			res, err := relRepo.CommitSourceVersion(ctx, ingestIn)
			if err != nil {
				if err == store.ErrOwnershipConflict {
					summary.OwnershipConflicts++
					continue
				}
				_ = repo.RecordSourceSyncResult(ctx, sourceID, "source version commit failed")
				return nil, err
			}
			summary.SyncedFiles++
			if res.Spec != nil && !res.Deduplicated {
				summary.UpdatedSpecs++
			}
			syncedEntries = append(syncedEntries, openviking.DirectoryEntry{
				URI:           vikingURI,
				Title:         title,
				Zone:          string(contracts.ZoneConfirmed),
				SourceVersion: commitSHA,
			})
			if ov != nil && res.Intent != nil && (res.Intent.Status == store.PublicationPending || res.Intent.Status == store.PublicationDegraded) {
				if err := ov.PutResource(ctx, vikingURI, title, sanitized, prov); err != nil {
					_ = relRepo.MarkPublicationIntentResult(ctx, res.Intent.ID, store.PublicationDegraded, "remote publication failed (outcome unknown)")
					_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
					return nil, fmt.Errorf("publish to openviking: %w", err)
				}
				_ = relRepo.MarkPublicationIntentResult(ctx, res.Intent.ID, store.PublicationConfirmed, "")
			}
			continue
		}

		mat, changed, err := repo.UpsertMaterial(ctx, matInput)
		if err != nil {
			_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
			return nil, err
		}
		summary.SyncedFiles++
		syncedEntries = append(syncedEntries, openviking.DirectoryEntry{
			URI:           vikingURI,
			Title:         title,
			Zone:          string(contracts.ZoneConfirmed),
			SourceVersion: commitSHA,
		})

		if changed && ov != nil {
			if err := ov.PutResource(ctx, vikingURI, title, sanitized, prov); err != nil {
				_ = repo.RecordSourceSyncResult(ctx, sourceID, err.Error())
				return nil, fmt.Errorf("publish to openviking: %w", err)
			}
		}

		if specSlug != "" && strings.HasSuffix(rel, "/spec.md") {
			sp, specChanged, err := repo.UpsertSpec(ctx, specSlug, title, mat.ID, mat.BlobSHA256)
			if err != nil {
				return nil, err
			}
			if specChanged {
				summary.UpdatedSpecs++
				_, _ = repo.AppendEvent(ctx, contracts.Event{
					Kind:     contracts.EventSpecUpdated,
					EntityID: sp.ID,
					SpecID:   sp.ID,
					Revision: sp.Revision,
					Summary:  fmt.Sprintf("Spec %q updated at commit %s", sp.Slug, commitSHA[:min(12, len(commitSHA))]),
					Payload: map[string]any{
						"slug":           sp.Slug,
						"current_sha256": sp.CurrentSHA256,
						"commit_sha":     commitSHA,
						"viking_uri":     vikingURI,
					},
				})
			}
		} else if changed {
			_, _ = repo.AppendEvent(ctx, contracts.Event{
				Kind:     contracts.EventContextUpdated,
				EntityID: mat.ID,
				Revision: mat.Revision,
				Summary:  fmt.Sprintf("Git doc %s/%s updated (%s)", cfg.RepoName, rel, commitSHA[:min(12, len(commitSHA))]),
				Payload: map[string]any{
					"viking_uri": vikingURI,
					"commit_sha": commitSHA,
				},
			})
		}
	}

	if ov != nil && len(syncedEntries) > 0 {
		_ = openviking.PublishDirectoryOverviews(ctx, ov, syncedEntries)
	}
	_ = repo.RecordSourceSyncResult(ctx, sourceID, "")
	return summary, nil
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
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return fallback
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
