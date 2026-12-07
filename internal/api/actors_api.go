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

type ListActorsInput struct {
	IncludeInactive bool `query:"include_inactive" doc:"Include deactivated actors when true"`
}

type ListActorsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Actors []contracts.PublicActor `json:"actors"`
	}
}

type CreateActorInput struct {
	Body struct {
		ID   string         `json:"id" minLength:"1" maxLength:"64"`
		Name string         `json:"name" minLength:"1" maxLength:"120"`
		Role contracts.Role `json:"role" enum:"admin,member,viewer"`
	}
}

type CreateActorOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Actor contracts.PublicActor `json:"actor"`
		Token string                `json:"token"`
	}
}

type UpdateActorRoleInput struct {
	ID   string `path:"id" minLength:"1" maxLength:"64"`
	Body struct {
		Role contracts.Role `json:"role" enum:"admin,member,viewer"`
	}
}

type ActorIDPathInput struct {
	ID string `path:"id" minLength:"1" maxLength:"64"`
}

type ActorActionOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Actor contracts.PublicActor `json:"actor"`
	}
}

type DeactivateActorOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Actor           contracts.PublicActor `json:"actor"`
		SessionsRevoked int64                 `json:"sessions_revoked"`
		SSEDisconnected int                   `json:"sse_disconnected"`
	}
}

type RotateActorTokenOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Actor           contracts.PublicActor `json:"actor"`
		Token           string                `json:"token"`
		SessionsRevoked int64                 `json:"sessions_revoked"`
		SSEDisconnected int                   `json:"sse_disconnected"`
	}
}

func publicActorFromStore(a store.Actor) contracts.PublicActor {
	return contracts.PublicActor{
		ID:     a.ID,
		Name:   a.Name,
		Role:   a.Role,
		Active: a.Active,
	}
}

// recordActorLifecycleAudit фиксирует только actor_id, действие и исход --
// никогда не записывает plaintext-токены, хеши токенов или cookie.
func recordActorLifecycleAudit(ctx context.Context, repo store.Repository, caller *store.Actor, hookEvent, decision, reason string) {
	if repo == nil || caller == nil {
		return
	}
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    caller.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  hookEvent,
		Decision:   decision,
		Audience:   store.AudienceTeam,
		Reason:     reason,
	}})
}

func requireAdminHumanActor(ctx context.Context, caller *store.Actor) (int, string) {
	if caller == nil || caller.Role != contracts.RoleAdmin {
		return http.StatusForbidden, "admin role required"
	}
	if err := requireHumanExecutor(ctx); err != nil {
		return http.StatusForbidden, "human admin required: agent executor cannot manage actors"
	}
	return http.StatusOK, ""
}

func createActorCore(ctx context.Context, deps Dependencies, caller *store.Actor, rawID, rawName string, role contracts.Role) (*store.Actor, string, int, string) {
	if status, msg := requireAdminHumanActor(ctx, caller); status != http.StatusOK {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.created", "deny", fmt.Sprintf("target=%s outcome=forbidden", strings.TrimSpace(rawID)))
		return nil, "", status, msg
	}
	id, err := store.ValidateActorID(rawID)
	if err != nil {
		return nil, "", http.StatusUnprocessableEntity, "invalid actor id (allowed: lowercase a-z, 0-9, ., _, -)"
	}
	name, err := store.ValidateActorName(rawName)
	if err != nil {
		return nil, "", http.StatusUnprocessableEntity, "invalid actor name"
	}
	if !store.IsValidActorRole(role) {
		return nil, "", http.StatusUnprocessableEntity, "invalid actor role"
	}

	rawToken, tokenHash, err := store.GenerateActorToken()
	if err != nil {
		return nil, "", http.StatusInternalServerError, "generate actor token failed"
	}
	created, err := deps.Repo.CreateActor(ctx, id, name, role, tokenHash)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrActorAlreadyExists):
			recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.created", "deny", fmt.Sprintf("target=%s outcome=conflict_exists", id))
			return nil, "", http.StatusConflict, "actor already exists"
		case errors.Is(err, store.ErrInvalidActor):
			return nil, "", http.StatusUnprocessableEntity, "invalid actor parameters"
		default:
			return nil, "", http.StatusInternalServerError, "create actor failed"
		}
	}
	recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.created", "allow", fmt.Sprintf("target=%s role=%s outcome=allow", created.ID, created.Role))
	return created, rawToken, http.StatusCreated, ""
}

