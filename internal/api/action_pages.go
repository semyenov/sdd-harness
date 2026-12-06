package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	maxActionPageBodyBytes = 128 * 1024
	actionPageCSP          = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

type CreateActionPageInput struct {
	Body struct {
		IdempotencyKey string                   `json:"idempotency_key,omitempty" maxLength:"128"`
		TaskID         string                   `json:"task_id,omitempty"`
		Title          string                   `json:"title" minLength:"1" maxLength:"240"`
		Subtitle       string                   `json:"subtitle,omitempty" maxLength:"300"`
		BodyMarkdown   string                   `json:"body_markdown" minLength:"1"`
		Mode           string                   `json:"mode" enum:"single,multi,confirm"`
		Options        []store.ActionPageOption `json:"options" minItems:"1"`
		Sources        []store.SourceReference  `json:"sources,omitempty"`
		AllowComment   *bool                    `json:"allow_comment,omitempty"`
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

type ListActionPagesInput struct {
	TaskID string `query:"task_id"`
	Status string `query:"status"`
	Limit  int    `query:"limit"`
}

type ListActionPagesOutput struct {
	Body struct {
		Pages []store.ActionPage `json:"pages"`
	}
}

func scanTextClean(scanner *harness.Scanner, fields ...string) bool {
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

		allowComment := true
		if in.Body.AllowComment != nil {
			allowComment = *in.Body.AllowComment
		}
		page := store.ActionPage{
			IdempotencyKey: in.Body.IdempotencyKey,
			TaskID:         in.Body.TaskID,
			CreatedBy:      actor.ID,
			Title:          in.Body.Title,
			Subtitle:       in.Body.Subtitle,
			BodyMarkdown:   in.Body.BodyMarkdown,
			Mode:           in.Body.Mode,
			Options:        in.Body.Options,
			Sources:        in.Body.Sources,
			AllowComment:   allowComment,
		}
		if err := page.Normalize(); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid action page identifiers")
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

		if isNew {
			_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    actor.ID,
				AgentKind:  "api",
				SessionID:  "",
				Phase:      contracts.PhaseSpec,
				HookEvent:  "action_page.created",
				Decision:   "allow",
				Reason:     "mode=" + created.Mode,
				FilePath:   "/p/" + created.ID,
				FileSHA256: created.ContentSHA256,
			}})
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
		p, err := deps.Repo.GetActionPage(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("action page not found")
			}
			return nil, huma.Error500InternalServerError("read action page failed")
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
		pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			TaskID: strings.TrimSpace(in.TaskID),
			Status: strings.TrimSpace(in.Status),
			Limit:  in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list action pages failed")
		}
		if pages == nil {
			pages = []store.ActionPage{}
		}
		out := &ListActionPagesOutput{}
		out.Body.Pages = pages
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
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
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

	view, err := buildActionPageView(req.Context(), deps, page, res, "")
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return actionPageTmpl.Execute(buf, view)
	})
}

