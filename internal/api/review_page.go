package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

var reSnapshotSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func registerReviewPageRoute(r chi.Router, deps Dependencies) {
	handler := func(w http.ResponseWriter, req *http.Request) {
		handleGetReviewPageHTML(w, req, deps)
	}
	r.Get("/reviews/{id}", handler)
	r.Get("/review/{id}", handler)
}

func handleGetReviewPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	// Аутентификация ДО чтения из БД — исключаем existence oracle по UUID задачи.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	rawParam := strings.TrimSpace(chi.URLParam(req, "id"))
	if _, vErr := contracts.ValidateURLLeafIdentifier(rawParam); vErr != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница согласования не найдена или недоступна.")
		return
	}

	var task *contracts.Task
	if parsed, pErr := uuid.Parse(rawParam); pErr == nil {
		task, err = deps.Repo.GetTask(req.Context(), parsed.String())
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Страница согласования не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
	} else {
		allTasks, lErr := deps.Repo.ListTasks(req.Context(), store.TaskFilter{Limit: 1000})
		if lErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		var matches []contracts.Task
		for _, t := range allTasks {
			if strings.TrimSpace(t.TicketKey) != "" && strings.EqualFold(strings.TrimSpace(t.TicketKey), rawParam) {
				matches = append(matches, t)
			}
		}
		switch len(matches) {
		case 0:
			renderErrorPage(w, req, deps, http.StatusNotFound, "Страница согласования не найдена или недоступна.")
			return
		case 1:
			t := matches[0]
			task = &t
		default:
			candidates := make([]views.DisambiguationCandidate, 0, len(matches))
			for _, t := range matches {
				proj := resolveTaskProjectKey(req.Context(), deps.Repo, &t)
				canon, cErr := resolveReviewCanonicalURL(req.Context(), deps.Repo, &t)
				if cErr != nil || canon == "" {
					canon = "/reviews/" + t.ID
				}
				canon = buildRedirectLocation(canon, req.URL.Query())
				candidates = append(candidates, views.DisambiguationCandidate{
					EntityLabel:  "Согласование",
					ProjectID:    proj,
					Title:        firstNonEmpty(strings.TrimSpace(t.Title), t.TicketKey, t.ID),
					StatusLabel:  taskStatusLabel(t.Status),
					CanonicalURL: canon,
				})
			}
			renderDisambiguation(
				w, req, deps, res,
				"Выберите страницу согласования",
				"Найдено несколько задач с таким ключом в разных проектах. Выберите нужную задачу.",
				rawParam,
				candidates,
			)
			return
		}
	}

	if canonical, cErr := resolveReviewCanonicalURL(req.Context(), deps.Repo, task); cErr == nil && canonical != "" {
		writeCanonicalRedirect(w, req, canonical)
		return
	}
	renderReviewPageHTML(w, req, deps, res, task)
}

func renderReviewPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, task *contracts.Task) {
	id := task.ID

	snapshot := strings.TrimSpace(req.URL.Query().Get("snapshot"))
	returnTo := safeInboxReturnPath(req.URL.Query().Get("return_to"))
	inboxPath := "/inbox"
	if returnTo != "" {
		inboxPath = returnTo
	}
	queue := resolveDecisionQueue(req.Context(), deps.Repo, res.Actor, "review", id, returnTo, resolveActiveRepo(req))
	title := strings.TrimSpace(task.Title)
	if task.TicketKey != "" {
		title = task.TicketKey + " · " + title
	}
	shell := buildNavShellForRequest(req.Context(), deps.Repo, res, req)
	shell.BreadcrumbTitle = taskDisplayLabel(task)
	if shell.BreadcrumbTitle == "" {
		shell.BreadcrumbTitle = shortSHA(id)
	}
	shell.BreadcrumbSubtitle = strings.TrimSpace(task.Title)
	shell.BreadcrumbStatus = "Согласование"
	shell.BreadcrumbTone = "warn"
	reviewBasePath := resolveReviewCanonicalURLWithFallback(req.Context(), deps.Repo, task, id)
	canonicalReviewPath := reviewBasePath
	if reSnapshotSHA256.MatchString(snapshot) {
		canonicalReviewPath = reviewBasePath + "?snapshot=" + snapshot
	}
	view := reviewPageView{
		Shell:              shell,
		TaskID:             id,
		TaskPath:           resolveTaskCanonicalURLWithFallback(req.Context(), deps.Repo, task),
		CanonicalPath:      canonicalReviewPath,
		Snapshot:           snapshot,
		Title:              title,
		Description:        task.Description,
		StatusBadge:        "Согласование",
		ReturnTo:           returnTo,
		InboxPath:          inboxPath,
		NextQueueURL:       queue.NextURL,
		NextQueueTitle:     queue.NextTitle,
		NextQueueRemaining: queue.Remaining,
	}
	if res.Actor != nil {
		view.ReviewerID = res.Actor.ID
		view.ReviewerName = res.Actor.Name
		if view.ReviewerName == "" {
			view.ReviewerName = res.Actor.ID
		}
	}
	if res.Session != nil {
		view.CSRFToken = res.Session.CSRFToken
	}

	if !reSnapshotSHA256.MatchString(snapshot) {
		view.ErrorMessage = "Ссылка на решение неполная: ожидается 64-символьный SHA-256 снимка в параметре snapshot."
		syncReviewBreadcrumb(&view)
		renderTempl(w, req.Context(), http.StatusBadRequest, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
		return
	}

	wf, err := deps.Repo.ReadWorkflow(req.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "read workflow failed", http.StatusInternalServerError)
		return
	}
	view.Revision = wf.Revision

	// Сначала проверяем уже записанные решения в истории событий (даже если открыт новый pending-запрос).
	for _, ev := range wf.Events {
		if ev.DecisionID == "chat/"+snapshot {
			view.StatusBadge = "Решение записано"
			switch ev.Operation {
			case "approve":
				view.ClosedReceipt = "Версия утверждена · Ревизия " + formatInt64(ev.Revision)
			case "accept":
				view.ClosedReceipt = "Сдача " + ev.SubmissionID + " принята · Ревизия " + formatInt64(ev.Revision)
			case "return":
				view.ClosedReceipt = "Сдача " + ev.SubmissionID + " возвращена: " + ev.Reason + " · Ревизия " + formatInt64(ev.Revision)
			default:
				view.ClosedReceipt = "Решение записано · Ревизия " + formatInt64(ev.Revision)
			}
			for _, a := range ev.Annotations {
				view.RecordedAnnotations = append(view.RecordedAnnotations, reviewAnnotationView{
					FilePath:       a.FilePath,
					LineRange:      a.LineRange,
					RequirementRef: a.RequirementRef,
					Comment:        a.Comment,
				})
			}
			syncReviewBreadcrumb(&view)
			renderTempl(w, req.Context(), http.StatusOK, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
			return
		}
	}

	body, err := decisionBody(id, wf)
	if err != nil {
		if !errors.Is(err, store.ErrConflict) {
			http.Error(w, "decision preview failed", http.StatusInternalServerError)
			return
		}
		if wf.Draft != "" {
			if spec, ok := wf.Versions[wf.Draft]; ok {
				if wf.Approved == wf.Draft {
					view.StatusBadge = "Версия утверждена"
				} else {
					view.StatusBadge = "Текущий черновик · прежний запрос закрыт"
				}
				view.ClosedNotice = "Запрос по этой ссылке закрыт. Ниже показан актуальный снимок спецификации задачи."
				view.ActionLabel = "Спецификация задачи"
				view.VersionSHA = wf.Draft
				populateSpecDetails(&view, spec, nil)
				raw, _ := json.MarshalIndent(spec, "", "  ")
				view.RawSnapshotText = string(raw)
				syncReviewBreadcrumb(&view)
				renderTempl(w, req.Context(), http.StatusOK, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
				return
			}
		}
		view.ErrorMessage = "Запрос закрыт. Решение для этой ссылки не зарегистрировано."
		syncReviewBreadcrumb(&view)
		renderTempl(w, req.Context(), http.StatusOK, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
		return
	}

	// Не раскрываем тело нового pending-снимка при несовпадении SHA.
	actualSHA := store.HashBytes([]byte(body))
	if actualSHA != snapshot {
		view.ErrorMessage = "Версия изменилась. Попросите агента открыть актуальное решение."
		syncReviewBreadcrumb(&view)
		renderTempl(w, req.Context(), http.StatusOK, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
		return
	}

	view.RawSnapshotText = body
	populateReviewPreview(&view, wf)

	switch {
	case res.Actor == nil || wf.Pending == nil || wf.Pending.Reviewer != res.Actor.ID:
		view.ErrorMessage = "Это решение назначено другому принимающему."
	case res.Actor.Role != contracts.RoleAdmin:
		view.ErrorMessage = "Для подтверждения решения требуется роль администратора."
	case res.AuthMode != "cookie" || res.Session == nil:
		view.ErrorMessage = "Для подтверждения откройте страницу в браузере с активной cookie-сессией."
	default:
		view.CanSign = true
		view.ReviewerPublicKey = deps.WorkflowReviewerKeys[wf.Pending.Reviewer]
	}

	syncReviewBreadcrumb(&view)
	renderTempl(w, req.Context(), http.StatusOK, views.ReviewPage(toViewReviewPageData(view), uiAssets.viewPaths()))
}

func toViewReviewPageData(v reviewPageView) views.ReviewPageData {
	annotations := make([]views.ReviewAnnotation, 0, len(v.RecordedAnnotations))
	for _, a := range v.RecordedAnnotations {
		annotations = append(annotations, views.ReviewAnnotation{
			FilePath:       a.FilePath,
			LineRange:      a.LineRange,
			RequirementRef: a.RequirementRef,
			Comment:        a.Comment,
		})
	}
	reqs := make([]views.ReviewReqDiff, 0, len(v.Requirements))
	for _, r := range v.Requirements {
		reqs = append(reqs, views.ReviewReqDiff{
			Key:        r.Key,
			Text:       r.Text,
			Status:     r.Status,
			StatusKind: r.StatusKind,
			Editorial:  r.Editorial,
			Prev:       r.Prev,
		})
	}
	questions := make([]views.ReviewQuestion, 0, len(v.Questions))
	for _, q := range v.Questions {
		questions = append(questions, views.ReviewQuestion{
			Text:         q.Text,
			Requirements: q.Requirements,
			StatusText:   q.StatusText,
		})
	}
	sources := make([]views.ReviewSource, 0, len(v.Sources))
	for _, s := range v.Sources {
		sources = append(sources, views.ReviewSource{
			MaterialID: s.MaterialID,
			Version:    s.Version,
			Status:     s.Status,
		})
	}
	return views.ReviewPageData{
		Shell:               toViewNavShell(v.Shell),
		TaskID:              v.TaskID,
		TaskPath:            v.TaskPath,
		CanonicalPath:       v.CanonicalPath,
		Snapshot:            v.Snapshot,
		Title:               v.Title,
		Description:         v.Description,
		StatusBadge:         v.StatusBadge,
		ReturnTo:            v.ReturnTo,
		InboxPath:           v.InboxPath,
		NextQueueURL:        v.NextQueueURL,
		NextQueueTitle:      v.NextQueueTitle,
		NextQueueRemaining:  v.NextQueueRemaining,
		Revision:            v.Revision,
		ActionLabel:         v.ActionLabel,
		EffectText:          v.EffectText,
		VersionSHA:          v.VersionSHA,
		ReviewerID:          v.ReviewerID,
		ReviewerName:        v.ReviewerName,
		ReviewerPublicKey:   v.ReviewerPublicKey,
		CanSign:             v.CanSign,
		CSRFToken:           v.CSRFToken,
		ClosedReceipt:       v.ClosedReceipt,
		ClosedNotice:        v.ClosedNotice,
		RecordedAnnotations: annotations,
		ErrorMessage:        v.ErrorMessage,
		Requirements:        reqs,
		Questions:           questions,
		Sources:             sources,
		HasSpec:             v.HasSpec,
		SubmissionID:        v.SubmissionID,
		SubmissionActor:     v.SubmissionActor,
		SubmissionCoverage:  v.SubmissionCoverage,
		AssignmentID:        v.AssignmentID,
		AssignmentAssignee:  v.AssignmentAssignee,
		AssignmentReqs:      v.AssignmentReqs,
		AssignmentOutcome:   v.AssignmentOutcome,
		AssignmentCrit:      v.AssignmentCrit,
		SubmissionResult:    v.SubmissionResult,
		SubmissionCheck:     v.SubmissionCheck,
		ReturnReason:        v.ReturnReason,
		RawSnapshotText:     v.RawSnapshotText,
	}
}

func syncReviewBreadcrumb(view *reviewPageView) {
	view.Shell.BreadcrumbStatus = view.StatusBadge
	switch {
	case view.ErrorMessage != "":
		view.Shell.BreadcrumbTone = "danger"
	case view.ClosedReceipt != "" || view.StatusBadge == "Версия утверждена":
		view.Shell.BreadcrumbTone = "ok"
	case view.CanSign || view.ClosedNotice != "":
		view.Shell.BreadcrumbTone = "warn"
	default:
		view.Shell.BreadcrumbTone = "accent"
	}
}

func populateReviewPreview(view *reviewPageView, wf store.Workflow) {
	if wf.Pending == nil {
		return
	}
	view.VersionSHA = wf.Pending.Version
	switch wf.Pending.Action {
	case "approve":
		view.ActionLabel = "Утверждение версии спецификации"
		view.EffectText = "После подтверждения эта версия станет утвержденной. По ее требованиям можно будет выдавать поручения."
		spec := wf.Versions[wf.Pending.Version]
		prev := wf.Versions[wf.Approved].Requirements
		populateSpecDetails(view, spec, prev)
	case "accept":
		view.ActionLabel = "Приемка сдачи поручения"
		view.EffectText = "После подтверждения показанная сдача будет принята по указанному критерию."
		populateAssignmentSubmission(view, wf)
	case "return":
		view.ActionLabel = "Возврат сдачи на доработку"
		view.EffectText = "После подтверждения эта сдача вернется исполнителю на доработку."
		view.ReturnReason = wf.Pending.Reason
		populateAssignmentSubmission(view, wf)
	}
}

func populateSpecDetails(view *reviewPageView, spec store.WorkflowVersion, prev map[string]string) {
	view.HasSpec = true
	view.Requirements = buildRequirementDiffViews(spec.Requirements, prev, spec.Editorial)
	for _, q := range spec.Questions {
		statusText := q.Resolution
		if strings.TrimSpace(statusText) == "" {
			if q.Blocking {
				statusText = "Требуется для реализации"
			} else {
				statusText = "Нужно уточнить"
			}
		}
		view.Questions = append(view.Questions, reviewQuestionView{
			Text:         q.Text,
			Requirements: strings.Join(q.Requirements, ", "),
			StatusText:   statusText,
		})
	}
	for _, s := range spec.Sources {
		view.Sources = append(view.Sources, reviewSourceView{
			MaterialID: s.MaterialID,
			Version:    shortSHA(s.Version),
			Status:     s.Status,
		})
	}
}

func populateAssignmentSubmission(view *reviewPageView, wf store.Workflow) {
	a := wf.Assignments[wf.Pending.Assignment]
	view.AssignmentID = a.ID
	view.AssignmentAssignee = a.Assignee
	view.AssignmentReqs = strings.Join(a.Requirements, ", ")
	view.AssignmentOutcome = a.Outcome
	view.AssignmentCrit = a.Criterion
	if sub, ok := wf.Submissions[wf.Pending.SubmissionID]; ok {
		view.SubmissionID = sub.ID
		view.SubmissionActor = sub.Actor
		view.SubmissionResult = sub.Result
		view.SubmissionCheck = sub.Check
		if len(sub.Coverage) > 0 {
			keys := make([]string, 0, len(sub.Coverage))
			for k := range sub.Coverage {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, fmt.Sprintf("%s (ред. %d)", k, sub.Coverage[k]))
			}
			view.SubmissionCoverage = strings.Join(parts, ", ")
		}
	}
}

func buildRequirementDiffViews(curr, prev map[string]string, editorial []string) []reviewReqDiffView {
	keysMap := make(map[string]struct{}, len(curr)+len(prev))
	for k := range curr {
		keysMap[k] = struct{}{}
	}
	for k := range prev {
		keysMap[k] = struct{}{}
	}
	keys := make([]string, 0, len(keysMap))
	for k := range keysMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]reviewReqDiffView, 0, len(keys))
	for _, k := range keys {
		cText, inCurr := curr[k]
		pText, inPrev := prev[k]
		isEd := slices.Contains(editorial, k)
		switch {
		case inCurr && !inPrev:
			status := "добавлено"
			statusKind := "added"
			if len(prev) == 0 {
				status = "требование"
				statusKind = "initial"
			}
			out = append(out, reviewReqDiffView{Key: k, Text: cText, Status: status, StatusKind: statusKind, Editorial: isEd})
		case !inCurr && inPrev:
			out = append(out, reviewReqDiffView{Key: k, Text: pText, Status: "удалено", StatusKind: "removed"})
		case cText != pText:
			out = append(out, reviewReqDiffView{Key: k, Text: cText, Status: "изменено", StatusKind: "changed", Editorial: isEd, Prev: pText})
		default:
			out = append(out, reviewReqDiffView{Key: k, Text: cText, Status: "без изменений", StatusKind: "unchanged", Editorial: isEd})
		}
	}
	return out
}

func formatInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