func updateActorRoleCore(ctx context.Context, deps Dependencies, caller *store.Actor, rawID string, role contracts.Role) (*store.Actor, int, string) {
	targetID := strings.TrimSpace(rawID)
	if status, msg := requireAdminHumanActor(ctx, caller); status != http.StatusOK {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.role_updated", "deny", fmt.Sprintf("target=%s outcome=forbidden", targetID))
		return nil, status, msg
	}
	if targetID == "" || !store.IsValidActorRole(role) {
		return nil, http.StatusUnprocessableEntity, "invalid actor id or role"
	}
	updated, err := deps.Repo.UpdateActorRole(ctx, targetID, role)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, http.StatusNotFound, "actor not found"
		case errors.Is(err, store.ErrLastActiveAdmin):
			recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.role_updated", "deny", fmt.Sprintf("target=%s role=%s outcome=conflict_last_admin", targetID, role))
			return nil, http.StatusConflict, store.ErrLastActiveAdmin.Error()
		case errors.Is(err, store.ErrInvalidActor):
			return nil, http.StatusUnprocessableEntity, "invalid actor role"
		default:
			return nil, http.StatusInternalServerError, "update actor role failed"
		}
	}
	recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.role_updated", "allow", fmt.Sprintf("target=%s role=%s outcome=allow", updated.ID, updated.Role))
	return updated, http.StatusOK, ""
}

func setActorActiveCore(ctx context.Context, deps Dependencies, sseHub *sseActorHub, caller *store.Actor, rawID string, active bool) (*store.Actor, int64, int, int, string) {
	targetID := strings.TrimSpace(rawID)
	hookEvent := "actor.deactivated"
	if active {
		hookEvent = "actor.activated"
	}
	if status, msg := requireAdminHumanActor(ctx, caller); status != http.StatusOK {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, hookEvent, "deny", fmt.Sprintf("target=%s outcome=forbidden", targetID))
		return nil, 0, 0, status, msg
	}
	if targetID == "" {
		return nil, 0, 0, http.StatusUnprocessableEntity, "invalid actor id"
	}
	updated, sessionsRevoked, err := deps.Repo.SetActorActive(ctx, targetID, active)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, 0, 0, http.StatusNotFound, "actor not found"
		case errors.Is(err, store.ErrLastActiveAdmin):
			recordActorLifecycleAudit(ctx, deps.Repo, caller, hookEvent, "deny", fmt.Sprintf("target=%s outcome=conflict_last_admin", targetID))
			return nil, 0, 0, http.StatusConflict, store.ErrLastActiveAdmin.Error()
		case errors.Is(err, store.ErrInvalidActor):
			return nil, 0, 0, http.StatusUnprocessableEntity, "invalid actor id"
		default:
			return nil, 0, 0, http.StatusInternalServerError, "update actor status failed"
		}
	}
	sseDisconnected := 0
	if !active && sseHub != nil {
		sseDisconnected = sseHub.DisconnectActor(updated.ID)
	}
	if active {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, hookEvent, "allow", fmt.Sprintf("target=%s outcome=allow", updated.ID))
	} else {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, hookEvent, "allow", fmt.Sprintf("target=%s sessions_revoked=%d sse_disconnected=%d outcome=allow", updated.ID, sessionsRevoked, sseDisconnected))
	}
	return updated, sessionsRevoked, sseDisconnected, http.StatusOK, ""
}

func rotateActorTokenCore(ctx context.Context, deps Dependencies, sseHub *sseActorHub, caller *store.Actor, rawID string) (*store.Actor, string, int64, int, int, string) {
	targetID := strings.TrimSpace(rawID)
	if status, msg := requireAdminHumanActor(ctx, caller); status != http.StatusOK {
		recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.token_rotated", "deny", fmt.Sprintf("target=%s outcome=forbidden", targetID))
		return nil, "", 0, 0, status, msg
	}
	if targetID == "" {
		return nil, "", 0, 0, http.StatusUnprocessableEntity, "invalid actor id"
	}
	rawToken, tokenHash, err := store.GenerateActorToken()
	if err != nil {
		return nil, "", 0, 0, http.StatusInternalServerError, "generate actor token failed"
	}
	updated, sessionsRevoked, err := deps.Repo.RotateActorToken(ctx, targetID, tokenHash)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, "", 0, 0, http.StatusNotFound, "actor not found"
		case errors.Is(err, store.ErrConflict):
			return nil, "", 0, 0, http.StatusConflict, "token conflict, retry"
		case errors.Is(err, store.ErrInvalidActor):
			return nil, "", 0, 0, http.StatusUnprocessableEntity, "invalid actor id"
		default:
			return nil, "", 0, 0, http.StatusInternalServerError, "rotate actor token failed"
		}
	}
	sseDisconnected := 0
	if sseHub != nil {
		sseDisconnected = sseHub.DisconnectActor(updated.ID)
	}
	recordActorLifecycleAudit(ctx, deps.Repo, caller, "actor.token_rotated", "allow", fmt.Sprintf("target=%s sessions_revoked=%d sse_disconnected=%d outcome=allow", updated.ID, sessionsRevoked, sseDisconnected))
	return updated, rawToken, sessionsRevoked, sseDisconnected, http.StatusOK, ""
}

