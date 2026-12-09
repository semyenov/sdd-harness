package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	maxActionPageBodyBytes = 256 * 1024
	actionPageCSP          = "default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

var actionPageRespondLocks sync.Map

func lockActionPageRespond(pageID string) func() {
	muAny, _ := actionPageRespondLocks.LoadOrStore(pageID, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

type CreateActionPageInput struct {
	Body struct {
		IdempotencyKey   string                   `json:"idempotency_key,omitempty" maxLength:"128"`
		TaskID           string                   `json:"task_id,omitempty"`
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

func validateAndScanAnnotations(scanner *security.Scanner, raw []store.ReviewAnnotation) ([]store.ReviewAnnotation, int, string) {
	norm, status, msg, _ := validateAndScanAnnotationsDetailed(scanner, raw)
	return norm, status, msg
}

func validateAndScanAnnotationsDetailed(scanner *security.Scanner, raw []store.ReviewAnnotation) ([]store.ReviewAnnotation, int, string, bool) {
	if len(raw) == 0 {
		return nil, http.StatusOK, "", false
	}
	norm, err := store.NormalizeReviewAnnotations(raw)
	if err != nil {
		return nil, http.StatusUnprocessableEntity, "Некорректный формат замечаний annotations[] (проверьте file_path, line_range и comment).", false
	}
	if scanner == nil {
		return nil, http.StatusServiceUnavailable, "scanner unavailable", false
	}
	var fields []string
	for _, a := range norm {
		fields = append(fields, a.FilePath, a.LineRange, a.RequirementRef, a.Comment)
	}
	if !scanTextClean(scanner, fields...) {
		return nil, http.StatusUnprocessableEntity, "Удалите секреты или персональные данные из замечаний annotations[].", true
	}
	return norm, http.StatusOK, "", false
}

func safeInboxReturnPath(raw string) string {
	ret := strings.TrimSpace(raw)
	if ret == "" || strings.ContainsAny(ret, "\r\n\\") || strings.Contains(ret, "//") {
		return ""
	}
	u, err := url.Parse(ret)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.Path != "/inbox" {
		return ""
	}
	if ret == "/inbox" || strings.HasPrefix(ret, "/inbox?") {
		return ret
	}
	return ""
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

func staleActionPageMessage(page store.ActionPage) string {
	switch page.Status {
	case store.ActionPageStatusAnswered:
		return "Ответ по этой странице уже записан -- ниже показана актуальная квитанция решения."
	case store.ActionPageStatusClosed:
		return "Страница уже закрыта -- ниже показан актуальный статус запроса."
	default:
		return "Снимок страницы устарел (SHA изменился) -- ниже показана актуальная версия, проверьте ее и повторите отправку."
	}
}

func safeActionPageSummary(title string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		if r < 32 || r == 127 {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(clean)
	if len(runes) > 120 {
		clean = string(runes[:120])
	}
	return clean
}

func scanTextClean(scanner *security.Scanner, fields ...string) bool {
	for _, field := range fields {
		if field == "" {
			continue
		}
		clean, findings := scanner.SanitizeForIngestion(field)
		if len(findings) > 0 || clean != field {
			return false
		}
	}
	return true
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
		page := store.ActionPage{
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
				out := &ActionPageOutput{}
				out.Body.Page = existing
				out.Body.PagePath = "/p/" + existing.ID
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
				FilePath:   "/p/" + created.ID,
				FileSHA256: created.ContentSHA256,
			}})
			evPayload := map[string]any{
				"audience":           created.Audience,
				"created_by":         created.CreatedBy,
				"recipient_actor_id": created.RecipientActorID,
				"task_id":            created.TaskID,
				"gate_level":         created.GateLevel,
				"page_path":          "/p/" + created.ID,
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

		out := &ActionPageOutput{}
		out.Body.Page = created
		out.Body.PagePath = "/p/" + created.ID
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
		out := &ActionPageOutput{}
		out.Body.Page = p
		out.Body.PagePath = "/p/" + p.ID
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
				FilePath:   "/p/" + closed.ID,
				FileSHA256: closed.ContentSHA256,
			}})
		}

		out := &ActionPageOutput{}
		out.Body.Page = closed
		out.Body.PagePath = "/p/" + closed.ID
		return out, nil
	})

	// Чистые Go HTML-маршруты (без Web SPA).
	r.Get("/p/{id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetActionPageHTML(w, req, deps)
	})
	r.Post("/p/{id}/respond", func(w http.ResponseWriter, req *http.Request) {
		handleRespondActionPage(w, req, deps)
	})
}

func handleGetActionPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if err != nil {
		http.Error(w, "invalid page id", http.StatusBadRequest)
		return
	}
	id := parsed.String()

	// Аутентификация ДО чтения из БД — исключаем existence oracle по UUID.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	page, err := deps.Repo.GetActionPage(req.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
		http.NotFound(w, req)
		return
	}

	returnTo := safeInboxReturnPath(req.URL.Query().Get("return_to"))
	var draft *actionPageDraft
	if returnTo != "" {
		draft = &actionPageDraft{ReturnTo: returnTo}
	}
	view, err := buildActionPageView(req.Context(), deps, page, res, "", draft)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return actionPageTmpl.Execute(buf, view)
	})
}

func sanitizeDraftForErrorRender(scanner *security.Scanner, draft *actionPageDraft) {
	if draft == nil {
		return
	}
	if draft.Comment != "" && (scanner == nil || !scanTextClean(scanner, draft.Comment)) {
		draft.Comment = ""
	}
	if (draft.AnnotationFilePath != "" || draft.AnnotationLineRange != "" || draft.AnnotationRequirementRef != "" || draft.AnnotationComment != "") &&
		(scanner == nil || !scanTextClean(scanner, draft.AnnotationFilePath, draft.AnnotationLineRange, draft.AnnotationRequirementRef, draft.AnnotationComment)) {
		draft.AnnotationFilePath = ""
		draft.AnnotationLineRange = ""
		draft.AnnotationRequirementRef = ""
		draft.AnnotationComment = ""
	}
}

func writeRespondError(w http.ResponseWriter, req *http.Request, deps Dependencies, wantsJSON bool, status int, msg string, page *store.ActionPage, res *authResult, draft ...*actionPageDraft) {
	if wantsJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status,
			"detail": msg,
		})
		return
	}
	if page != nil && res != nil {
		var d *actionPageDraft
		if len(draft) > 0 {
			d = draft[0]
			sanitizeDraftForErrorRender(deps.Scanner, d)
		}
		if view, err := buildActionPageView(req.Context(), deps, *page, res, msg, d); err == nil {
			renderHTML(w, status, func(buf *bytes.Buffer) error {
				return actionPageTmpl.Execute(buf, view)
			})
			return
		}
	}
	http.Error(w, msg, status)
}

