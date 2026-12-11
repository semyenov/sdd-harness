package api

import (
	"github.com/sdd-harness/sdd-harness/internal/web"

	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func handleGetActionPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	// Аутентификация ДО чтения из БД -- исключаем existence oracle по UUID.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
		return
	}
	id := parsed.String()

	page, err := deps.Repo.GetActionPage(req.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
		return
	}
	if canonical, cErr := resolveActionPageCanonicalURL(req.Context(), deps.Repo, page); cErr == nil && canonical != "" {
		writeCanonicalRedirect(w, req, canonical)
		return
	}
	renderActionPageHTML(w, req, deps, res, page)
}

func renderActionPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, page store.ActionPage) {
	returnTo := safeInboxReturnPath(req.URL.Query().Get("return_to"))
	var draft *actionPageDraft
	if returnTo != "" {
		draft = &actionPageDraft{ReturnTo: returnTo}
	}
	view, err := buildActionPageView(withActiveRepo(req.Context(), resolveActiveRepo(req)), deps, page, res, "", draft)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	renderTempl(w, req.Context(), http.StatusOK, views.ActionPage(toViewActionPageData(view), uiAssets.viewPaths()))
}

func toViewActionPageData(v actionPageRenderView) views.ActionPageData {
	docSections := make([]views.ActionPageDocSection, 0, len(v.DocSections))
	for _, s := range v.DocSections {
		docSections = append(docSections, views.ActionPageDocSection{
			ID:       s.ID,
			Label:    s.Label,
			BodyHTML: string(s.BodyHTML),
		})
	}
	options := make([]views.ActionPageOption, 0, len(v.Options))
	for _, o := range v.Options {
		options = append(options, views.ActionPageOption{
			ID:          o.ID,
			Label:       o.Label,
			Description: o.Description,
			Style:       o.Style,
			Selected:    o.Selected,
		})
	}
	sources := make([]views.ActionPageSource, 0, len(v.Sources))
	for _, s := range v.Sources {
		sources = append(sources, views.ActionPageSource{
			Title:      s.Title,
			URI:        s.URI,
			MaterialID: s.MaterialID,
			ShortSHA:   s.ShortSHA,
			Status:     s.Status,
		})
	}
	annotations := make([]views.ReviewAnnotation, 0, len(v.ResponseAnnotations))
	for _, a := range v.ResponseAnnotations {
		annotations = append(annotations, views.ReviewAnnotation{
			FilePath:       a.FilePath,
			LineRange:      a.LineRange,
			RequirementRef: a.RequirementRef,
			Comment:        a.Comment,
		})
	}
	return views.ActionPageData{
		Shell:                         toViewNavShell(v.Shell),
		TOC:                           v.TOC,
		ID:                            v.ID,
		Title:                         v.Title,
		Subtitle:                      v.Subtitle,
		GateLevel:                     v.GateLevel,
		GateLabel:                     v.GateLabel,
		IsL3:                          v.IsL3,
		CreatedBy:                     v.CreatedBy,
		CreatedByName:                 v.CreatedByName,
		CreatedByBadge:                v.CreatedByBadge,
		RecipientActorID:              v.RecipientActorID,
		RecipientName:                 v.RecipientName,
		AudienceLabel:                 v.AudienceLabel,
		IsRestricted:                  v.IsRestricted,
		RefLabel:                      v.RefLabel,
		VersionRef:                    v.VersionRef,
		LatestVersion:                 v.LatestVersion,
		StaleVersion:                  v.StaleVersion,
		InboxPath:                     v.InboxPath,
		ReturnTo:                      v.ReturnTo,
		ThreadPath:                    v.ThreadPath,
		ReviewPath:                    v.ReviewPath,
		SpecPath:                      v.SpecPath,
		ParentSummary:                 v.ParentSummary,
		ParentPath:                    v.ParentPath,
		CreatedAt:                     v.CreatedAt,
		TaskLabel:                     v.TaskLabel,
		BodyHTML:                      string(v.BodyHTML),
		DocIntroHTML:                  string(v.DocIntroHTML),
		DocSections:                   docSections,
		NextQueueURL:                  v.NextQueueURL,
		NextQueueTitle:                v.NextQueueTitle,
		NextQueueRemaining:            v.NextQueueRemaining,
		InitialAnnCount:               v.InitialAnnCount,
		Mode:                          v.Mode,
		Options:                       options,
		Sources:                       sources,
		AllowComment:                  v.AllowComment,
		ContentSHA256:                 v.ContentSHA256,
		ShortSHA:                      v.ShortSHA,
		Status:                        v.Status,
		CSRFToken:                     v.CSRFToken,
		CanRespond:                    v.CanRespond,
		ReadOnlyReason:                v.ReadOnlyReason,
		SelectedLabels:                v.SelectedLabels,
		ResponseActor:                 v.ResponseActor,
		ResponseComment:               v.ResponseComment,
		ResponseAnnotations:           annotations,
		ResponseTime:                  v.ResponseTime,
		ResponseSHA:                   v.ResponseSHA,
		ClosedBy:                      v.ClosedBy,
		ClosedByName:                  v.ClosedByName,
		CloseReason:                   v.CloseReason,
		ClosedAt:                      v.ClosedAt,
		ErrorMessage:                  v.ErrorMessage,
		ErrorField:                    v.ErrorField,
		IsStaleSHA:                    v.IsStaleSHA,
		DraftConfirmL3:                v.DraftConfirmL3,
		DraftComment:                  v.DraftComment,
		DraftAnnotationFilePath:       v.DraftAnnotationFilePath,
		DraftAnnotationLineRange:      v.DraftAnnotationLineRange,
		DraftAnnotationRequirementRef: v.DraftAnnotationRequirementRef,
		DraftAnnotationComment:        v.DraftAnnotationComment,
		DraftAnnotationsOpen:          v.DraftAnnotationsOpen,
		LatestOpenPagePath:            v.LatestOpenPagePath,
		LatestOpenPageTitle:           v.LatestOpenPageTitle,
		CanonicalPath:                 v.CanonicalPath,
	}
}