func writeRespondError(w http.ResponseWriter, req *http.Request, deps Dependencies, wantsJSON bool, status int, msg string, page *store.ActionPage, res *authResult) {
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
		if view, err := buildActionPageView(req.Context(), deps, *page, res, msg); err == nil {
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
		csrfToken   = strings.TrimSpace(req.Header.Get("X-CSRF-Token"))
		pageSHA     string
		selectedIDs []string
		comment     string
	)

	if strings.HasPrefix(ct, "application/json") {
		var payload struct {
			CSRFToken   string   `json:"csrf_token"`
			PageSHA256  string   `json:"page_sha256"`
			SelectedIDs []string `json:"selected_ids"`
			Comment     string   `json:"comment"`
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
	}

	if !constantTimeEqual(csrfToken, res.Session.CSRFToken) {
		writeRespondError(w, req, deps, wantsJSON, http.StatusForbidden, "invalid csrf token", nil, nil)
		return
	}

	page, err := deps.Repo.GetActionPage(req.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeRespondError(w, req, deps, wantsJSON, http.StatusNotFound, "action page not found", nil, nil)
			return
		}
		writeRespondError(w, req, deps, wantsJSON, http.StatusInternalServerError, "internal error", nil, nil)
		return
	}

	// Сначала проверяем статус и SHA снимка, чтобы устаревший/повторный запрос всегда давал 409.
	if page.Status != store.ActionPageStatusOpen || page.ContentSHA256 != pageSHA {
		writeRespondError(w, req, deps, wantsJSON, http.StatusConflict, "Страница уже закрыта или изменился SHA снимка.", &page, res)
		return
	}

	if comment != "" {
		if !page.AllowComment {
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Комментарии отключены на этой странице.", &page, res)
			return
		}
		if deps.Scanner == nil {
			writeRespondError(w, req, deps, wantsJSON, http.StatusServiceUnavailable, "scanner unavailable", &page, res)
			return
		}
		if !scanTextClean(deps.Scanner, comment) {
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Удалите секреты или персональные данные из комментария.", &page, res)
			return
		}
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	updated, err := deps.Repo.RecordActionPageResponse(req.Context(), id, pageSHA, store.ActionPageResponse{
		ActorID:     res.Actor.ID,
		ActorName:   actorName,
		SelectedIDs: selectedIDs,
		Comment:     comment,
		PageSHA256:  pageSHA,
		RespondedAt: time.Now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeRespondError(w, req, deps, wantsJSON, http.StatusNotFound, "action page not found", nil, nil)
		case errors.Is(err, store.ErrConflict):
			writeRespondError(w, req, deps, wantsJSON, http.StatusConflict, "Страница уже закрыта или изменился SHA снимка.", &page, res)
		case errors.Is(err, store.ErrActionPageInput):
			writeRespondError(w, req, deps, wantsJSON, http.StatusUnprocessableEntity, "Выберите допустимый вариант ответа.", &page, res)
		default:
			writeRespondError(w, req, deps, wantsJSON, http.StatusInternalServerError, "record response failed", &page, res)
		}
		return
	}

	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "action_page.responded",
		Decision:   "allow",
		Reason:     "selected=" + strings.Join(updated.Response.SelectedIDs, ","),
		FilePath:   "/p/" + updated.ID,
		FileSHA256: updated.ContentSHA256,
	}})

	_, _ = deps.Repo.AppendEvent(req.Context(), contracts.Event{
		Kind:     contracts.EventActionPageResponded,
		EntityID: updated.ID,
		Summary:  "Action page " + shortSHA(updated.ID) + " answered by " + updated.Response.ActorID + " (selected=" + strings.Join(updated.Response.SelectedIDs, ",") + ")",
		Payload: map[string]any{
			"page_id":      updated.ID,
			"task_id":      updated.TaskID,
			"actor_id":     updated.Response.ActorID,
			"selected_ids": updated.Response.SelectedIDs,
			"page_sha256":  updated.ContentSHA256,
			"page_path":    "/p/" + updated.ID,
		},
	})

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
	http.Redirect(w, req, "/p/"+updated.ID, http.StatusSeeOther)
}

func buildActionPageView(ctx context.Context, deps Dependencies, page store.ActionPage, res *authResult, errMsg string) (actionPageView, error) {
	bodyHTML, err := renderSafeMarkdown(page.BodyMarkdown)
	if err != nil {
		return actionPageView{}, err
	}

	view := actionPageView{
		ID:            page.ID,
		Title:         page.Title,
		Subtitle:      page.Subtitle,
		CreatedBy:     page.CreatedBy,
		CreatedAt:     page.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		BodyHTML:      bodyHTML,
		Mode:          page.Mode,
		AllowComment:  page.AllowComment,
		ContentSHA256: page.ContentSHA256,
		ShortSHA:      shortSHA(page.ContentSHA256),
		Status:        page.Status,
		ErrorMessage:  errMsg,
	}

	if page.TaskID != "" {
		if task, err := deps.Repo.GetTask(ctx, page.TaskID); err == nil && task != nil {
			if task.TicketKey != "" {
				view.TaskLabel = task.TicketKey
			} else {
				view.TaskLabel = task.Title
			}
		}
	}

	labelByID := make(map[string]string, len(page.Options))
	for _, opt := range page.Options {
		labelByID[opt.ID] = opt.Label
		view.Options = append(view.Options, actionPageOptionView{
			ID:          opt.ID,
			Label:       opt.Label,
			Description: opt.Description,
			Style:       opt.Style,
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
		view.ResponseTime = page.Response.RespondedAt.UTC().Format("2006-01-02 15:04 UTC")
		view.ResponseSHA = page.Response.PageSHA256
	}

	if res != nil && res.AuthMode == "cookie" && res.Session != nil {
		view.CSRFToken = res.Session.CSRFToken
		if res.Actor != nil && res.Actor.Role != contracts.RoleViewer {
			view.CanRespond = true
		} else {
			view.ReadOnlyReason = "Учетная запись имеет права только на чтение (viewer)."
		}
	} else {
		view.ReadOnlyReason = "Для отправки решения откройте страницу в браузере через вход по сессии."
	}

	return view, nil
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
