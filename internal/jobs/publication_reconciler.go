package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ReconcileSummary сообщает итог прохода повторной публикации и согласования.
type ReconcileSummary struct {
	Attempted int
	Confirmed int
	Degraded  int
	Blocked   int
}

// ReconcilePendingPublications повторно пытается опубликовать все ожидающие или деградировавшие намерения публикации
// независимо от обнаружения изменений в источнике. Перед каждой удаленной записью выполняет fail-closed сканирование секретов
// и фиксирует только очищенные ошибки.
func ReconcilePendingPublications(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *harness.Scanner,
	limit int,
) (*ReconcileSummary, error) {
	rel, ok := repo.(store.ReliabilityRepository)
	if !ok {
		return &ReconcileSummary{}, nil
	}
	intents, err := rel.ListPendingPublicationIntents(ctx, limit)
	if err != nil {
		return nil, errors.New("list pending publication intents failed")
	}

	summary := &ReconcileSummary{}
	var errs []error
	for _, intent := range intents {
		summary.Attempted++
		mat, err := repo.GetMaterial(ctx, intent.MaterialID)
		if err != nil {
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "authoritative material unavailable")
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: material lookup failed", intent.ID))
			continue
		}

		if mat.Exposure == contracts.ExposureRevoked || mat.Zone == contracts.ZonePrivate {
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationSuperseded, "material revoked or private")
			summary.Blocked++
			continue
		}

		// Fail-closed проверка на секреты (заголовок и тело) перед удаленной публикацией.
		if scanner == nil {
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "secret scanner unavailable")
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: secret scanner unavailable", intent.ID))
			continue
		}
		sanitizedTitle, titleFindings := scanner.SanitizeForIngestion(mat.Title)
		if len(titleFindings) > 0 {
			reason := fmt.Sprintf("secret blocked in title during publication (%s)", titleFindings[0].RuleID)
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, reason)
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, reason))
			continue
		}
		sanitized, findings := scanner.SanitizeForIngestion(mat.BodyText)
		if len(findings) > 0 {
			reason := fmt.Sprintf("secret blocked during publication (%s)", findings[0].RuleID)
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, reason)
			summary.Blocked++
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, reason))
			continue
		}

		if ov == nil {
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, "openviking publisher unavailable")
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: openviking publisher unavailable", intent.ID))
			continue
		}

		if err := ov.PutResource(ctx, intent.VikingURI, sanitizedTitle, sanitized, mat.Provenance); err != nil {
			sanitizedErr := sanitizePublicationError(err)
			_ = rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationDegraded, sanitizedErr)
			summary.Degraded++
			errs = append(errs, fmt.Errorf("intent %s: %s", intent.ID, sanitizedErr))
			continue
		}
		if err := rel.MarkPublicationIntentResult(ctx, intent.ID, store.PublicationConfirmed, ""); err != nil {
			errs = append(errs, fmt.Errorf("intent %s: mark confirmed failed", intent.ID))
			continue
		}
		summary.Confirmed++
	}
	return summary, errors.Join(errs...)
}

// ReconcileAuthoritativeProjections периодически повторно публикует последнюю авторитетную
// очищенную версию для каждого принадлежащего URI, чтобы итоговая сходимость исправляла задержанные старые
// удаленные записи без заявления о строгом удаленном условном fencing.
func ReconcileAuthoritativeProjections(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *harness.Scanner,
) (*ReconcileSummary, error) {
	rel, ok := repo.(store.ReliabilityRepository)
	if !ok {
		return &ReconcileSummary{}, nil
	}
	if _, err := ReconcilePendingPublications(ctx, repo, ov, scanner, 200); err != nil {
		// Продолжить попытки сходимости для оставшихся принадлежащих URI.
	}

	owners, err := rel.ListURIOwnership(ctx)
	if err != nil {
		return nil, errors.New("list uri ownership failed")
	}
	summary := &ReconcileSummary{}
	var errs []error
	entries := make([]openviking.DirectoryEntry, 0, len(owners))
	for _, own := range owners {
		summary.Attempted++
		mat, err := repo.GetMaterial(ctx, own.MaterialID)
		if err != nil {
			summary.Degraded++
			errs = append(errs, fmt.Errorf("uri %s: authoritative material unavailable", own.VikingURI))
			continue
		}
		if mat.Exposure == contracts.ExposureRevoked || mat.Zone == contracts.ZonePrivate {
			summary.Blocked++
			continue
		}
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
	}
	if ov != nil && len(errs) == 0 && len(entries) > 0 {
		if err := openviking.PublishDirectoryOverviews(ctx, ov, entries); err != nil {
			errs = append(errs, fmt.Errorf("publish directory overviews: %s", sanitizePublicationError(err)))
		}
	}
	return summary, errors.Join(errs...)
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
