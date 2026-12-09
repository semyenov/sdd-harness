package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerMaintainerRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-capability-maintainers",
		Method:      http.MethodGet,
		Path:        "/api/v1/maintainers",
		Summary:     "Получить список мейнтейнеров возможностей (MAINTAINERS)",
	}, func(ctx context.Context, _ *struct{}) (*ListMaintainersOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		recs, err := deps.Repo.ListCapabilityMaintainers(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list maintainers failed")
		}
		actors, _ := deps.Repo.ListActors(ctx)
		actorMap := make(map[string]store.Actor, len(actors))
		for _, a := range actors {
			actorMap[a.ID] = a
		}
		entries := make([]MaintainerEntry, 0, len(recs))
		for _, rec := range recs {
			entry := MaintainerEntry{
				Capability:      rec.Capability,
				ReviewerActorID: rec.ReviewerActorID,
				UpdatedAt:       rec.UpdatedAt,
			}
			if a, ok := actorMap[rec.ReviewerActorID]; ok {
				entry.ReviewerName = strings.TrimSpace(a.Name)
				entry.ReviewerRole = string(a.Role)
			}
			entries = append(entries, entry)
		}
		out := &ListMaintainersOutput{}
		out.Body.Maintainers = entries
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsert-capability-maintainer",
		Method:      http.MethodPut,
		Path:        "/api/v1/maintainers/{capability}",
		Summary:     "Назначить ответственного ревьюера для capability (MAINTAINERS)",
	}, func(ctx context.Context, in *UpsertMaintainerInput) (*MaintainerOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to configure maintainers")
		}
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		if !store.IsValidCapabilityName(in.Capability) {
			return nil, huma.Error422UnprocessableEntity("invalid capability name")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Capability, in.Body.ReviewerActorID) {
			return nil, huma.Error422UnprocessableEntity("maintainer mapping blocked by secret/PII scanner")
		}
		reviewerID := strings.TrimSpace(in.Body.ReviewerActorID)
		reviewer, err := deps.Repo.GetActorByID(ctx, reviewerID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("reviewer actor not found")
			}
			return nil, huma.Error500InternalServerError("lookup reviewer actor failed")
		}
		if !reviewer.Active || reviewer.Role == contracts.RoleViewer {
			return nil, huma.Error422UnprocessableEntity("reviewer actor must be active and non-viewer")
		}
		rec, err := deps.Repo.UpsertCapabilityMaintainer(ctx, in.Capability, reviewerID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("reviewer actor not found")
			}
			if errors.Is(err, store.ErrTaskMessageInput) {
				return nil, huma.Error422UnprocessableEntity("invalid maintainer mapping")
			}
			return nil, huma.Error500InternalServerError("save maintainer failed")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "maintainer_updated",
			Decision:   "allow",
			Reason:     fmt.Sprintf("capability=%s reviewer=%s", rec.Capability, rec.ReviewerActorID),
			FilePath:   "/specs",
		}})
		return &MaintainerOutput{Body: rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-capability-maintainer",
		Method:      http.MethodDelete,
		Path:        "/api/v1/maintainers/{capability}",
		Summary:     "Удалить назначение мейнтейнера для capability (MAINTAINERS)",
	}, func(ctx context.Context, in *DeleteMaintainerInput) (*DeleteMaintainerOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to remove maintainers")
		}
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		if !store.IsValidCapabilityName(in.Capability) {
			return nil, huma.Error422UnprocessableEntity("invalid capability name")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Capability) {
			return nil, huma.Error422UnprocessableEntity("capability blocked by secret/PII scanner")
		}
		deleted, err := deps.Repo.DeleteCapabilityMaintainer(ctx, in.Capability)
		if err != nil {
			if errors.Is(err, store.ErrTaskMessageInput) {
				return nil, huma.Error422UnprocessableEntity("invalid capability name")
			}
			return nil, huma.Error500InternalServerError("delete maintainer failed")
		}
		if !deleted {
			return nil, huma.Error404NotFound("maintainer mapping not found")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "maintainer_deleted",
			Decision:   "allow",
			Reason:     "capability=" + strings.TrimSpace(in.Capability),
			FilePath:   "/specs",
		}})
		out := &DeleteMaintainerOutput{}
		out.Body.Capability = strings.TrimSpace(in.Capability)
		out.Body.Deleted = true
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resolve-capability-maintainer",
		Method:      http.MethodGet,
		Path:        "/api/v1/maintainers/resolve",
		Summary:     "Определить адресата-ревьюера по capability и задаче",
	}, func(ctx context.Context, in *ResolveMaintainerInput) (*ResolveMaintainerOutput, error) {
		reviewer, source := resolveMaintainerActor(ctx, deps.Repo, in.Capability, in.TaskID)
		out := &ResolveMaintainerOutput{}
		out.Body.Capability = strings.TrimSpace(in.Capability)
		out.Body.ReviewerActorID = reviewer
		out.Body.Source = source
		return out, nil
	})
}