func registerActorLifecycleRoutes(api huma.API, deps Dependencies, sseHub *sseActorHub) {
	huma.Register(api, huma.Operation{
		OperationID: "list-actors",
		Method:      http.MethodGet,
		Path:        "/api/v1/actors",
		Summary:     "List team actors (active by default, or all with include_inactive=true; never exposes token hashes)",
	}, func(ctx context.Context, in *ListActorsInput) (*ListActorsOutput, error) {
		var (
			actors []store.Actor
			err    error
		)
		if in != nil && in.IncludeInactive {
			actors, err = deps.Repo.ListAllActors(ctx)
		} else {
			actors, err = deps.Repo.ListActors(ctx)
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("list actors failed", err)
		}
		pub := make([]contracts.PublicActor, 0, len(actors))
		for _, a := range actors {
			pub = append(pub, publicActorFromStore(a))
		}
		out := &ListActorsOutput{CacheControl: "no-store"}
		out.Body.Actors = pub
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-actor",
		Method:        http.MethodPost,
		Path:          "/api/v1/actors",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a team actor and return its one-time plaintext token (admin only)",
	}, func(ctx context.Context, in *CreateActorInput) (*CreateActorOutput, error) {
		created, rawToken, status, msg := createActorCore(ctx, deps, actorFromCtx(ctx), in.Body.ID, in.Body.Name, in.Body.Role)
		if status != http.StatusCreated {
			return nil, huma.NewError(status, msg)
		}
		out := &CreateActorOutput{CacheControl: "no-store"}
		out.Body.Actor = publicActorFromStore(*created)
		out.Body.Token = rawToken
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-actor-role",
		Method:      http.MethodPatch,
		Path:        "/api/v1/actors/{id}/role",
		Summary:     "Update an actor role with serialized last-active-admin guard (admin only)",
	}, func(ctx context.Context, in *UpdateActorRoleInput) (*ActorActionOutput, error) {
		updated, status, msg := updateActorRoleCore(ctx, deps, actorFromCtx(ctx), in.ID, in.Body.Role)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActorActionOutput{CacheControl: "no-store"}
		out.Body.Actor = publicActorFromStore(*updated)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deactivate-actor",
		Method:      http.MethodPost,
		Path:        "/api/v1/actors/{id}/deactivate",
		Summary:     "Deactivate an actor, revoke web sessions atomically, and disconnect active SSE streams (admin only)",
	}, func(ctx context.Context, in *ActorIDPathInput) (*DeactivateActorOutput, error) {
		updated, revoked, disconnected, status, msg := setActorActiveCore(ctx, deps, sseHub, actorFromCtx(ctx), in.ID, false)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &DeactivateActorOutput{CacheControl: "no-store"}
		out.Body.Actor = publicActorFromStore(*updated)
		out.Body.SessionsRevoked = revoked
		out.Body.SSEDisconnected = disconnected
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "activate-actor",
		Method:      http.MethodPost,
		Path:        "/api/v1/actors/{id}/activate",
		Summary:     "Re-activate a deactivated actor (admin only)",
	}, func(ctx context.Context, in *ActorIDPathInput) (*ActorActionOutput, error) {
		updated, _, _, status, msg := setActorActiveCore(ctx, deps, sseHub, actorFromCtx(ctx), in.ID, true)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActorActionOutput{CacheControl: "no-store"}
		out.Body.Actor = publicActorFromStore(*updated)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "rotate-actor-token",
		Method:      http.MethodPost,
		Path:        "/api/v1/actors/{id}/rotate-token",
		Summary:     "Rotate an actor token (one-time plaintext reveal), revoke web sessions, and disconnect SSE streams (admin only)",
	}, func(ctx context.Context, in *ActorIDPathInput) (*RotateActorTokenOutput, error) {
		updated, rawToken, revoked, disconnected, status, msg := rotateActorTokenCore(ctx, deps, sseHub, actorFromCtx(ctx), in.ID)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &RotateActorTokenOutput{CacheControl: "no-store"}
		out.Body.Actor = publicActorFromStore(*updated)
		out.Body.Token = rawToken
		out.Body.SessionsRevoked = revoked
		out.Body.SSEDisconnected = disconnected
		return out, nil
	})
}
