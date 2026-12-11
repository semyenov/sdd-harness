// Package sources предоставляет общие механизмы публикации отложенных намерений
// для индексаторов командных источников знаний (Git и Confluence Data Center).
package sources

import (
	"context"

	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	// DefaultPublicationRootURI задает канонический корень публикации командных ресурсов в OpenViking.
	DefaultPublicationRootURI = "viking://resources"

	unknownPublicationFailureReason = "remote publication failed (outcome unknown)"
)

// PendingPublication связывает идентификатор намерения публикации в PostgreSQL
// с подготовленным и очищенным ресурсом для публикации в OpenViking.
type PendingPublication struct {
	IntentID string
	Resource openviking.BatchResource
}

// PublishResult описывает итог вызова PublishPendingIntents.
type PublishResult struct {
	PublishedCount int
	UsedBatch      bool
}

// PublishPendingIntents публикует накопленные отложенные намерения в OpenViking
// пакетно (через BatchPublisher) либо последовательно (через PutResource),
// синхронно обновляя статус намерений в store.Repository.
func PublishPendingIntents(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	pending []PendingPublication,
) (PublishResult, error) {
	if ov == nil || len(pending) == 0 {
		return PublishResult{}, nil
	}

	markIntent := func(intentID string, status store.PublicationStatus, reason string) {
		if repo == nil || intentID == "" {
			return
		}
		_ = repo.MarkPublicationIntentResult(ctx, intentID, status, reason)
	}

	if batchPub, ok := ov.(openviking.BatchPublisher); ok {
		items := make([]openviking.BatchResource, 0, len(pending))
		for _, p := range pending {
			items = append(items, p.Resource)
		}
		if err := batchPub.BatchPutResources(ctx, DefaultPublicationRootURI, items); err != nil {
			for _, p := range pending {
				markIntent(p.IntentID, store.PublicationDegraded, unknownPublicationFailureReason)
			}
			return PublishResult{UsedBatch: true}, err
		}
		for _, p := range pending {
			markIntent(p.IntentID, store.PublicationConfirmed, "")
		}
		return PublishResult{
			PublishedCount: len(pending),
			UsedBatch:      true,
		}, nil
	}

	published := 0
	for _, p := range pending {
		if err := ov.PutResource(ctx, p.Resource.URI, p.Resource.Title, p.Resource.Markdown, p.Resource.Meta); err != nil {
			markIntent(p.IntentID, store.PublicationDegraded, unknownPublicationFailureReason)
			return PublishResult{
				PublishedCount: published,
				UsedBatch:      false,
			}, err
		}
		markIntent(p.IntentID, store.PublicationConfirmed, "")
		published++
	}
	return PublishResult{
		PublishedCount: published,
		UsedBatch:      false,
	}, nil
}
