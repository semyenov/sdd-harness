package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ReconcileSummary сообщает итог прохода повторной публикации и согласования.
type ReconcileSummary struct {
	Attempted int
	Confirmed int
	Skipped   int
	Deleted   int
	Degraded  int
	Blocked   int
}

// ReconcileOptions управляет режимом согласования авторитетных проекций.
type ReconcileOptions struct {
	// FullSweep принудительно перепубликует все URI, включая уже подтвержденные и неизмененные.
	FullSweep bool
}

// ReconcilePendingPublications повторно пытается опубликовать все ожидающие или деградировавшие намерения публикации
// независимо от обнаружения изменений в источнике. Перед каждой удаленной записью выполняет fail-closed сканирование секретов
// и фиксирует только очищенные ошибки.
func ReconcilePendingPublications(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	limit int,
) (*ReconcileSummary, error) {
	intents, err := repo.ListPendingPublicationIntents(ctx, limit)
	if err != nil {
		return nil, errors.New("list pending publication intents failed")
	}

	summary := &ReconcileSummary{}
	var errs []error
	for _, intent := range intents {
		summary.Attempted++
		mat, err := repo.GetMaterial(ctx, intent.MaterialID)
		if err != nil {
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "authoritative material unavailable")
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: material lookup failed", intent.ID))
			continue
		}

		if intent.Status == store.PublicationPendingDelete || mat.Exposure == contracts.ExposureRevoked {
			if deleter, ok := ov.(openviking.Deleter); ok {
				if err := deleter.Rm(ctx, intent.VikingURI, false); err != nil {
					sanitizedErr := sanitizePublicationError(err)
					_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, sanitizedErr)
					summary.Degraded++
					errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, sanitizedErr))
					continue
				}
				if err := repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDeleted, ""); err != nil {
					errs = append(errs, fmt.Errorf("intent %s: mark deleted failed", intent.ID))
					continue
				}
				summary.Deleted++
				continue
			}
			if intent.Status == store.PublicationPendingDelete && ov == nil {
				_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "openviking deleter unavailable")
				summary.Degraded++
				errs = append(errs, fmt.Errorf("intent %s: openviking deleter unavailable", intent.ID))
				continue
			}
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationSuperseded, "material revoked or private")
			summary.Blocked++
			continue
		}
		if mat.Zone == contracts.ZonePrivate {
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationSuperseded, "material revoked or private")
			summary.Blocked++
			continue
		}

		// Fail-closed проверка на секреты (заголовок и тело) перед удаленной публикацией.
		if scanner == nil {
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "secret scanner unavailable")
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: secret scanner unavailable", intent.ID))
			continue
		}
		sanitizedTitle, titleFindings := scanner.SanitizeForIngestion(mat.Title)
		if len(titleFindings) > 0 {
			reason := fmt.Sprintf("secret blocked in title during publication (%s)", titleFindings[0].RuleID)
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, reason)
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, reason))
			continue
		}
		sanitized, findings := scanner.SanitizeForIngestion(mat.BodyText)
		if len(findings) > 0 {
			reason := fmt.Sprintf("secret blocked during publication (%s)", findings[0].RuleID)
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, reason)
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, reason))
			continue
		}

		if ov == nil {
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "openviking publisher unavailable")
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: openviking publisher unavailable", intent.ID))
			continue
		}

		if err := ov.PutResource(ctx, intent.VikingURI, sanitizedTitle, sanitized, mat.Provenance); err != nil {
			sanitizedErr := sanitizePublicationError(err)
			_ = repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, sanitizedErr)
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, sanitizedErr))
			continue
		}
		if err := repo.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationConfirmed, ""); err != nil {
			errs = append(errs, fmt.Errorf("intent %s: mark confirmed failed", intent.ID))
			continue
		}
		summary.Confirmed++
	}
	return summary, errors.Join(errs...)
}

// ReconcileAuthoritativeProjections инкрементально согласует авторитетные проекции OpenViking:
// пропускает уже подтвержденные и неизмененные URI, обрабатывая только pending/degraded/устаревшие.
// Для полного прохода используйте ReconcileAuthoritativeProjectionsWithOptions с FullSweep: true.
func ReconcileAuthoritativeProjections(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
) (*ReconcileSummary, error) {
	return ReconcileAuthoritativeProjectionsWithOptions(ctx, repo, ov, scanner, ReconcileOptions{})
}