type actionPageRenderView struct {
	actionPageView
	LatestOpenPagePath  string
	LatestOpenPageTitle string
}

func buildActionPageView(ctx context.Context, deps Dependencies, page store.ActionPage, res *authResult, errMsg string, draft *actionPageDraft) (actionPageRenderView, error) {
	docIntroHTML, docSections, toc, err := splitActionPageDocumentSections(page.BodyMarkdown, page.Title)
	if err != nil {
		return actionPageRenderView{}, err
	}
	var bodyHTML template.HTML
	if len(docSections) < 2 {
		bodyHTML, toc, err = web.RenderEditorialDocument(page.BodyMarkdown, make(map[string]bool), page.Title)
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
	queue := resolveDecisionQueue(ctx, deps.Repo, actor, "action_page", page.ID, returnTo, activeRepoFromCtx(ctx))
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
		AllowComment:       page.AllowComment,
		ContentSHA256:      page.ContentSHA256,
		ShortSHA:           shortSHA(page.ContentSHA256),
		Status:             page.Status,
		InboxPath:          inboxPath,
		ReturnTo:           returnTo,
		ErrorMessage:       errMsg,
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

	view.CanonicalPath = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, page)
	if page.Kind == store.ActionPageKindSpecApprove && strings.TrimSpace(page.TargetID) != "" {
		view.SpecPath = safeFlatEntityPath("/specs/", page.TargetID, "/specs")
		if cur, err := deps.Repo.GetSpecBySlug(ctx, page.TargetID); err == nil && cur != nil {
			view.SpecPath = resolveSpecCanonicalURLWithFallback(ctx, deps.Repo, cur)
			if page.Status == store.ActionPageStatusOpen && (cur.Revision != page.TargetRevision || cur.CurrentSHA256 != page.TargetSHA256) {
				view.StaleVersion = true
				view.VersionRef = fmt.Sprintf("rev %d", page.TargetRevision)
				view.LatestVersion = fmt.Sprintf("rev %d", cur.Revision)
			}
		}
	}

	if page.TaskID != "" {
		var task *contracts.Task
		if loaded, err := deps.Repo.GetTask(ctx, page.TaskID); err == nil && loaded != nil {
			task = loaded
			if task.TicketKey != "" {
				view.TaskLabel = task.TicketKey
			} else {
				view.TaskLabel = task.Title
			}
		}
		view.ThreadPath = resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task)
		if task == nil {
			view.ThreadPath = safeFlatEntityPath("/tasks/", page.TaskID, "/tasks")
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
				reviewBase := resolveReviewCanonicalURLWithFallback(ctx, deps.Repo, task, page.TaskID)
				if preview, pErr := decisionBody(page.TaskID, wf); pErr == nil {
					view.ReviewPath = reviewBase + "?snapshot=" + store.HashBytes([]byte(preview))
				} else {
					view.ReviewPath = reviewBase
				}
			}
		}
		if page.ParentMessageID != "" {
			if pm, err := deps.Repo.GetTaskMessage(ctx, page.ParentMessageID); err == nil {
				if canAccessTaskMail(ctx, deps.Repo, res.Actor, pm.Audience, pm.AuthorActorID, pm.RecipientActorID, pm.TaskID, actionPageActorIDs(ctx, deps.Repo, pm.ActionPageID)...) {
					view.ParentSummary = pm.AuthorActorID + ": " + truncateSnippet(pm.BodyMarkdown, 140)
					view.ParentPath = resolveTaskAnchorURLWithFallback(ctx, deps.Repo, task, page.TaskID, "msg-", pm.ID)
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

	switch {
	case view.TaskLabel != "":
		view.Shell.BreadcrumbTitle = view.TaskLabel
	case page.Kind == store.ActionPageKindSpecApprove && strings.TrimSpace(page.TargetID) != "":
		view.Shell.BreadcrumbTitle = strings.TrimSpace(page.TargetID)
	default:
		view.Shell.BreadcrumbTitle = shortSHA(page.ID)
	}
	view.Shell.BreadcrumbSubtitle = page.Title
	switch page.Status {
	case store.ActionPageStatusAnswered:
		view.Shell.BreadcrumbStatus = "Ответ записан"
		view.Shell.BreadcrumbTone = "ok"
	case store.ActionPageStatusClosed:
		view.Shell.BreadcrumbStatus = "Закрыт"
		view.Shell.BreadcrumbTone = ""
	default:
		view.Shell.BreadcrumbStatus = "Ожидает решения"
		if gateLevel == store.GateLevelL3 {
			view.Shell.BreadcrumbTone = "danger"
		} else {
			view.Shell.BreadcrumbTone = "warn"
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