func handleRespondActionPage(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	ct := strings.ToLower(req.Header.Get("Content-Type"))
	wantsJSON := strings.HasPrefix(ct, "application/json") || strings.Contains(strings.ToLower(req.Header.Get("Accept")), "application/json")

	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if err != nil {
		writeRespondError(w, req, deps, wantsJSON, http.StatusBadRequest, "invalid page id", nil, nil)
		return
	}
	id := parsed.String()

	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		writeRespondError(w, req, deps, wantsJSON, http.StatusUnauthorized, "unauthorized", nil, nil)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "human browser cookie session required", nil, nil)
		return
	}
	if res.Actor == nil || res.Actor.Role == contracts.RoleViewer {
		writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "viewer role is read-only", nil, nil)
		return
	}

	var (
		csrfToken          = strings.TrimSpace(req.Header.Get("X-CSRF-Token"))
		pageSHA            string
		selectedIDs        []string
		comment            string
		annotations        []store.ReviewAnnotation
		rawAnnotationsJSON string
		confirmL3          bool
		returnTo           string
		inboxReturnTo      string
		draft              = &actionPageDraft{SelectedIDs: make(map[string]bool)}
	)

	if strings.HasPrefix(ct, "application/json") {
		var payload struct {
			CSRFToken   string                   `json:"csrf_token"`
			PageSHA256  string                   `json:"page_sha256"`
			SelectedIDs []string                 `json:"selected_ids"`
			Comment     string                   `json:"comment"`
			Annotations []store.ReviewAnnotation `json:"annotations,omitempty"`
			ConfirmL3   bool                     `json:"confirm_l3,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)).Decode(&payload); err != nil {
			writeRespondError(w, req, deps, wantsJSON, http.StatusBadRequest, "invalid json payload", nil, nil)
			return
		}
		if csrfToken == "" {
			csrfToken = strings.TrimSpace(payload.CSRFToken)
		}
		pageSHA = strings.TrimSpace(payload.PageSHA256)
		selectedIDs = payload.SelectedIDs
		comment = strings.TrimSpace(payload.Comment)
		annotations = payload.Annotations
		confirmL3 = payload.ConfirmL3
	} else {
		req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
		if err := req.ParseForm(); err != nil {
			writeRespondError(w, req, deps, wantsJSON, http.StatusBadRequest, "invalid form payload", nil, nil)
			return
		}
		if csrfToken == "" {
			csrfToken = strings.TrimSpace(req.PostForm.Get("_csrf"))
		}
		pageSHA = strings.TrimSpace(req.PostForm.Get("page_sha256"))
		selectedIDs = req.PostForm["option_id"]
		comment = strings.TrimSpace(req.PostForm.Get("comment"))
		confirmRaw := strings.ToLower(strings.TrimSpace(req.PostForm.Get("confirm_l3")))
		confirmL3 = confirmRaw == "true" || confirmRaw == "on" || confirmRaw == "1"
		returnTo = safeInboxReturnPath(req.PostForm.Get("return_to"))
		inboxReturnTo = safeInboxReturnPath(req.PostForm.Get("inbox_return_to"))
		draft.ReturnTo = inboxReturnTo
		draft.ConfirmL3 = confirmL3
		draft.Comment = comment
		for _, sel := range selectedIDs {
			if s := strings.TrimSpace(sel); s != "" {
				draft.SelectedIDs[s] = true
			}
		}
		if annRaw := strings.TrimSpace(req.PostForm.Get("annotations_json")); annRaw != "" {
			rawAnnotationsJSON = annRaw
		} else {
			fps := req.PostForm["annotation_file_path"]
			lrs := req.PostForm["annotation_line_range"]
			refs := req.PostForm["annotation_requirement_ref"]
			cmts := req.PostForm["annotation_comment"]
			n := max(len(fps), max(len(lrs), max(len(refs), len(cmts))))
			for i := 0; i < n; i++ {
				var a store.ReviewAnnotation
				if i < len(fps) {
					a.FilePath = strings.TrimSpace(fps[i])
				}
				if i < len(lrs) {
					a.LineRange = strings.TrimSpace(lrs[i])
				}
				if i < len(refs) {
					a.RequirementRef = strings.TrimSpace(refs[i])
				}
				if i < len(cmts) {
					a.Comment = strings.TrimSpace(cmts[i])
				}
				if a.FilePath == "" && a.LineRange == "" && a.RequirementRef == "" && a.Comment == "" {
					continue
				}
				if !draft.AnnotationsOpen {
					draft.AnnotationFilePath = a.FilePath
					draft.AnnotationLineRange = a.LineRange
					draft.AnnotationRequirementRef = a.RequirementRef
					draft.AnnotationComment = a.Comment
					draft.AnnotationsOpen = true
				}
				annotations = append(annotations, a)
			}
		}
	}

	if !constantTimeEqual(csrfToken, res.Session.CSRFToken) {
		writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "invalid csrf token", nil, nil)
		return
	}

	unlockPage := lockActionPageRespond(id)
	defer unlockPage()

	page, err := deps.Repo.GetActionPage(req.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeRespondError(w, req, deps, wantsJSON, http.StatusNotFound, "action page not found", nil, nil)
			return
		}
		writeRespondError(w, req, deps, wantsJSON, http.StatusInternalServerError, "internal error", nil, nil)
		return
	}
	if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
		writeRespondError(w, req, deps, wantsJSON, http.StatusNotFound, "action page not found", nil, nil)
		return
	}
	if page.RecipientActorID != "" && res.Actor.ID != page.RecipientActorID && res.Actor.Role != contracts.RoleAdmin {
		writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "Ответить на адресный запрос может только адресат или администратор.", &page, res)
		return
	}

	// Сначала проверяем статус и SHA снимка, чтобы устаревший/повторный запрос всегда давал 409.
	if page.Status != store.ActionPageStatusOpen || page.ContentSHA256 != pageSHA {
		draft.IsStaleSHA = true
		draft.ErrorField = "stale_sha"
		// На случай устаревшего SHA не отражаем потенциально несканированные поля в HTML.
		if deps.Scanner == nil || !scanTextClean(deps.Scanner, draft.Comment) {
			draft.Comment = ""
		}
		if deps.Scanner == nil || !scanTextClean(deps.Scanner, draft.AnnotationFilePath, draft.AnnotationLineRange, draft.AnnotationRequirementRef, draft.AnnotationComment) {
			draft.AnnotationFilePath = ""
			draft.AnnotationLineRange = ""
			draft.AnnotationRequirementRef = ""
			draft.AnnotationComment = ""
			draft.AnnotationsOpen = false
		}
		writeRespondError(w, req, deps, wantsJSON, http.StatusConflict, staleActionPageMessage(page), &page, res, draft)
		return
	}

	if rawAnnotationsJSON != "" {
		if err := json.Unmarshal([]byte(rawAnnotationsJSON), &annotations); err != nil {
			draft.ErrorField = "annotations"
			draft.AnnotationsOpen = true
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Некорректный JSON в annotations_json.", &page, res, draft)
			return
		}
	}
	if (comment != "" || len(annotations) > 0) && !page.AllowComment {
		draft.Comment = ""
		draft.AnnotationFilePath = ""
		draft.AnnotationLineRange = ""
		draft.AnnotationRequirementRef = ""
		draft.AnnotationComment = ""
		draft.AnnotationsOpen = false
		writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Комментарии и замечания отключены на этой странице.", &page, res, draft)
		return
	}
	if comment != "" {
		if deps.Scanner == nil {
			draft.Comment = ""
			writeRespondError(w, req, deps, wantsJSON, http.StatusServiceUnavailable, "scanner unavailable", &page, res, draft)
			return
		}
		if !scanTextClean(deps.Scanner, comment) {
			// Fail-closed: не отражаем отклоненный секрет/PII обратно в HTML.
			draft.Comment = ""
			draft.ErrorField = "comment"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Удалите секреты или персональные данные из комментария.", &page, res, draft)
			return
		}
	}

	if strings.EqualFold(page.GateLevel, store.GateLevelL3) && !confirmL3 {
		// Прежде чем отражать поля черновика, убеждаемся, что замечания не содержат секретов/PII.
		if deps.Scanner == nil || !scanTextClean(deps.Scanner, draft.AnnotationFilePath, draft.AnnotationLineRange, draft.AnnotationRequirementRef, draft.AnnotationComment) {
			draft.AnnotationFilePath = ""
			draft.AnnotationLineRange = ""
			draft.AnnotationRequirementRef = ""
			draft.AnnotationComment = ""
			draft.AnnotationsOpen = false
		}
		draft.ErrorField = "confirm_l3"
		writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Для эскалации L3 требуется явное подтверждение (confirm_l3).", &page, res, draft)
		return
	}

	normAnnotations, annStatus, annMsg, annSecret := validateAndScanAnnotationsDetailed(deps.Scanner, annotations)
	if annStatus != http.StatusOK {
		draft.ErrorField = "annotations"
		draft.AnnotationsOpen = true
		if annSecret || deps.Scanner == nil {
			// Fail-closed: не отражаем отклоненные секреты/PII обратно в HTML.
			draft.AnnotationFilePath = ""
			draft.AnnotationLineRange = ""
			draft.AnnotationRequirementRef = ""
			draft.AnnotationComment = ""
		}
		writeRespondError(w, req, deps, wantsJSON, annStatus, annMsg, &page, res, draft)
		return
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	cleanSelected, selErr := page.ValidateSelection(selectedIDs)
	if selErr != nil {
		draft.ErrorField = "options"
		writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Выберите допустимый вариант ответа.", &page, res, draft)
		return
	}

	// Для governance Decision Pages (proposal_approve / spec_approve) требуем RoleAdmin,
	// строгий режим single-choice и выполняем доменный эффект (включая fail-closed публикацию
	// в OpenViking) ДО перехода страницы в answered.
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	switch page.Kind {
	case store.ActionPageKindProposalApprove:
		if res.Actor.Role != contracts.RoleAdmin {
			writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "Для согласования предложения требуется роль администратора.", &page, res, draft)
			return
		}
		if page.Mode != store.ActionPageModeSingle || len(cleanSelected) != 1 {
			draft.ErrorField = "options"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Для согласования требуется ровно один выбранный вариант.", &page, res, draft)
			return
		}
		switch cleanSelected[0] {
		case "approve":
			if _, status, msg := approveProposalCore(webCtx, deps, res.Actor, page.TargetID, page.TargetSHA256); status != http.StatusOK {
				writeRespondError(w, req, deps, wantsJSON, status, msg, &page, res, draft)
				return
			}
		case "reject":
			if _, status, msg := rejectProposalCore(webCtx, deps, res.Actor, page.TargetID, page.TargetSHA256, comment); status != http.StatusOK {
				writeRespondError(w, req, deps, wantsJSON, status, msg, &page, res, draft)
				return
			}
		default:
			draft.ErrorField = "options"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Недопустимое решение для предложения.", &page, res, draft)
			return
		}
	case store.ActionPageKindSpecApprove:
		if res.Actor.Role != contracts.RoleAdmin {
			writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "Для утверждения спецификации требуется роль администратора.", &page, res, draft)
			return
		}
		if page.Mode != store.ActionPageModeSingle || len(cleanSelected) != 1 {
			draft.ErrorField = "options"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Для утверждения спецификации требуется ровно один выбранный вариант.", &page, res, draft)
			return
		}
		switch cleanSelected[0] {
		case "approve":
			if _, status, msg := approveSpecCore(webCtx, deps, res.Actor, page.TargetID, page.TargetSHA256, page.TargetRevision); status != http.StatusOK {
				if status == http.StatusConflict && !wantsJSON {
					if cur, gErr := deps.Repo.GetSpecBySlug(req.Context(), page.TargetID); gErr == nil && cur != nil {
						msg = fmt.Sprintf("Спецификация обновилась (эта страница для rev %d, актуальная -- rev %d). Откройте актуальную спецификацию, чтобы утвердить новую ревизию.", page.TargetRevision, cur.Revision)
					} else {
						msg = "Ревизия или SHA-256 спецификации устарели. Откройте актуальную спецификацию и повторите согласование."
					}
				}
				writeRespondError(w, req, deps, wantsJSON, status, msg, &page, res, draft)
				return
			}
		case "request_changes":
		default:
			draft.ErrorField = "options"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Недопустимое решение для спецификации.", &page, res, draft)
			return
		}
	}
	evPayload := map[string]any{
		"page_id":            page.ID,
		"task_id":            page.TaskID,
		"actor_id":           res.Actor.ID,
		"created_by":         page.CreatedBy,
		"recipient_actor_id": page.RecipientActorID,
		"audience":           page.Audience,
		"gate_level":         page.GateLevel,
		"annotations_count":  len(normAnnotations),
		"selected_ids":       cleanSelected,
		"page_sha256":        page.ContentSHA256,
		"page_path":          "/p/" + page.ID,
	}
	if page.Audience == store.AudienceRestricted {
		evPayload["visible_actors"] = collectRestrictedAudienceActors(req.Context(), deps.Repo, page.CreatedBy, page.RecipientActorID, page.TaskID)
	}
	ev := contracts.Event{
		Kind:     contracts.EventActionPageResponded,
		EntityID: page.ID,
		Summary:  "Action page " + shortSHA(page.ID) + " answered by " + res.Actor.ID + " (selected=" + strings.Join(cleanSelected, ",") + ")",
		Payload:  evPayload,
	}
	updated, _, err := deps.Repo.RecordActionPageResponseTx(req.Context(), id, pageSHA, store.ActionPageResponse{
		ActorID:     res.Actor.ID,
		ActorName:   actorName,
		SelectedIDs: cleanSelected,
		Comment:     comment,
		Annotations: normAnnotations,
		PageSHA256:  pageSHA,
		RespondedAt: time.Now().UTC(),
	}, &ev)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeRespondError(w, req, deps, wantsJSON, http.StatusNotFound, "action page not found", nil, nil)
		case errors.Is(err, store.ErrConflict):
			if fresh, gErr := deps.Repo.GetActionPage(req.Context(), id); gErr == nil {
				page = fresh
			}
			draft.IsStaleSHA = true
			draft.ErrorField = "stale_sha"
			writeRespondError(w, req, deps, wantsJSON, http.StatusConflict, staleActionPageMessage(page), &page, res, draft)
		case errors.Is(err, store.ErrActionPageInput):
			draft.ErrorField = "options"
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Выберите допустимый вариант ответа.", &page, res, draft)
		default:
			writeRespondError(w, req, deps, wantsJSON, http.StatusInternalServerError, "record response failed", &page, res, draft)
		}
		return
	}

	auditReason := ""
	if updated.Audience != store.AudienceRestricted {
		auditReason = "selected=" + strings.Join(updated.Response.SelectedIDs, ",")
	}
	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "action_page.responded",
		Decision:   "allow",
		Audience:   updated.Audience,
		Reason:     auditReason,
		FilePath:   "/p/" + updated.ID,
		FileSHA256: updated.ContentSHA256,
	}})

	if wantsJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"page":      updated,
			"page_path": "/p/" + updated.ID,
		})
		return
	}
	if returnTo != "" {
		http.Redirect(w, req, returnTo, http.StatusSeeOther)
		return
	}
	if inboxReturnTo != "" {
		http.Redirect(w, req, "/p/"+updated.ID+"?return_to="+url.QueryEscape(inboxReturnTo), http.StatusSeeOther)
		return
	}
	http.Redirect(w, req, "/p/"+updated.ID, http.StatusSeeOther)
}

type actionPageRenderView struct {
	actionPageView
	LatestOpenPagePath  string
	LatestOpenPageTitle string
}

func buildActionPageView(ctx context.Context, deps Dependencies, page store.ActionPage, res *authResult, errMsg string, draft *actionPageDraft) (actionPageRenderView, error) {
	docIntroHTML, docSections, toc, err := splitActionPageDocumentSections(page.BodyMarkdown)
	if err != nil {
		return actionPageRenderView{}, err
	}
	var bodyHTML template.HTML
	if len(docSections) < 2 {
		bodyHTML, toc, err = renderEditorialMarkdown(page.BodyMarkdown)
		if err != nil {
			return actionPageRenderView{}, err
		}
		docIntroHTML = ""
		docSections = nil
	}

	gateLevel := page.GateLevel
	if gateLevel == "" {
		gateLevel = store.GateLevelL2
	}
	actorNames := loadActorNames(ctx, deps.Repo)
	inboxPath := "/inbox"
	returnTo := ""
	if draft != nil && safeInboxReturnPath(draft.ReturnTo) != "" {
		returnTo = safeInboxReturnPath(draft.ReturnTo)
		inboxPath = returnTo
	}
	var actor *store.Actor
	if res != nil {
		actor = res.Actor
	}
	queue := resolveDecisionQueue(ctx, deps.Repo, actor, "action_page", page.ID, returnTo)
	view := actionPageView{
		Shell:              buildNavShellForAuth(ctx, deps.Repo, res),
		TOC:                toc,
		ID:                 page.ID,
		Title:              page.Title,
		Subtitle:           page.Subtitle,
		GateLevel:          gateLevel,
		GateLabel:          gateLevelLabel(gateLevel),
		IsL3:               gateLevel == store.GateLevelL3,
		CreatedBy:          page.CreatedBy,
		CreatedByName:      resolveActorName(actorNames, page.CreatedBy),
		CreatedByBadge:     formatExecutorBadge(page.CreatedByKind, page.CreatedByAgent),
		RecipientActorID:   page.RecipientActorID,
		RecipientName:      resolveActorName(actorNames, page.RecipientActorID),
		AudienceLabel:      audienceLabel(page.Audience),
		IsRestricted:       page.Audience == store.AudienceRestricted,
		RefLabel:           formatRefVersionLabel(page.RequirementRef, page.VersionRef),
		VersionRef:         page.VersionRef,
		CreatedAt:          page.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		BodyHTML:           bodyHTML,
		DocIntroHTML:       docIntroHTML,
		DocSections:        docSections,
		NextQueueURL:       queue.NextURL,
		NextQueueTitle:     queue.NextTitle,
		NextQueueRemaining: queue.Remaining,
		Mode:               page.Mode,
		AllowComment:     page.AllowComment,
		ContentSHA256:    page.ContentSHA256,
		ShortSHA:         shortSHA(page.ContentSHA256),
		Status:           page.Status,
		InboxPath:        inboxPath,
		ReturnTo:         returnTo,
		ErrorMessage:     errMsg,
	}
	if draft != nil {
		view.ErrorField = draft.ErrorField
		view.IsStaleSHA = draft.IsStaleSHA
		view.DraftConfirmL3 = draft.ConfirmL3
		view.DraftComment = draft.Comment
		view.DraftAnnotationFilePath = draft.AnnotationFilePath
		view.DraftAnnotationLineRange = draft.AnnotationLineRange
		view.DraftAnnotationRequirementRef = draft.AnnotationRequirementRef
		view.DraftAnnotationComment = draft.AnnotationComment
		view.DraftAnnotationsOpen = draft.AnnotationsOpen
	}

	if page.Kind == store.ActionPageKindSpecApprove && strings.TrimSpace(page.TargetID) != "" {
		view.SpecPath = "/s/" + url.PathEscape(strings.TrimSpace(page.TargetID))
		if cur, err := deps.Repo.GetSpecBySlug(ctx, page.TargetID); err == nil && cur != nil {
			if page.Status == store.ActionPageStatusOpen && (cur.Revision != page.TargetRevision || cur.CurrentSHA256 != page.TargetSHA256) {
				view.StaleVersion = true
				view.VersionRef = fmt.Sprintf("rev %d", page.TargetRevision)
				view.LatestVersion = fmt.Sprintf("rev %d", cur.Revision)
			}
		}
	}

	if page.TaskID != "" {
		view.ThreadPath = "/t/" + page.TaskID
		if task, err := deps.Repo.GetTask(ctx, page.TaskID); err == nil && task != nil {
			if task.TicketKey != "" {
				view.TaskLabel = task.TicketKey
			} else {
				view.TaskLabel = task.Title
			}
		}
		if wf, err := deps.Repo.ReadWorkflow(ctx, page.TaskID); err == nil {
			latestVer := latestWorkflowVersion(wf)
			if isStaleVersionRef(page.VersionRef, latestVer) {
				view.LatestVersion = latestVer
				view.StaleVersion = true
			} else if !view.StaleVersion {
				view.LatestVersion = latestVer
			}
			if wf.Pending != nil {
				if preview, pErr := decisionBody(page.TaskID, wf); pErr == nil {
					view.ReviewPath = "/r/" + page.TaskID + "?snapshot=" + store.HashBytes([]byte(preview))
				} else {
					view.ReviewPath = "/r/" + page.TaskID
				}
			}
		}
		if page.ParentMessageID != "" {
			if pm, err := deps.Repo.GetTaskMessage(ctx, page.ParentMessageID); err == nil {
				if canAccessTaskMail(ctx, deps.Repo, res.Actor, pm.Audience, pm.AuthorActorID, pm.RecipientActorID, pm.TaskID, actionPageActorIDs(ctx, deps.Repo, pm.ActionPageID)...) {
					view.ParentSummary = pm.AuthorActorID + ": " + truncateSnippet(pm.BodyMarkdown, 140)
					view.ParentPath = "/t/" + page.TaskID + "#msg-" + pm.ID
				}
			}
		}
	}

	labelByID := make(map[string]string, len(page.Options))
	for _, opt := range page.Options {
		labelByID[opt.ID] = opt.Label
		isSel := draft != nil && draft.SelectedIDs[opt.ID]
		view.Options = append(view.Options, actionPageOptionView{
			ID:          opt.ID,
			Label:       opt.Label,
			Description: opt.Description,
			Style:       opt.Style,
			Selected:    isSel,
		})
	}

	for _, src := range page.Sources {
		sv := actionPageSourceView{
			Title:      src.MaterialID,
			MaterialID: src.MaterialID,
			ShortSHA:   shortSHA(src.Version),
			Status:     src.Status,
		}
		if mat, err := deps.Repo.GetMaterial(ctx, src.MaterialID); err == nil && mat != nil &&
			mat.Exposure == contracts.ExposureActive &&
			(mat.Zone == contracts.ZoneConfirmed || mat.Zone == contracts.ZoneTeam) {
			if strings.TrimSpace(mat.Title) != "" {
				sv.Title = mat.Title
			}
			sv.URI = mat.VikingURI
		}
		view.Sources = append(view.Sources, sv)
	}

	if page.Response != nil {
		for _, sel := range page.Response.SelectedIDs {
			if lbl, ok := labelByID[sel]; ok {
				view.SelectedLabels = append(view.SelectedLabels, lbl)
			} else {
				view.SelectedLabels = append(view.SelectedLabels, sel)
			}
		}
		view.ResponseActor = page.Response.ActorName
		if view.ResponseActor == "" {
			view.ResponseActor = page.Response.ActorID
		}
		view.ResponseComment = page.Response.Comment
		for _, a := range page.Response.Annotations {
			view.ResponseAnnotations = append(view.ResponseAnnotations, reviewAnnotationView{
				FilePath:       a.FilePath,
				LineRange:      a.LineRange,
				RequirementRef: a.RequirementRef,
				Comment:        a.Comment,
			})
		}
		view.ResponseTime = page.Response.RespondedAt.UTC().Format("2006-01-02 15:04 UTC")
		view.ResponseSHA = page.Response.PageSHA256
	}
	if page.Status == store.ActionPageStatusClosed {
		view.ClosedBy = page.ClosedBy
		view.ClosedByName = resolveActorName(actorNames, page.ClosedBy)
		view.CloseReason = page.CloseReason
		if page.ClosedAt != nil && !page.ClosedAt.IsZero() {
			view.ClosedAt = page.ClosedAt.UTC().Format("2006-01-02 15:04 UTC")
		}
	}

	if res != nil && res.AuthMode == "cookie" && res.Session != nil {
		view.CSRFToken = res.Session.CSRFToken
		if res.Actor == nil || res.Actor.Role == contracts.RoleViewer {
			view.ReadOnlyReason = "Учетная запись имеет права только на чтение (viewer)."
		} else if (page.Kind == store.ActionPageKindProposalApprove || page.Kind == store.ActionPageKindSpecApprove) && res.Actor.Role != contracts.RoleAdmin {
			view.ReadOnlyReason = "Для согласования требуется роль администратора."
		} else if page.RecipientActorID != "" && res.Actor.ID != page.RecipientActorID && res.Actor.Role != contracts.RoleAdmin {
			view.ReadOnlyReason = "Ответить на адресный запрос может только адресат (" + page.RecipientActorID + ") или администратор."
		} else {
			view.CanRespond = true
		}
	} else {
		view.ReadOnlyReason = "Для отправки решения откройте страницу в браузере через вход по сессии."
	}

	if page.Status == store.ActionPageStatusAnswered {
		view.InitialAnnCount = len(view.ResponseAnnotations)
	} else if page.Status == store.ActionPageStatusOpen && view.AllowComment && view.CanRespond {
		if view.DraftAnnotationFilePath != "" || view.DraftAnnotationLineRange != "" || view.DraftAnnotationRequirementRef != "" || view.DraftAnnotationComment != "" {
			view.InitialAnnCount = 1
		}
	}

	renderView := actionPageRenderView{
		actionPageView: view,
	}
	if view.StaleVersion || view.IsStaleSHA || page.Status == store.ActionPageStatusClosed || errMsg != "" {
		renderView.LatestOpenPagePath, renderView.LatestOpenPageTitle = resolveLatestOpenActionPage(ctx, deps.Repo, actor, page, returnTo)
	}

	return renderView, nil
}

func renderHTML(w http.ResponseWriter, status int, exec func(*bytes.Buffer) error) {
	var buf bytes.Buffer
	if err := exec(&buf); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", actionPageCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
