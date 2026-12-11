package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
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
		info := classifyJobError(err, "store_error")
		return nil, &sanitizedCauseError{
			msg:   fmt.Sprintf("list pending publication intents failed (%s)", info.Label()),
			cause: err,
		}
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
					errs = append(errs, &sanitizedCauseError{
						msg:   fmt.Sprintf("intent %s: %s", intent.ID, sanitizedErr),
						cause: err,
					})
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
			errs = append(errs, &sanitizedCauseError{
				msg:   fmt.Sprintf("intent %s: %s", intent.ID, sanitizedErr),
				cause: err,
			})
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
	var errs []error
	if pendingErr != nil {
		info := classifyJobError(pendingErr, "reconcile_error")
		attempted, degraded, blocked := 0, 0, 0
		if pendingSummary != nil {
			attempted = pendingSummary.Attempted
			degraded = pendingSummary.Degraded
			blocked = pendingSummary.Blocked
		}
		slog.Warn("pending publications reconciliation failed",
			"error_kind", info.Kind,
			"http_status", info.StatusCode,
			"attempted", attempted,
			"degraded", degraded,
			"blocked", blocked,
		)
		errs = append(errs, &sanitizedCauseError{
			msg:   fmt.Sprintf("pending publications reconciliation failed (%s)", info.Label()),
			cause: pendingErr,
		})
	}

	owners, err := repo.ListURIOwnership(ctx)
	if err != nil {
		info := classifyJobError(err, "store_error")
		errs = append(errs, &sanitizedCauseError{
			msg:   fmt.Sprintf("list uri ownership failed (%s)", info.Label()),
			cause: err,
		})
		return nil, errors.Join(errs...)
	}
	summary := &ReconcileSummary{}
	if pendingSummary != nil {
		summary.Deleted += pendingSummary.Deleted
	}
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
						errs = append(errs, &sanitizedCauseError{
							msg:   fmt.Sprintf("uri %s: %s", own.VikingURI, sanitizePublicationError(err)),
							cause: err,
						})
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
			errs = append(errs, &sanitizedCauseError{
				msg:   fmt.Sprintf("uri %s: %s", own.VikingURI, sanitizePublicationError(err)),
				cause: err,
			})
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
			errs = append(errs, &sanitizedCauseError{
				msg:   "publish directory overviews: " + sanitizePublicationError(err),
				cause: err,
			})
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
	if re, ok := errors.AsType[*openviking.RemoteError](err); ok {
		switch re.Kind {
		case openviking.ErrorKindCircuitOpen:
			return "remote publication blocked (circuit_open)"
		case openviking.ErrorKindConflict409:
			return "remote publication conflict (HTTP 409, conflict_409)"
		case openviking.ErrorKindHTTP4xx:
			if st := validHTTPStatus(re.StatusCode); st > 0 {
				return fmt.Sprintf("remote publication rejected (HTTP %d, http_4xx)", st)
			}
			return "remote publication rejected (http_4xx)"
		case openviking.ErrorKindHTTP5xx:
			if st := validHTTPStatus(re.StatusCode); st > 0 {
				return fmt.Sprintf("remote publication failed (HTTP %d, http_5xx)", st)
			}
			return "remote publication failed (http_5xx)"
		case openviking.ErrorKindTimeout:
			return "remote publication outcome unknown (timeout)"
		case openviking.ErrorKindCanceled:
			return "remote publication canceled (canceled)"
		case openviking.ErrorKindTransport:
			return "remote publication unavailable (transport)"
		}
	}
	switch {
	case errors.Is(err, openviking.ErrCircuitOpen):
		return "remote publication blocked (circuit_open)"
	case errors.Is(err, openviking.ErrPathBusy):
		return "remote publication conflict (HTTP 409, conflict_409)"
	case errors.Is(err, openviking.ErrNotFound):
		return "remote publication rejected (HTTP 404, http_4xx)"
	case errors.Is(err, context.DeadlineExceeded):
		return "remote publication outcome unknown (timeout)"
	case errors.Is(err, context.Canceled):
		return "remote publication canceled (canceled)"
	}
	if netErr, ok := errors.AsType[net.Error](err); ok {
		if netErr.Timeout() {
			return "remote publication outcome unknown (timeout)"
		}
		return "remote publication unavailable (transport)"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "circuit open"):
		return "remote publication blocked (circuit_open)"
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		return "remote publication outcome unknown (timeout)"
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "no such host"):
		return "remote publication unavailable (transport)"
	default:
		return "remote publication failed (outcome unknown)"
	}
}
