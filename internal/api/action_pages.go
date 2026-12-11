package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	maxActionPageBodyBytes = 256 * 1024
	actionPageCSP          = "default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

const actionPageLockStripes = 256

var actionPageRespondLocks [actionPageLockStripes]sync.Mutex

func actionPageLockStripeIndex(pageID string) uint32 {
	var h uint32 = 2166136261
	for i := range len(pageID) {
		h ^= uint32(pageID[i])
		h *= 16777619
	}
	return h % actionPageLockStripes
}

func lockActionPageRespond(pageID string) func() {
	mu := &actionPageRespondLocks[actionPageLockStripeIndex(pageID)]
	mu.Lock()
	return mu.Unlock
}

type CreateActionPageInput struct {
	Body struct {
		IdempotencyKey   string                   `json:"idempotency_key,omitempty" maxLength:"128"`
		TaskID           string                   `json:"task_id,omitempty"`
		RepoID           string                   `json:"repo_id,omitempty"`
		RecipientActorID string                   `json:"recipient_actor_id,omitempty"`
		Audience         string                   `json:"audience,omitempty" enum:",team,restricted"`
		RequirementRef   string                   `json:"requirement_ref,omitempty" maxLength:"64"`
		VersionRef       string                   `json:"version_ref,omitempty" maxLength:"64"`
		Capability       string                   `json:"capability,omitempty" maxLength:"128"`
		ParentMessageID  string                   `json:"parent_message_id,omitempty"`
		Kind             string                   `json:"kind,omitempty" enum:",checkpoint,question,proposal_approve,spec_approve,signoff"`
		GateLevel        string                   `json:"gate_level,omitempty" enum:",L1,L2,L3"`
		TargetID         string                   `json:"target_id,omitempty"`
		TargetSHA256     string                   `json:"target_sha256,omitempty"`
		TargetRevision   int64                    `json:"target_revision,omitempty"`
		Title            string                   `json:"title" minLength:"1" maxLength:"240"`
		Subtitle         string                   `json:"subtitle,omitempty" maxLength:"300"`
		BodyMarkdown     string                   `json:"body_markdown" minLength:"1"`
		Mode             string                   `json:"mode" enum:"single,multi,confirm"`
		Options          []store.ActionPageOption `json:"options" minItems:"1"`
		Sources          []store.SourceReference  `json:"sources,omitempty"`
		AllowComment     *bool                    `json:"allow_comment,omitempty"`
	}
}

type ActionPageOutput struct {
	Body struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
}

type GetActionPageInput struct {
	ID string `path:"id" format:"uuid"`
}

type CloseActionPageInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Reason string `json:"reason,omitempty"`
	}
}

type ListActionPagesInput struct {
	Repo      string `query:"repo"`
	TaskID    string `query:"task_id"`
	Status    string `query:"status"`
	GateLevel string `query:"gate_level"`
	Limit     int    `query:"limit"`
}

type ListActionPagesOutput struct {
	Body struct {
		Pages []store.ActionPage `json:"pages"`
	}
}

type actionPageDraft struct {
	SelectedIDs              map[string]bool
	ConfirmL3                bool
	Comment                  string
	AnnotationFilePath       string
	AnnotationLineRange      string
	AnnotationRequirementRef string
	AnnotationComment        string
	AnnotationsOpen          bool
	ReturnTo                 string
	ErrorField               string
	IsStaleSHA               bool
}