// ReconcileAuthoritativeProjectionsWithOptions согласует авторитетные проекции с учетом опций (инкрементально или полный sweep).
func ReconcileAuthoritativeProjectionsWithOptions(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	opts ReconcileOptions,
) (*ReconcileSummary, error) {
	pendingSummary, pendingErr := ReconcilePendingPublications(ctx, repo, ov, scanner, 200)
	_ = pendingErr

	owners, err := repo.ListURIOwnership(ctx)
	if err != nil {
		return nil, fmt.Errorf("list uri ownership failed: %w", err)
	}
	summary := &ReconcileSummary{}
	if pendingSummary != nil {
		summary.Deleted += pendingSummary.Deleted
	}
	var errs []error
	entries := make([]openviking.DirectoryEntry, 0, len(owners))
	mutated := pendingSummary != nil && (pendingSummary.Confirmed > 0 || pendingSummary.Deleted > 0)
	for _, own := range owners {
		mat, err := repo.GetMaterial(ctx, own.MaterialID)
		if err != nil {
			summary.Attempted++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: authoritative material unavailable", own.VikingURI))
			continue
		}
		if mat.Exposure == contracts.ExposureRevoked {
			summary.Attempted++
			if own.PublicationStatus != store.PublicationDeleted {
				if deleter, ok := ov.(openviking.Deleter); ok {
					if err := deleter.Rm(ctx, own.VikingURI, false); err != nil {
						summary.Degraded++
						errs = append(errs, fmt.Errorf("uri %s: %s", own.VikingURI, sanitizePublicationError(err)))
						continue
					}
					summary.Deleted++
					mutated = true
					continue
				}
			}
			summary.Blocked++
			continue
		}
		if mat.Zone == contracts.ZonePrivate {
			summary.Attempted++
			summary.Blocked++
			continue
		}
		if !opts.FullSweep && isConfirmedAndUpToDate(own, mat) {
			summary.Skipped++
			entries = append(entries, openviking.DirectoryEntry{
				URI: own.VikingURI, Title: mat.Title, Zone: string(mat.Zone), SourceVersion: mat.SourceVersion,
			})
			continue
		}
		summary.Attempted++
		if scanner == nil {
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: secret scanner unavailable", own.VikingURI))
			continue
		}
		sanitizedTitle, titleFindings := scanner.SanitizeForIngestion(mat.Title)
		if len(titleFindings) > 0 {
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: secret blocked in title (%s)", own.VikingURI, titleFindings[0].RuleID))
			continue
		}
		sanitized, findings := scanner.SanitizeForIngestion(mat.BodyText)
		if len(findings) > 0 {
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: secret blocked (%s)", own.VikingURI, findings[0].RuleID))
			continue
		}
		if ov == nil {
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: openviking publisher unavailable", own.VikingURI))
			continue
		}
		if err := ov.PutResource(ctx, own.VikingURI, sanitizedTitle, sanitized, mat.Provenance); err != nil {
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: %s", own.VikingURI, sanitizePublicationError(err)))
			continue
		}
		entries = append(entries, openviking.DirectoryEntry{
			URI: own.VikingURI, Title: sanitizedTitle, Zone: string(mat.Zone), SourceVersion: mat.SourceVersion,
		})
		summary.Confirmed++
		mutated = true
	}
	if ov != nil && len(errs) == 0 && len(entries) > 0 && mutated {
		if err := openviking.PublishDirectoryOverviews(ctx, ov, entries); err != nil {
			errs = append(errs, fmt.Errorf("publish directory overviews: %s", sanitizePublicationError(err)))
		}
	}
	if ov != nil && mutated {
		waitProcessedBestEffort(ctx, ov)
	}
	return summary, errors.Join(errs...)
}

func isConfirmedAndUpToDate(own store.URIOwnership, mat *store.MaterialRecord) bool {
	if own.PublicationStatus != store.PublicationConfirmed {
		return false
	}
	if own.DesiredGeneration > 0 && own.ConfirmedGeneration != own.DesiredGeneration {
		return false
	}
	if own.ConfirmedSHA256 != "" && mat.BlobSHA256 != "" && own.ConfirmedSHA256 != mat.BlobSHA256 {
		return false
	}
	if own.ConfirmedVersionID != "" && mat.CurrentVersionID != "" && own.ConfirmedVersionID != mat.CurrentVersionID {
		return false
	}
	return true
}

func waitProcessedBestEffort(ctx context.Context, ov openviking.Publisher) {
	waiter, ok := ov.(openviking.SyncWaiter)
	if !ok {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := waiter.WaitProcessed(waitCtx)
	if err != nil {
		slog.Warn("openviking background wait_processed failed", "err", sanitizePublicationError(err))
		return
	}
	if res != nil && res.ErrorCount > 0 {
		slog.Warn("openviking background wait_processed reported indexing errors", "error_count", res.ErrorCount)
	}
}

func sanitizePublicationError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "remote publication outcome unknown (timeout)"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		return "remote publication outcome unknown (timeout)"
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "unreachable"):
		return "remote publication unavailable"
	default:
		return "remote publication failed (outcome unknown)"
	}
}
