package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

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
			renderTempl(w, req.Context(), status, views.ActionPage(toViewActionPageData(view), uiAssets.viewPaths()))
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
			for i := range n {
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
	canonicalPagePath := resolveActionPageCanonicalURLWithFallback(req.Context(), deps.Repo, page)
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
		"page_path":          canonicalPagePath,
		"web_url":            canonicalPagePath,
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
	updatedPagePath := resolveActionPageCanonicalURLWithFallback(req.Context(), deps.Repo, updated)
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
		FilePath:   updatedPagePath,
		FileSHA256: updated.ContentSHA256,
	}})

	if wantsJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"page":      updated,
			"page_path": updatedPagePath,
		})
		return
	}
	if returnTo != "" {
		http.Redirect(w, req, returnTo, http.StatusSeeOther)
		return
	}
	if inboxReturnTo != "" {
		http.Redirect(w, req, updatedPagePath+"?return_to="+url.QueryEscape(inboxReturnTo), http.StatusSeeOther)
		return
	}
	http.Redirect(w, req, updatedPagePath, http.StatusSeeOther)
}