func registerActionPageRoutes(r chi.Router, api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "create-action-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/pages",
		Summary:     "Опубликовать неизменяемую страницу действия в стиле telegra.ph",
	}, func(ctx context.Context, in *CreateActionPageInput) (*ActionPageOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot publish action pages")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("action page scanner unavailable")
		}

		// Измеряем размер без HTML-экранирования.
		var sizeBuf bytes.Buffer
		enc := json.NewEncoder(&sizeBuf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(in.Body); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid action page payload")
		}
		if sizeBuf.Len() > maxActionPageBodyBytes {
			return nil, huma.Error422UnprocessableEntity("action page payload too large")
		}

		// Сканируем исходные декодированные текстовые поля без JSON-экранирования.
		fields := []string{
			in.Body.IdempotencyKey,
			in.Body.RequirementRef,
			in.Body.VersionRef,
			in.Body.Capability,
			in.Body.Title,
			in.Body.Subtitle,
			in.Body.BodyMarkdown,
		}
		for _, opt := range in.Body.Options {
			fields = append(fields, opt.ID, opt.Label, opt.Description)
		}
		for _, src := range in.Body.Sources {
			fields = append(fields, src.Status)
		}
		if !scanTextClean(deps.Scanner, fields...) {
			return nil, huma.Error422UnprocessableEntity("remove sensitive data or PII from action page content")
		}

		recipient := strings.TrimSpace(in.Body.RecipientActorID)
		if recipient == "" && strings.TrimSpace(in.Body.Capability) != "" {
			recipient, _ = resolveMaintainerActor(ctx, deps.Repo, in.Body.Capability, in.Body.TaskID)
		}
		if recipient != "" {
			recActor, err := deps.Repo.GetActorByID(ctx, recipient)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("recipient actor not found")
				}
				return nil, huma.Error500InternalServerError("lookup recipient actor failed")
			}
			if !recActor.Active || recActor.Role == contracts.RoleViewer {
				return nil, huma.Error422UnprocessableEntity("recipient actor must be active and non-viewer")
			}
		}

		reqKind := strings.TrimSpace(in.Body.Kind)
		if reqKind == store.ActionPageKindProposalApprove || reqKind == store.ActionPageKindSpecApprove ||
			strings.TrimSpace(in.Body.TargetID) != "" || strings.TrimSpace(in.Body.TargetSHA256) != "" || in.Body.TargetRevision != 0 {
			return nil, huma.Error422UnprocessableEntity("governance decision pages must be created via proposal or spec decision-page endpoints")
		}

		allowComment := true
		if in.Body.AllowComment != nil {
			allowComment = *in.Body.AllowComment
		}
		exec := executorFromCtx(ctx)
		createdByAgent := ""
		createdBySession := ""
		if exec.Kind == contracts.ExecutorAgent {
			createdByAgent = exec.AgentKind
			createdBySession = exec.SessionID
		}
		repoName, err := resolveActionPageRepoName(ctx, deps.Repo, in.Body.RepoID, in.Body.TaskID)
		if err != nil {
			return nil, err
		}
		page := store.ActionPage{
			RepoName:         repoName,
			IdempotencyKey:   in.Body.IdempotencyKey,
			Kind:             reqKind,
			GateLevel:        strings.ToUpper(strings.TrimSpace(in.Body.GateLevel)),
			TaskID:           in.Body.TaskID,
			CreatedBy:        actor.ID,
			CreatedByKind:    exec.Kind,
			CreatedByAgent:   createdByAgent,
			CreatedBySession: createdBySession,
			RecipientActorID: recipient,
			Audience:         strings.TrimSpace(in.Body.Audience),
			RequirementRef:   strings.TrimSpace(in.Body.RequirementRef),
			VersionRef:       strings.TrimSpace(in.Body.VersionRef),
			Capability:       strings.TrimSpace(in.Body.Capability),
			ParentMessageID:  strings.TrimSpace(in.Body.ParentMessageID),
			Title:            in.Body.Title,
			Subtitle:         in.Body.Subtitle,
			BodyMarkdown:     in.Body.BodyMarkdown,
			Mode:             in.Body.Mode,
			Options:          in.Body.Options,
			Sources:          in.Body.Sources,
			AllowComment:     allowComment,
		}
		if err := page.Normalize(); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid action page identifiers")
		}
		if page.ParentMessageID != "" {
			if page.TaskID == "" {
				return nil, huma.Error422UnprocessableEntity("parent_message_id requires task_id")
			}
			parent, err := deps.Repo.GetTaskMessage(ctx, page.ParentMessageID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("parent message not found")
				}
				return nil, huma.Error500InternalServerError("lookup parent message failed")
			}
			if !canAccessTaskMail(ctx, deps.Repo, actor, parent.Audience, parent.AuthorActorID, parent.RecipientActorID, parent.TaskID, actionPageActorIDs(ctx, deps.Repo, parent.ActionPageID)...) || parent.TaskID != page.TaskID {
				return nil, huma.Error404NotFound("parent message not found")
			}
			if parent.Audience == store.AudienceRestricted {
				page.Audience = store.AudienceRestricted
			}
			if page.RequirementRef == "" {
				page.RequirementRef = parent.RequirementRef
			}
			if page.VersionRef == "" {
				page.VersionRef = parent.VersionRef
			}
			if page.Capability == "" {
				page.Capability = parent.Capability
			}
		}
		if err := page.Validate(); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid action page fields")
		}
		page.ContentSHA256 = page.ComputeContentSHA256()

		// Проверяем идемпотентный повтор ДО проверки актуальности SHA источников,
		// чтобы повторная отправка того же запроса не ломалась после обновления материала.
		if page.IdempotencyKey != "" {
			if existing, err := deps.Repo.GetActionPageByIdempotency(ctx, actor.ID, page.IdempotencyKey); err == nil {
				if existing.ContentSHA256 != page.ContentSHA256 {
					return nil, huma.Error409Conflict("idempotency key conflict with different content")
				}
				existingPath := resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, existing)
				existing.WebURL = existingPath
				out := &ActionPageOutput{}
				out.Body.Page = existing
				out.Body.PagePath = existingPath
				return out, nil
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error500InternalServerError("lookup idempotency key failed")
			}
		}

		if page.TaskID != "" {
			if _, err := deps.Repo.GetTask(ctx, page.TaskID); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("task not found")
				}
				return nil, huma.Error500InternalServerError("lookup task failed")
			}
		}

		for _, src := range page.Sources {
			material, err := deps.Repo.GetMaterial(ctx, src.MaterialID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("source material not found")
				}
				return nil, huma.Error500InternalServerError("lookup source material failed")
			}
			if material.Exposure != contracts.ExposureActive || (material.Zone != contracts.ZoneConfirmed && material.Zone != contracts.ZoneTeam) {
				return nil, huma.Error404NotFound("source unavailable")
			}
			if material.BlobSHA256 != src.Version {
				return nil, huma.Error409Conflict("source SHA changed")
			}
		}

		created, isNew, err := deps.Repo.CreateActionPage(ctx, page)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrActionPageInput):
				return nil, huma.Error422UnprocessableEntity("invalid action page fields")
			case errors.Is(err, store.ErrConflict):
				return nil, huma.Error409Conflict("idempotency key conflict with different content")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("referenced task or actor not found")
			default:
				return nil, huma.Error500InternalServerError("create action page failed")
			}
		}

		if !canAccessTaskMail(ctx, deps.Repo, actor, created.Audience, created.CreatedBy, created.RecipientActorID, created.TaskID) {
			return nil, huma.Error403Forbidden("cannot access deduplicated action page")
		}

		canonicalPagePath := resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, created)
		if isNew {
			auditAgent, auditSession := auditAgentAndSession(ctx)
			_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    actor.ID,
				AgentKind:  auditAgent,
				SessionID:  auditSession,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "action_page.created",
				Decision:   "allow",
				Audience:   created.Audience,
				Reason:     "mode=" + created.Mode,
				FilePath:   canonicalPagePath,
				FileSHA256: created.ContentSHA256,
			}})
			if created.GateLevel != "" && created.GateLevel != "L0" {
				notifyWebURL, urlErr := contracts.JoinBaseURL(deps.PublicBaseURL, canonicalPagePath)
				if urlErr != nil {
					notifyWebURL = canonicalPagePath
				}
				ev := contracts.NotificationEvent{
					GateLevel:      created.GateLevel,
					EntityID:       created.ID,
					Title:          created.Title,
					Summary:        created.Title,
					WebURL:         notifyWebURL,
					IdempotencyKey: "page:" + created.GateLevel + ":" + created.ID + ":" + created.ContentSHA256,
				}
				if deps.NotifyEnqueuer != nil {
					_ = deps.NotifyEnqueuer(ctx, ev)
				} else if deps.NotifyDispatcher != nil {
					_ = deps.NotifyDispatcher.Dispatch(ctx, ev)
				}
			}
			evPayload := map[string]any{
				"audience":           created.Audience,
				"created_by":         created.CreatedBy,
				"recipient_actor_id": created.RecipientActorID,
				"task_id":            created.TaskID,
				"gate_level":         created.GateLevel,
				"page_path":          canonicalPagePath,
				"web_url":            canonicalPagePath,
			}
			if created.Audience == store.AudienceRestricted {
				evPayload["visible_actors"] = collectRestrictedAudienceActors(ctx, deps.Repo, created.CreatedBy, created.RecipientActorID, created.TaskID)
			}
			_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
				Kind:     contracts.EventActionPageCreated,
				EntityID: created.ID,
				Summary:  safeActionPageSummary(created.Title),
				Payload:  evPayload,
			})
		}

		created.WebURL = canonicalPagePath
		out := &ActionPageOutput{}
		out.Body.Page = created
		out.Body.PagePath = canonicalPagePath
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-action-page",
		Method:      http.MethodGet,
		Path:        "/api/v1/pages/{id}",
		Summary:     "Прочитать страницу действия и записанный ответ",
	}, func(ctx context.Context, in *GetActionPageInput) (*ActionPageOutput, error) {
		actor := actorFromCtx(ctx)
		p, err := deps.Repo.GetActionPage(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("action page not found")
			}
			return nil, huma.Error500InternalServerError("read action page failed")
		}
		if !canAccessTaskMail(ctx, deps.Repo, actor, p.Audience, p.CreatedBy, p.RecipientActorID, p.TaskID) {
			return nil, huma.Error404NotFound("action page not found")
		}
		pagePath := resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p)
		p.WebURL = pagePath
		out := &ActionPageOutput{}
		out.Body.Page = p
		out.Body.PagePath = pagePath
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-action-pages",
		Method:      http.MethodGet,
		Path:        "/api/v1/pages",
		Summary:     "Список опубликованных страниц действий",
	}, func(ctx context.Context, in *ListActionPagesInput) (*ListActionPagesOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			RepoName:      strings.TrimSpace(in.Repo),
			TaskID:        strings.TrimSpace(in.TaskID),
			Status:        strings.TrimSpace(in.Status),
			GateLevel:     strings.ToUpper(strings.TrimSpace(in.GateLevel)),
			ViewerActorID: actor.ID,
			ViewerIsAdmin: actor.Role == contracts.RoleAdmin,
			EnforceACL:    true,
			Limit:         in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list action pages failed")
		}
		for i := range pages {
			pages[i].WebURL = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, pages[i])
		}
		out := &ListActionPagesOutput{}
		out.Body.Pages = pages
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "close-action-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/pages/{id}/close",
		Summary:     "Закрыть неактуальную открытую страницу действия без подделки ответа человека",
	}, func(ctx context.Context, in *CloseActionPageInput) (*ActionPageOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot close action pages")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("action page scanner unavailable")
		}
		reason := strings.TrimSpace(in.Body.Reason)
		if utf8.RuneCountInString(reason) > 300 {
			return nil, huma.Error422UnprocessableEntity("close reason too long")
		}
		if !scanTextClean(deps.Scanner, reason) {
			return nil, huma.Error422UnprocessableEntity("remove sensitive data or PII from close reason")
		}

		page, err := deps.Repo.GetActionPage(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("action page not found")
			}
			return nil, huma.Error500InternalServerError("read action page failed")
		}
		// Сначала единый ACL (без existence oracle), затем право закрытия (создатель или admin).
		if !canAccessTaskMail(ctx, deps.Repo, actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
			return nil, huma.Error404NotFound("action page not found")
		}
		if page.CreatedBy != actor.ID && actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("only page creator or admin can close an action page")
		}

		closed, closedNow, err := deps.Repo.CloseActionPage(ctx, page.ID, actor.ID, reason)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("action page not found")
			case errors.Is(err, store.ErrConflict):
				return nil, huma.Error409Conflict("answered action page cannot be closed")
			default:
				return nil, huma.Error500InternalServerError("close action page failed")
			}
		}
		closedPagePath := resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, closed)
		if closedNow {
			auditAgent, auditSession := auditAgentAndSession(ctx)
			_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    actor.ID,
				AgentKind:  auditAgent,
				SessionID:  auditSession,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "action_page.closed",
				Decision:   "allow",
				Audience:   closed.Audience,
				Reason:     "closed",
				FilePath:   closedPagePath,
				FileSHA256: closed.ContentSHA256,
			}})
		}

		closed.WebURL = closedPagePath
		out := &ActionPageOutput{}
		out.Body.Page = closed
		out.Body.PagePath = closedPagePath
		return out, nil
	})

	// Чистые Go HTML-маршруты (без Web SPA).
	r.Get("/pages/{id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetActionPageHTML(w, req, deps)
	})
	r.Post("/pages/{id}/respond", func(w http.ResponseWriter, req *http.Request) {
		handleRespondActionPage(w, req, deps)
	})
}
