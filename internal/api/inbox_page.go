package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

func registerInboxAndThreadHTMLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, req, "/inbox", http.StatusFound)
	})
	r.Get("/inbox", func(w http.ResponseWriter, req *http.Request) {
		handleGetInboxHTML(w, req, deps)
	})
	r.Get("/tasks", func(w http.ResponseWriter, req *http.Request) {
		handleGetTasksHTML(w, req, deps)
	})
	r.Get("/specs", func(w http.ResponseWriter, req *http.Request) {
		handleGetSpecsHTML(w, req, deps)
	})
	r.Post("/specs/maintainers", func(w http.ResponseWriter, req *http.Request) {
		handleUpsertMaintainerHTML(w, req, deps)
	})
	r.Post("/specs/maintainers/delete", func(w http.ResponseWriter, req *http.Request) {
		handleDeleteMaintainerHTML(w, req, deps)
	})
	r.Get("/events", func(w http.ResponseWriter, req *http.Request) {
		handleGetEventsHTML(w, req, deps)
	})
	r.Get("/s/{slug}", func(w http.ResponseWriter, req *http.Request) {
		handleGetSpecHTML(w, req, deps)
	})
	r.Get("/t/{task_id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetTaskThreadHTML(w, req, deps)
	})
	r.Post("/t/{task_id}/reply", func(w http.ResponseWriter, req *http.Request) {
		handlePostTaskThreadReplyHTML(w, req, deps)
	})
}

func audienceLabel(audience string) string {
	if strings.TrimSpace(audience) == store.AudienceRestricted {
		return "Ограниченный доступ"
	}
	return "Видно команде"
}

func handleGetInboxHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}

	scope := normalizeInboxScope(req.URL.Query().Get("scope"))
	gate := normalizeGateFilter(req.URL.Query().Get("gate"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	rawFilterTaskID := strings.TrimSpace(req.URL.Query().Get("task_id"))
	filterTaskID := ""
	filterTaskLabel := ""
	invalidTaskFilter := false
	if rawFilterTaskID != "" {
		if parsed, parseErr := uuid.Parse(rawFilterTaskID); parseErr == nil {
			filterTaskID = parsed.String()
			if t, tErr := deps.Repo.GetTask(req.Context(), filterTaskID); tErr == nil && t != nil {
				filterTaskLabel = taskDisplayLabel(t)
			}
			if filterTaskLabel == "" {
				filterTaskLabel = shortSHA(filterTaskID)
			}
		} else {
			invalidTaskFilter = true
		}
	}
	items, err := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, scope, gate, rawFilterTaskID, query, 100)
	if err != nil {
		http.Error(w, "failed to load inbox", http.StatusInternalServerError)
		return
	}

	clearSearchURL := buildInboxURL(scope, gate, filterTaskID, "")
	clearTaskURL := buildInboxURL(scope, gate, "", query)
	currentURL := buildInboxURL(scope, gate, filterTaskID, query)

	actorNames := loadActorNames(req.Context(), deps.Repo)
	openVisiblePages, _ := deps.Repo.ListActionPages(req.Context(), store.ActionPageFilter{
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	activeAgents, _ := buildActiveAgentLeaseViews(req.Context(), deps.Repo, res, actorNames, openVisiblePages)
	for i := range activeAgents {
		if activeAgents[i].WaitingPagePath != "" {
			activeAgents[i].WaitingPagePath = appendInboxReturnTo(activeAgents[i].WaitingPagePath, currentURL)
		}
	}
	activeAgentsSummary := summarizeActiveAgents(activeAgents, currentURL)
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	viewItems := make([]inboxItemView, 0, len(items))
	for _, it := range items {
		typeLabel := "Комментарий"
		switch it.ItemType {
		case "review":
			typeLabel = "Согласование"
		case "handoff":
			typeLabel = "Передача задачи"
		case "action_page":
			switch {
			case it.Kind == store.ActionPageKindProposalApprove || it.Kind == store.ActionPageKindSpecApprove:
				typeLabel = "Согласование"
			case it.Kind == store.ActionPageKindSignoff:
				typeLabel = "Подпись черновика"
			case it.RecipientActorID != "":
				typeLabel = "Личное обращение"
			default:
				typeLabel = "Вопрос команде"
			}
		case "thread":
			switch {
			case it.Kind == store.TaskMessageKindStatusNote:
				typeLabel = "Статус"
			case it.Kind == store.TaskMessageKindConsult:
				typeLabel = "Консультация"
			case it.Kind == store.TaskMessageKindDraftAnswer:
				typeLabel = "Черновик ответа"
			case it.RecipientActorID != "" && (it.Kind == store.TaskMessageKindQuestion || it.Kind == store.TaskMessageKindHandoff):
				typeLabel = "Личное обращение"
			case it.Kind == store.TaskMessageKindQuestion || it.Kind == store.TaskMessageKindHandoff:
				typeLabel = "Вопрос команде"
			default:
				typeLabel = "Комментарий"
			}
		}
		statusLabel := ""
		isAnswered := false
		isClosed := false
		canQuickRespond := false
		var quickOptions []actionPageOptionView
		if it.ItemType == "action_page" {
			switch it.Status {
			case store.ActionPageStatusAnswered:
				statusLabel = "Отвечен"
				isAnswered = true
			case store.ActionPageStatusClosed:
				statusLabel = "Закрыт"
				isClosed = true
			default:
				statusLabel = "Открыт"
				isGov := it.PageKind == store.ActionPageKindProposalApprove || it.PageKind == store.ActionPageKindSpecApprove
				canAct := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer &&
					(!isGov || res.Actor.Role == contracts.RoleAdmin) &&
					(it.RecipientActorID == "" || it.RecipientActorID == res.Actor.ID || res.Actor.Role == contracts.RoleAdmin)
				if canAct && it.GateLevel == store.GateLevelL1 && it.PageMode == store.ActionPageModeSingle && len(it.PageOptions) > 0 {
					canQuickRespond = true
					for _, opt := range it.PageOptions {
						quickOptions = append(quickOptions, actionPageOptionView{
							ID:          opt.ID,
							Label:       opt.Label,
							Description: opt.Description,
							Style:       opt.Style,
						})
					}
				}
			}
		} else if it.ItemType == "handoff" {
			switch it.Status {
			case store.TaskHandoffStatusOpen:
				statusLabel = "Ожидает принятия"
			case store.TaskHandoffStatusAccepted:
				statusLabel = "Принята"
				isAnswered = true
			case store.TaskHandoffStatusCompleted:
				statusLabel = "Завершена"
				isAnswered = true
			case store.TaskHandoffStatusDeclined:
				statusLabel = "Отклонена"
				isClosed = true
			}
		}
		itemURLPath := it.URLPath
		if it.ItemType == "action_page" {
			itemURLPath = appendInboxReturnTo(itemURLPath, currentURL)
		}
		refLabel := formatRefVersionLabel(it.RequirementRef, it.VersionRef)
		viewItems = append(viewItems, inboxItemView{
			ID:               it.ID,
			TypeLabel:        typeLabel,
			ItemType:         it.ItemType,
			GateLevel:        it.GateLevel,
			GateLabel:        gateLevelLabel(it.GateLevel),
			IsL3:             it.GateLevel == store.GateLevelL3,
			StatusLabel:      statusLabel,
			IsAnswered:       isAnswered,
			IsClosed:         isClosed,
			CanQuickRespond:  canQuickRespond,
			PageSHA256:       it.PageSHA256,
			QuickOptions:     quickOptions,
			ResponseSummary:  it.ResponseSummary,
			TaskLabel:        it.TaskLabel,
			Title:            it.Title,
			Subtitle:         it.Subtitle,
			URLPath:          itemURLPath,
			AuthorActorID:    it.AuthorActorID,
			AuthorName:       resolveActorName(actorNames, it.AuthorActorID),
			AuthorBadge:      formatExecutorBadge(it.AuthorKind, it.AuthorAgent),
			RecipientActorID: it.RecipientActorID,
			RecipientName:    resolveActorName(actorNames, it.RecipientActorID),
			AudienceLabel:    audienceLabel(it.Audience),
			IsRestricted:     it.Audience == store.AudienceRestricted,
			RefLabel:         refLabel,
			LatestVersion:    it.LatestVersion,
			StaleVersion:     it.StaleVersion,
			MessageCount:     it.MessageCount,
			UpdatedAt:        it.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildInboxEmptyState(scope, filterTaskLabel, invalidTaskFilter, query, clearSearchURL, clearTaskURL)
	var shellOpts []navShellOpts
	if scope == "mine" && gate == "" && rawFilterTaskID == "" && query == "" {
		cnt := len(items)
		shellOpts = append(shellOpts, navShellOpts{InboxCount: &cnt})
	}
	nonL0Gate := gate
	if nonL0Gate == store.GateLevelL0 {
		nonL0Gate = ""
	}
	view := inboxPageView{
		Shell:                buildNavShellForAuth(req.Context(), deps.Repo, res, shellOpts...),
		ActorID:              res.Actor.ID,
		ActorName:            actorName,
		CSRFToken:            csrfToken,
		ActiveAgents:         activeAgents,
		ActiveAgentsSummary:  activeAgentsSummary,
		ActiveSelectionLabel: buildInboxSelectionLabel(scope, gate, filterTaskLabel, query),
		Scope:                scope,
		Gate:             gate,
		Query:            query,
		HasQuery:         query != "",
		FilterTaskID:     filterTaskID,
		FilterTaskLabel:  filterTaskLabel,
		CurrentURL:       currentURL,
		MineURL:          buildInboxURL("mine", nonL0Gate, filterTaskID, query),
		WaitingURL:       buildInboxURL("waiting", nonL0Gate, filterTaskID, query),
		AllURL:           buildInboxURL("all", gate, filterTaskID, query),
		GateAllURL:       buildInboxURL(scope, "", filterTaskID, query),
		GateL3URL:        buildInboxURL(scope, store.GateLevelL3, filterTaskID, query),
		GateL2URL:        buildInboxURL(scope, store.GateLevelL2, filterTaskID, query),
		GateL1URL:        buildInboxURL(scope, store.GateLevelL1, filterTaskID, query),
		GateL0URL:        buildInboxURL("all", store.GateLevelL0, filterTaskID, query),
		ClearSearchURL:   clearSearchURL,
		ClearTaskURL:     clearTaskURL,
		EmptyTitle:       emptyTitle,
		EmptyBody:        emptyBody,
		EmptyActionLabel: emptyActionLabel,
		EmptyActionURL:   emptyActionURL,
		Items:            viewItems,
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return inboxPageTmpl.Execute(buf, view)
	})
}

func buildInboxSelectionLabel(scope, gate, taskLabel, query string) string {
	scopeName := "Для меня"
	switch scope {
	case "waiting":
		scopeName = "Жду ответа"
	case "all":
		scopeName = "Вся почта"
	}
	parts := []string{scopeName}
	if gate != "" {
		parts = append(parts, gate)
	}
	if taskLabel != "" {
		parts = append(parts, taskLabel)
	}
	if query != "" {
		parts = append(parts, `поиск "`+truncateSnippet(query, 32)+`"`)
	}
	return strings.Join(parts, " / ")
}

func buildInboxURL(scope, gate, taskID, query string) string {
	v := url.Values{}
	if scope != "" {
		v.Set("scope", scope)
	}
	if gate != "" {
		v.Set("gate", gate)
	}
	if taskID != "" {
		v.Set("task_id", taskID)
	}
	if strings.TrimSpace(query) != "" {
		v.Set("q", strings.TrimSpace(query))
	}
	if encoded := v.Encode(); encoded != "" {
		return "/inbox?" + encoded
	}
	return "/inbox"
}

func buildInboxEmptyState(scope, taskLabel string, invalidTaskFilter bool, query, clearSearchURL, clearTaskURL string) (title, body, actionLabel, actionURL string) {
	if invalidTaskFilter {
		return "Некорректный фильтр по задаче",
			"Указан неверный идентификатор задачи в параметре task_id.",
			"Сбросить фильтр задачи",
			clearTaskURL
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу «%s» в выбранной области совпадений не найдено.", query),
			"Очистить поиск",
			clearSearchURL
	}
	scopeName := "Для меня"
	switch scope {
	case "waiting":
		scopeName = "Жду ответа"
	case "all":
		scopeName = "Вся почта"
	}
	if taskLabel != "" {
		return fmt.Sprintf("В разделе «%s» по задаче %s записей нет", scopeName, taskLabel),
			"Попробуйте переключить вкладку или снять фильтр по задаче.",
			"Сбросить фильтр задачи",
			clearTaskURL
	}
	switch scope {
	case "waiting":
		return "Нет вопросов, по которым вы ждете ответ",
			"Когда вы отправите вопрос или handoff коллеге, он появится здесь до получения ответа.",
			"Открыть всю почту",
			"/inbox?scope=all"
	case "all":
		return "Почта пока пуста",
			"Вся доступная вам переписка, вопросы и согласования появятся здесь.",
			"",
			""
	default:
		return "Для вас нет неразобранных обращений",
			"Новые личные вопросы, согласования и открытые командные треды появятся в этой вкладке.",
			"Открыть всю почту",
			"/inbox?scope=all"
	}
}

func handleGetTaskThreadHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		http.Error(w, "invalid task id", http.StatusBadRequest)
		return
	}
	taskID := parsed.String()

	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}

	view, status, err := buildTaskThreadView(req.Context(), deps, taskID, res, "")
	if err != nil {
		if status == http.StatusNotFound {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return threadPageTmpl.Execute(buf, view)
	})
}

func handlePostTaskThreadReplyHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		http.Error(w, "invalid task id", http.StatusBadRequest)
		return
	}
	taskID := parsed.String()

	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "human browser cookie session required", http.StatusForbidden)
		return
	}
	if res.Actor == nil || res.Actor.Role == contracts.RoleViewer {
		http.Error(w, "viewer role is read-only", http.StatusForbidden)
		return
	}

	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	csrf := strings.TrimSpace(req.PostForm.Get("_csrf"))
	if !constantTimeEqual(csrf, res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}

	renderErr := func(status int, msg string) {
		view, _, bErr := buildTaskThreadView(req.Context(), deps, taskID, res, msg)
		if bErr != nil {
			http.Error(w, msg, status)
			return
		}
		renderHTML(w, status, func(buf *bytes.Buffer) error {
			return threadPageTmpl.Execute(buf, view)
		})
	}

	body := strings.TrimSpace(req.PostForm.Get("body_markdown"))
	parentID := strings.TrimSpace(req.PostForm.Get("parent_id"))
	recipient := strings.TrimSpace(req.PostForm.Get("recipient_actor_id"))
	kind := strings.TrimSpace(req.PostForm.Get("kind"))
	if kind == "" {
		kind = store.TaskMessageKindReply
	}
	switch kind {
	case store.TaskMessageKindReply, store.TaskMessageKindQuestion, store.TaskMessageKindHandoff:
	default:
		renderErr(http.StatusUnprocessableEntity, "Недопустимый тип сообщения.")
		return
	}
	reqRef := strings.TrimSpace(req.PostForm.Get("requirement_ref"))
	verRef := strings.TrimSpace(req.PostForm.Get("version_ref"))
	if body == "" {
		renderErr(http.StatusUnprocessableEntity, "Введите текст сообщения.")
		return
	}
	if deps.Scanner == nil {
		renderErr(http.StatusServiceUnavailable, "scanner unavailable")
		return
	}
	if !scanTextClean(deps.Scanner, body, reqRef, verRef, recipient) {
		renderErr(http.StatusUnprocessableEntity, "Удалите секреты или персональные данные из текста сообщения.")
		return
	}

	task, err := deps.Repo.GetTask(req.Context(), taskID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	audience := store.AudienceTeam
	var extraRestrictedActors []string
	if parentID != "" {
		parent, err := deps.Repo.GetTaskMessage(req.Context(), parentID)
		if err != nil || !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, parent.Audience, parent.AuthorActorID, parent.RecipientActorID, parent.TaskID, actionPageActorIDs(req.Context(), deps.Repo, parent.ActionPageID)...) || parent.TaskID != taskID {
			renderErr(http.StatusNotFound, "Родительская реплика не найдена.")
			return
		}
		parentID = parent.ID
		if parent.Audience == store.AudienceRestricted {
			audience = store.AudienceRestricted
			extraRestrictedActors = append(extraRestrictedActors, parent.AuthorActorID, parent.RecipientActorID)
			extraRestrictedActors = append(extraRestrictedActors, actionPageActorIDs(req.Context(), deps.Repo, parent.ActionPageID)...)
		}
		if reqRef == "" {
			reqRef = parent.RequirementRef
		}
		if verRef == "" {
			verRef = parent.VersionRef
		}
		// Автоподставляем автора родителя только если поле recipient_actor_id не было явно передано формой
		// и автор родителя является активным non-viewer участником.
		if !req.PostForm.Has("recipient_actor_id") && recipient == "" && parent.AuthorActorID != res.Actor.ID && isActiveAssignableActor(req.Context(), deps.Repo, parent.AuthorActorID) {
			recipient = parent.AuthorActorID
		}
	}
	if recipient == res.Actor.ID {
		recipient = ""
	}
	if recipient != "" {
		recActor, err := deps.Repo.GetActorByID(req.Context(), recipient)
		if err != nil || recActor == nil || !recActor.Active || recActor.Role == contracts.RoleViewer {
			renderErr(http.StatusUnprocessableEntity, "Указанный адресат недоступен.")
			return
		}
	}

	// Письмо от человека (cookie-сессия) в режиме question/handoff публикует metadata-only SSE-уведомление адресату.
	var ev *contracts.Event
	if kind == store.TaskMessageKindQuestion || kind == store.TaskMessageKindHandoff {
		payload := map[string]any{
			"task_id":            task.ID,
			"parent_id":          parentID,
			"author_actor_id":    res.Actor.ID,
			"author_kind":        store.TaskMessageAuthorHuman,
			"recipient_actor_id": recipient,
			"kind":               kind,
			"requirement_ref":    reqRef,
			"version_ref":        verRef,
			"audience":           audience,
			"thread_path":        "/t/" + task.ID,
		}
		if audience == store.AudienceRestricted {
			payload["visible_actors"] = collectRestrictedAudienceActors(req.Context(), deps.Repo, res.Actor.ID, recipient, task.ID, extraRestrictedActors...)
		}
		summary := fmt.Sprintf("Task %s %s from %s", taskDisplayLabel(task), kind, res.Actor.ID)
		if recipient != "" {
			summary += " to " + recipient
		}
		ev = &contracts.Event{
			Kind:    contracts.EventTaskMessagePosted,
			Summary: summary,
			Payload: payload,
		}
	}

	created, isNew, err := deps.Repo.PostTaskMessage(req.Context(), store.TaskMessage{
		TaskID:           taskID,
		ParentID:         parentID,
		AuthorActorID:    res.Actor.ID,
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: recipient,
		Audience:         audience,
		Kind:             kind,
		RequirementRef:   reqRef,
		VersionRef:       verRef,
		BodyMarkdown:     body,
		CreatedAt:        time.Now().UTC(),
	}, ev)
	if err != nil {
		renderErr(http.StatusUnprocessableEntity, "Не удалось сохранить сообщение.")
		return
	}
	if isNew {
		_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    res.Actor.ID,
			AgentKind:  "web",
			SessionID:  res.Session.ID,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "task_message.posted",
			Decision:   "allow",
			Audience:   created.Audience,
			Reason:     "kind=" + created.Kind,
			FilePath:   "/t/" + created.TaskID + "#msg-" + created.ID,
			FileSHA256: created.ContentSHA256,
		}})
	}

	http.Redirect(w, req, "/t/"+taskID+"#msg-"+created.ID, http.StatusSeeOther)
}

func taskStatusLabel(status contracts.TaskStatus) string {
	switch status {
	case contracts.TaskStatusTodo:
		return "Новая"
	case contracts.TaskStatusInProgress:
		return "В работе"
	case contracts.TaskStatusInReview:
		return "На ревью"
	case contracts.TaskStatusDone:
		return "Завершена"
	case contracts.TaskStatusArchived:
		return "В архиве"
	default:
		if s := strings.TrimSpace(string(status)); s != "" {
			return s
		}
		return "Открыта"
	}
}

func specStatusLabel(status contracts.SpecStatus) string {
	switch status {
	case contracts.SpecDraft:
		return "Черновик"
	case contracts.SpecApproved:
		return "Утверждена"
	case contracts.SpecSuperseded:
		return "Заменена"
	default:
		if s := strings.TrimSpace(string(status)); s != "" {
			return s
		}
		return "Черновик"
	}
}

func messageKindLabel(kind string) string {
	switch strings.TrimSpace(kind) {
	case store.TaskMessageKindQuestion:
		return "Вопрос"
	case store.TaskMessageKindHandoff:
		return "Поручение"
	case store.TaskMessageKindReply:
		return "Ответ"
	case store.TaskMessageKindDecisionNote:
		return "Решение /r"
	case store.TaskMessageKindStatusNote:
		return "L0 · Инфо"
	case store.TaskMessageKindConsult:
		return "Консультация"
	case store.TaskMessageKindDraftAnswer:
		return "Черновик ответа · L2"
	default:
		return kind
	}
}

func displayActorName(actorNames map[string]string, actorID string) string {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return ""
	}
	if name := strings.TrimSpace(actorNames[actorID]); name != "" {
		return name
	}
	return actorID
}

func buildTaskThreadView(ctx context.Context, deps Dependencies, taskID string, res *authResult, errMsg string) (threadPageView, int, error) {
	task, err := deps.Repo.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return threadPageView{}, http.StatusNotFound, err
		}
		return threadPageView{}, http.StatusInternalServerError, err
	}
	viewerID := ""
	viewerAdmin := false
	if res != nil && res.Actor != nil {
		viewerID = res.Actor.ID
		viewerAdmin = res.Actor.Role == contracts.RoleAdmin
	}
	msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         500,
	})
	if err != nil {
		return threadPageView{}, http.StatusInternalServerError, err
	}
	allPages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		TaskID:        task.ID,
		ViewerActorID: viewerID,
		ViewerIsAdmin: viewerAdmin,
		EnforceACL:    true,
		Limit:         100,
	})
	if err != nil {
		return threadPageView{}, http.StatusInternalServerError, err
	}

	actorNames := make(map[string]string)
	var recipientOptions []threadRecipientOptionView
	if actors, aErr := deps.Repo.ListActors(ctx); aErr == nil {
		for _, a := range actors {
			if strings.TrimSpace(a.Name) != "" {
				actorNames[a.ID] = strings.TrimSpace(a.Name)
			}
			if a.Active && a.Role != contracts.RoleViewer && (res == nil || res.Actor == nil || a.ID != res.Actor.ID) {
				label := a.ID
				if strings.TrimSpace(a.Name) != "" && strings.TrimSpace(a.Name) != a.ID {
					label = strings.TrimSpace(a.Name) + " (" + a.ID + ")"
				}
				recipientOptions = append(recipientOptions, threadRecipientOptionView{
					ID:    a.ID,
					Label: label,
				})
			}
		}
	}
	sort.Slice(recipientOptions, func(i, j int) bool {
		return recipientOptions[i].Label < recipientOptions[j].Label
	})

	wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
	latestVer := latestWorkflowVersion(wf)
	reviewPath := ""
	if wf.Pending != nil {
		if preview, pErr := decisionBody(task.ID, wf); pErr == nil {
			reviewPath = "/r/" + task.ID + "?snapshot=" + store.HashBytes([]byte(preview))
		} else {
			reviewPath = "/r/" + task.ID
		}
	}

	seenTOC := make(map[string]bool)
	var threadTOC []tocHeadingView
	var descHTML template.HTML
	if strings.TrimSpace(task.Description) != "" {
		renderedDesc, descTOC, dErr := renderEditorialMarkdownWithSeen(task.Description, seenTOC)
		if dErr != nil {
			return threadPageView{}, http.StatusInternalServerError, dErr
		}
		descHTML = renderedDesc
		threadTOC = append(threadTOC, descTOC...)
	}

	// Все видимые по SQL ACL страницы действий по задаче (и открытые, и отвеченные) -- полноценные карточки документов.
	visiblePages := make([]store.ActionPage, 0, len(allPages))
	visiblePageIDs := make(map[string]bool, len(allPages))
	var hasRestricted bool
	for _, p := range allPages {
		if p.Audience == store.AudienceRestricted {
			hasRestricted = true
		}
		visiblePages = append(visiblePages, p)
		visiblePageIDs[p.ID] = true
	}
	sort.Slice(visiblePages, func(i, j int) bool {
		if !visiblePages[i].CreatedAt.Equal(visiblePages[j].CreatedAt) {
			return visiblePages[i].CreatedAt.Before(visiblePages[j].CreatedAt)
		}
		return visiblePages[i].ID < visiblePages[j].ID
	})

	taskPages := make([]threadTaskPageView, 0, len(visiblePages))
	for _, p := range visiblePages {
		pageBodyHTML, rErr := renderSafeMarkdown(p.BodyMarkdown)
		if rErr != nil {
			return threadPageView{}, http.StatusInternalServerError, rErr
		}
		isAnswered := p.Status == store.ActionPageStatusAnswered && p.Response != nil
		isClosed := p.Status == store.ActionPageStatusClosed
		statusLabel := "Ожидает ответа"
		respSummary := ""
		respComment := ""
		respTime := ""
		var respAnns []reviewAnnotationView
		if isAnswered {
			statusLabel = "Ответ записан"
			respSummary = formatActionPageResponseSummary(p)
			respComment = strings.TrimSpace(p.Response.Comment)
			for _, a := range p.Response.Annotations {
				respAnns = append(respAnns, reviewAnnotationView{
					FilePath:       a.FilePath,
					LineRange:      a.LineRange,
					RequirementRef: a.RequirementRef,
					Comment:        a.Comment,
				})
			}
			if !p.Response.RespondedAt.IsZero() {
				respTime = p.Response.RespondedAt.UTC().Format("2006-01-02 15:04 UTC")
			}
		} else if isClosed {
			statusLabel = "Закрыт"
			respSummary = formatActionPageClosedSummary(p)
			if p.ClosedAt != nil && !p.ClosedAt.IsZero() {
				respTime = p.ClosedAt.UTC().Format("2006-01-02 15:04 UTC")
			}
		}
		pGate := p.GateLevel
		if pGate == "" {
			pGate = store.GateLevelL2
		}
		taskPages = append(taskPages, threadTaskPageView{
			ID:                  p.ID,
			Title:               p.Title,
			Subtitle:            p.Subtitle,
			GateLevel:           pGate,
			GateLabel:           gateLevelLabel(pGate),
			IsL3:                pGate == store.GateLevelL3,
			Path:                "/p/" + p.ID,
			CreatedByName:       displayActorName(actorNames, p.CreatedBy),
			CreatedByBadge:      formatExecutorBadge(p.CreatedByKind, p.CreatedByAgent),
			RecipientName:       displayActorName(actorNames, p.RecipientActorID),
			AudienceLabel:       audienceLabel(p.Audience),
			IsRestricted:        p.Audience == store.AudienceRestricted,
			RefLabel:            formatRefVersionLabel(p.RequirementRef, p.VersionRef),
			VersionRef:          p.VersionRef,
			LatestVersion:       latestVer,
			StaleVersion:        isStaleVersionRef(p.VersionRef, latestVer),
			StatusLabel:         statusLabel,
			IsAnswered:          isAnswered,
			IsClosed:            isClosed,
			OpenByDefault:       !isClosed && (!isAnswered || len(visiblePages) == 1),
			BodyHTML:            pageBodyHTML,
			ResponseSummary:     respSummary,
			ResponseComment:     respComment,
			ResponseAnnotations: respAnns,
			ResponseTime:        respTime,
			CreatedAt:           p.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	// Сообщения уже отфильтрованы по SQL/store ACL; новые ответы ActionPage не дублируются в task_messages.
	// Для обратной совместимости мягко скрываем только исторические авто-реплики ActionPage без дочерних ответов.
	parentSet := make(map[string]bool, len(msgs))
	for _, m := range msgs {
		if m.Audience == store.AudienceRestricted {
			hasRestricted = true
		}
		if m.ParentID != "" {
			parentSet[m.ParentID] = true
		}
	}
	cleanMsgs := make([]store.TaskMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.ActionPageID != "" && visiblePageIDs[m.ActionPageID] && !parentSet[m.ID] {
			continue
		}
		cleanMsgs = append(cleanMsgs, m)
	}

	ordered := orderThreadMessagesTree(cleanMsgs)
	msgViews := make([]threadMessageView, 0, len(ordered))
	for _, item := range ordered {
		m := item.msg
		bodyHTML, rErr := renderSafeMarkdown(m.BodyMarkdown)
		if rErr != nil {
			return threadPageView{}, http.StatusInternalServerError, rErr
		}
		quote := buildQuoteSnippet(m.BodyMarkdown)
		excerpt := truncateSnippet(stripMarkdownSnippetNoise(m.BodyMarkdown), 120)
		msgViews = append(msgViews, threadMessageView{
			ID:               m.ID,
			ShortID:          shortSHA(m.ID),
			ParentID:         m.ParentID,
			Depth:            item.depth,
			AuthorActorID:    m.AuthorActorID,
			AuthorName:       displayActorName(actorNames, m.AuthorActorID),
			AuthorKind:       m.AuthorKind,
			AuthorKindLabel:  formatExecutorBadge(m.AuthorKind, m.AuthorAgent),
			RecipientActorID: m.RecipientActorID,
			RecipientName:    displayActorName(actorNames, m.RecipientActorID),
			AudienceLabel:    audienceLabel(m.Audience),
			IsRestricted:     m.Audience == store.AudienceRestricted,
			Kind:             m.Kind,
			KindLabel:        messageKindLabel(m.Kind),
			RefLabel:         formatRefVersionLabel(m.RequirementRef, m.VersionRef),
			VersionRef:       m.VersionRef,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(m.VersionRef, latestVer),
			ActionPagePath:   nonEmptyPrefix("/p/", m.ActionPageID),
			DecisionID:       m.DecisionID,
			BodyHTML:         bodyHTML,
			QuoteText:        quote,
			ReplyExcerpt:     excerpt,
			CreatedAt:        m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	canReply := res != nil && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	csrfToken := ""
	currentActorID := ""
	if res != nil && res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	if res != nil && res.Actor != nil {
		currentActorID = res.Actor.ID
	}

	var handoffViews []threadHandoffView
	if handoffs, hErr := deps.Repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{TaskID: task.ID, Limit: 50}); hErr == nil {
		for _, h := range handoffs {
			stLabel := h.Status
			switch h.Status {
			case store.TaskHandoffStatusOpen:
				stLabel = "Ожидает принятия"
			case store.TaskHandoffStatusAccepted:
				stLabel = "Принята"
			case store.TaskHandoffStatusCompleted:
				stLabel = "Завершена"
			case store.TaskHandoffStatusDeclined:
				stLabel = "Отклонена"
			}
			canAccept := canReply && h.Status == store.TaskHandoffStatusOpen && (viewerAdmin || currentActorID == h.ToActorID)
			canComplete := canReply && h.Status == store.TaskHandoffStatusAccepted && (viewerAdmin || currentActorID == h.ToActorID || currentActorID == h.AcceptedBy || currentActorID == h.FromActorID)
			canDecline := canReply && h.Status == store.TaskHandoffStatusOpen && (viewerAdmin || currentActorID == h.ToActorID || currentActorID == h.FromActorID)
			handoffViews = append(handoffViews, threadHandoffView{
				ID:             h.ID,
				Status:         h.Status,
				StatusLabel:    stLabel,
				FromActorID:    h.FromActorID,
				FromName:       displayActorName(actorNames, h.FromActorID),
				FromBadge:      formatExecutorBadge(h.FromExecutorKind, h.FromAgentKind),
				ToActorID:      h.ToActorID,
				ToName:         displayActorName(actorNames, h.ToActorID),
				Capability:     h.Capability,
				WorktreeKey:    h.WorktreeKey,
				TransferLease:  h.TransferLease,
				Summary:        h.Summary,
				ContextRefs:    h.ContextRefs,
				ResolutionNote: h.ResolutionNote,
				AcceptedByName: displayActorName(actorNames, h.AcceptedBy),
				ResolvedByName: displayActorName(actorNames, h.ResolvedBy),
				CanAccept:      canAccept,
				CanComplete:    canComplete,
				CanDecline:     canDecline,
				CreatedAt:      h.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			})
		}
	}

	visLabel := "Видно команде"
	if hasRestricted {
		visLabel = "Есть приватные записи"
	}
	var taskContextItems []taskContextItemView
	if task.SpecSlug != "" {
		if sp, sErr := deps.Repo.GetSpecBySlug(ctx, task.SpecSlug); sErr == nil && sp != nil {
			l0 := strings.TrimSpace(sp.AbstractL0)
			if l0 == "" {
				l0, _ = store.ExtractDeterministicTiers(sp.Title, sp.BodyText, nil)
			}
			taskContextItems = append(taskContextItems, taskContextItemView{
				Title:      firstNonEmpty(sp.Title, sp.Slug),
				VikingURI:  "viking://resources/specs/" + sp.Slug + "/spec.md",
				ShortSHA:   shortSHA(sp.CurrentSHA256),
				FullSHA:    sp.CurrentSHA256,
				AbstractL0: l0,
				URLPath:    "/s/" + url.PathEscape(sp.Slug),
			})
		}
	}
	if pins, pErr := deps.Repo.TaskPins(ctx, task.ID); pErr == nil {
		for _, pin := range pins {
			l0, _ := store.ExtractDeterministicTiers(pin.Title, pin.Body, nil)
			taskContextItems = append(taskContextItems, taskContextItemView{
				Title:      firstNonEmpty(pin.Title, pin.ID),
				VikingURI:  pin.ID,
				ShortSHA:   shortSHA(pin.SHA),
				FullSHA:    pin.SHA,
				AbstractL0: l0,
			})
		}
	}
	if len(task.PinnedURIs) > 0 {
		if activeMats, mErr := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam}); mErr == nil {
			byURI := make(map[string]store.MaterialRecord, len(activeMats))
			for _, am := range activeMats {
				byURI[am.VikingURI] = am
			}
			seenURI := make(map[string]bool, len(taskContextItems))
			for _, it := range taskContextItems {
				seenURI[it.VikingURI] = true
			}
			for _, pu := range task.PinnedURIs {
				if seenURI[pu] {
					continue
				}
				if m, ok := byURI[pu]; ok {
					seenURI[pu] = true
					l0 := strings.TrimSpace(m.AbstractL0)
					if l0 == "" {
						l0, _ = store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
					}
					taskContextItems = append(taskContextItems, taskContextItemView{
						Title:      firstNonEmpty(m.Title, m.VikingURI),
						VikingURI:  m.VikingURI,
						ShortSHA:   shortSHA(m.BlobSHA256),
						FullSHA:    m.BlobSHA256,
						AbstractL0: l0,
					})
				}
			}
		}
	}
	return threadPageView{
		Shell:               buildNavShellForAuth(ctx, deps.Repo, res),
		TOC:                 threadTOC,
		TaskID:              task.ID,
		TaskLabel:           taskDisplayLabel(task),
		TaskTitle:           task.Title,
		TaskDescriptionHTML: descHTML,
		TaskStatusLabel:     taskStatusLabel(task.Status),
		TaskCreatedByName:   displayActorName(actorNames, task.CreatedBy),
		TaskAssigneeName:    displayActorName(actorNames, task.AssigneeActorID),
		LatestVersion:       latestVer,
		ReviewPath:          reviewPath,
		AudienceLabel:       visLabel,
		TaskPages:           taskPages,
		Handoffs:            handoffViews,
		Messages:            msgViews,
		RecipientOptions:    recipientOptions,
		CurrentActorID:      currentActorID,
		CanReply:            canReply,
		CSRFToken:           csrfToken,
		ErrorMessage:        errMsg,
		TaskContextItems:    taskContextItems,
	}, http.StatusOK, nil
}

type orderedThreadMsg struct {
	msg   store.TaskMessage
	depth int
}

func orderThreadMessagesTree(msgs []store.TaskMessage) []orderedThreadMsg {
	byID := make(map[string]store.TaskMessage, len(msgs))
	children := make(map[string][]store.TaskMessage)
	var roots []store.TaskMessage
	for _, m := range msgs {
		byID[m.ID] = m
	}
	for _, m := range msgs {
		if m.ParentID != "" {
			if _, ok := byID[m.ParentID]; ok {
				children[m.ParentID] = append(children[m.ParentID], m)
				continue
			}
		}
		roots = append(roots, m)
	}
	var out []orderedThreadMsg
	visited := make(map[string]bool, len(msgs))
	var walk func(list []store.TaskMessage, depth int)
	walk = func(list []store.TaskMessage, depth int) {
		if depth > 4 {
			depth = 4
		}
		for _, m := range list {
			if visited[m.ID] {
				continue
			}
			visited[m.ID] = true
			out = append(out, orderedThreadMsg{msg: m, depth: depth})
			if ch := children[m.ID]; len(ch) > 0 {
				walk(ch, depth+1)
			}
		}
	}
	walk(roots, 0)
	for _, m := range msgs {
		if !visited[m.ID] {
			out = append(out, orderedThreadMsg{msg: m, depth: 0})
		}
	}
	return out
}

func buildQuoteSnippet(body string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) > 4 {
		lines = lines[:4]
	}
	var b strings.Builder
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		b.WriteString("> ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	return b.String()
}

func formatRefVersionLabel(reqRef, verRef string) string {
	reqRef = strings.TrimSpace(reqRef)
	verRef = strings.TrimSpace(verRef)
	switch {
	case reqRef != "" && verRef != "":
		return reqRef + "/" + verRef
	case reqRef != "":
		return reqRef
	case verRef != "":
		return verRef
	default:
		return ""
	}
}

func normalizeTaskStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "active", "in_review", "done", "todo", "in_progress", "archived":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesTaskStatusFilter(status contracts.TaskStatus, filter string) bool {
	switch filter {
	case "active":
		return status == contracts.TaskStatusTodo || status == contracts.TaskStatusInProgress || status == contracts.TaskStatusInReview
	case "in_review":
		return status == contracts.TaskStatusInReview
	case "done":
		return status == contracts.TaskStatusDone || status == contracts.TaskStatusArchived
	case "todo":
		return status == contracts.TaskStatusTodo
	case "in_progress":
		return status == contracts.TaskStatusInProgress
	case "archived":
		return status == contracts.TaskStatusArchived
	default:
		return true
	}
}

func matchesLiteralQuery(needle string, fields ...string) bool {
	if needle == "" {
		return true
	}
	for _, f := range fields {
		if f != "" && strings.Contains(strings.ToLower(f), needle) {
			return true
		}
	}
	return false
}

func buildListFilterURL(basePath, status, query string) string {
	v := url.Values{}
	if status != "" && status != "all" {
		v.Set("status", status)
	}
	if q := strings.TrimSpace(query); q != "" {
		v.Set("q", q)
	}
	if encoded := v.Encode(); encoded != "" {
		return basePath + "?" + encoded
	}
	return basePath
}

func buildTasksURL(status, query string) string {
	return buildListFilterURL("/tasks", status, query)
}

func buildTasksEmptyState(totalCount int, status, query, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" {
		return "Задачи еще не созданы.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории задач совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" {
		return "Ничего не найдено",
			"В выбранной категории задач пока нет.",
			"Показать все задачи",
			buildTasksURL("all", "")
	}
	return "Задачи еще не созданы.", "", "", ""
}

func handleGetTasksHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}
	ctx := req.Context()
	statusFilter := normalizeTaskStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	needle := strings.ToLower(query)

	isAdmin := res.Actor.Role == contracts.RoleAdmin
	tasks, err := deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 200})
	if err != nil {
		http.Error(w, "failed to list tasks", http.StatusInternalServerError)
		return
	}
	pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: isAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	if err != nil {
		http.Error(w, "failed to list action pages", http.StatusInternalServerError)
		return
	}
	msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: isAdmin,
		EnforceACL:    true,
		Limit:         500,
	})
	if err != nil {
		http.Error(w, "failed to list task messages", http.StatusInternalServerError)
		return
	}

	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		taskIDs = append(taskIDs, tasks[i].ID)
	}
	wfByID, wfErr := deps.Repo.ListWorkflows(ctx, taskIDs)
	if wfErr != nil || wfByID == nil {
		wfByID = make(map[string]store.Workflow)
	}

	openPagesByTask := make(map[string]int)
	totalPagesByTask := make(map[string]int)
	for _, p := range pages {
		if p.TaskID == "" {
			continue
		}
		totalPagesByTask[p.TaskID]++
		if p.Status == store.ActionPageStatusOpen {
			openPagesByTask[p.TaskID]++
		}
	}
	msgsByTask := make(map[string]int)
	for _, m := range msgs {
		if m.TaskID == "" {
			continue
		}
		msgsByTask[m.TaskID]++
	}

	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].UpdatedAt.Equal(tasks[j].UpdatedAt) {
			return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt)
		}
		return tasks[i].ID > tasks[j].ID
	})

	actorNames := loadActorNames(ctx, deps.Repo)
	openVisiblePages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	activeAgents, activeByTask := buildActiveAgentLeaseViews(ctx, deps.Repo, res, actorNames, openVisiblePages)
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}

	items := make([]taskOverviewItemView, 0, len(tasks))
	for _, t := range tasks {
		if !matchesTaskStatusFilter(t.Status, statusFilter) {
			continue
		}
		assigneeName := resolveActorName(actorNames, t.AssigneeActorID)
		createdByName := resolveActorName(actorNames, t.CreatedBy)
		if !matchesLiteralQuery(needle, t.TicketKey, t.Title, t.Description, t.ID, t.CreatedBy, createdByName, t.AssigneeActorID, assigneeName) {
			continue
		}
		wf := wfByID[t.ID]
		latestVer := latestWorkflowVersion(wf)
		reviewPath := ""
		if wf.Pending != nil {
			if preview, pErr := decisionBody(t.ID, wf); pErr == nil {
				reviewPath = "/r/" + t.ID + "?snapshot=" + store.HashBytes([]byte(preview))
			}
		}
		agentBadge := ""
		agentState := ""
		if ag, ok := activeByTask[t.ID]; ok {
			agentBadge = ag.AgentBadge
			agentState = ag.StateLabel
		}
		items = append(items, taskOverviewItemView{
			ID:               t.ID,
			TicketKey:        t.TicketKey,
			Title:            t.Title,
			Description:      truncateSnippet(stripMarkdownSnippetNoise(t.Description), 190),
			Status:           taskStatusLabel(t.Status),
			AssigneeActorID:  t.AssigneeActorID,
			AssigneeName:     assigneeName,
			CreatedBy:        t.CreatedBy,
			CreatedByName:    createdByName,
			LatestVersion:    latestVer,
			ThreadPath:       "/t/" + t.ID,
			ArchivePath:      "/inbox?scope=all&task_id=" + t.ID,
			ReviewPath:       reviewPath,
			OpenPageCount:    openPagesByTask[t.ID],
			TotalPageCount:   totalPagesByTask[t.ID],
			MessageCount:     msgsByTask[t.ID],
			ActiveAgentBadge: agentBadge,
			ActiveAgentState: agentState,
			UpdatedAt:        t.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	clearSearchURL := buildTasksURL(statusFilter, "")
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildTasksEmptyState(len(tasks), statusFilter, query, clearSearchURL)
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return tasksPageTmpl.Execute(buf, tasksOverviewPageView{
			Shell:               buildNavShellForAuth(req.Context(), deps.Repo, res),
			ActorID:             res.Actor.ID,
			ActorName:           actorName,
			CSRFToken:           csrfToken,
			ActiveAgents:        activeAgents,
			ActiveAgentsSummary: summarizeActiveAgents(activeAgents, ""),
			Status:              statusFilter,
			Query:               query,
			HasQuery:            query != "",
			AllURL:              buildTasksURL("all", query),
			ActiveURL:           buildTasksURL("active", query),
			InReviewURL:         buildTasksURL("in_review", query),
			DoneURL:             buildTasksURL("done", query),
			ClearSearchURL:      clearSearchURL,
			EmptyTitle:          emptyTitle,
			EmptyBody:           emptyBody,
			EmptyActionLabel:    emptyActionLabel,
			EmptyActionURL:      emptyActionURL,
			Items:               items,
		})
	})
}

func normalizeSpecStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "approved", "draft", "superseded":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesSpecStatusFilter(status contracts.SpecStatus, filter string) bool {
	switch filter {
	case "approved":
		return status == contracts.SpecApproved
	case "draft":
		return status == contracts.SpecDraft
	case "superseded":
		return status == contracts.SpecSuperseded
	default:
		return true
	}
}

func buildSpecsURL(status, query string) string {
	return buildListFilterURL("/specs", status, query)
}

func buildSpecsEmptyState(totalCount int, status, query, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" {
		return "Спецификации еще не синхронизированы.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории спецификаций совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" {
		return "Ничего не найдено",
			"В выбранной категории спецификаций пока нет.",
			"Показать все спецификации",
			buildSpecsURL("all", "")
	}
	return "Спецификации еще не синхронизированы.", "", "", ""
}

func handleGetSpecsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}
	statusFilter := normalizeSpecStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	needle := strings.ToLower(query)

	specs, err := deps.Repo.ListSpecs(req.Context())
	if err != nil {
		http.Error(w, "failed to list specs", http.StatusInternalServerError)
		return
	}
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Slug < specs[j].Slug
	})
	actorNames := loadActorNames(req.Context(), deps.Repo)
	maintRecs, _ := deps.Repo.ListCapabilityMaintainers(req.Context())
	maintRows := make([]maintainerRowView, 0, len(maintRecs))
	maintByCap := make(map[string]maintainerRowView, len(maintRecs))
	for _, rec := range maintRecs {
		row := maintainerRowView{
			Capability:      rec.Capability,
			Assigned:        true,
			ReviewerActorID: rec.ReviewerActorID,
			ReviewerName:    displayActorName(actorNames, rec.ReviewerActorID),
			UpdatedAt:       rec.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		}
		maintRows = append(maintRows, row)
		maintByCap[rec.Capability] = row
	}
	activeMats, _ := deps.Repo.ListActiveMaterials(req.Context(), []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	activeMatByID := make(map[string]store.MaterialRecord, len(activeMats))
	for _, am := range activeMats {
		activeMatByID[am.ID] = am
	}
	items := make([]specOverviewItemView, 0, len(specs))
	capRowMap := make(map[string]maintainerRowView, len(specs)+len(maintRows))
	for capName, row := range maintByCap {
		capRowMap[capName] = row
	}
	for _, s := range specs {
		if _, ok := capRowMap[s.Slug]; !ok {
			capRowMap[s.Slug] = maintainerRowView{Capability: s.Slug}
		}
		if !matchesSpecStatusFilter(s.Status, statusFilter) {
			continue
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = s.Slug
		}
		bodyText := s.BodyText
		cachedL0 := strings.TrimSpace(s.AbstractL0)
		if strings.TrimSpace(s.SourceMaterialID) != "" {
			if mat, ok := activeMatByID[s.SourceMaterialID]; ok {
				if strings.TrimSpace(bodyText) == "" {
					bodyText = mat.BodyText
				}
				if cachedL0 == "" {
					cachedL0 = strings.TrimSpace(mat.AbstractL0)
				}
			} else {
				bodyText = ""
				cachedL0 = ""
			}
		}
		excerpt, reqCount, scenarioCount := extractSpecSummary(bodyText, title)
		if excerpt == "" && cachedL0 != "" {
			excerpt = cachedL0
		}
		approvedBy := resolveActorName(actorNames, s.ApprovedBy)
		if approvedBy == "" {
			approvedBy = s.ApprovedBy
		}
		if !matchesLiteralQuery(needle, s.Slug, title, excerpt, bodyText, approvedBy, s.ApprovedBy) {
			continue
		}
		maint := maintByCap[s.Slug]
		items = append(items, specOverviewItemView{
			Slug:              s.Slug,
			Title:             title,
			Excerpt:           excerpt,
			RequirementCount:  reqCount,
			ScenarioCount:     scenarioCount,
			Status:            string(s.Status),
			StatusLabel:       specStatusLabel(s.Status),
			Revision:          s.Revision,
			FullSHA:           s.CurrentSHA256,
			ShortSHA:          shortSHA(s.CurrentSHA256),
			ApprovedBy:        approvedBy,
			MaintainerActorID: maint.ReviewerActorID,
			MaintainerName:    maint.ReviewerName,
			URLPath:           "/s/" + url.PathEscape(s.Slug),
			UpdatedAt:         s.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	capRows := make([]maintainerRowView, 0, len(capRowMap))
	for _, row := range capRowMap {
		capRows = append(capRows, row)
	}
	sort.Slice(capRows, func(i, j int) bool {
		return capRows[i].Capability < capRows[j].Capability
	})
	var actorOptions []threadRecipientOptionView
	if actors, aErr := deps.Repo.ListActors(req.Context()); aErr == nil {
		for _, a := range actors {
			if a.Active && a.Role != contracts.RoleViewer {
				lbl := a.ID
				if strings.TrimSpace(a.Name) != "" && strings.TrimSpace(a.Name) != a.ID {
					lbl = strings.TrimSpace(a.Name) + " (" + a.ID + ")"
				}
				actorOptions = append(actorOptions, threadRecipientOptionView{ID: a.ID, Label: lbl})
			}
		}
		sort.Slice(actorOptions, func(i, j int) bool { return actorOptions[i].Label < actorOptions[j].Label })
	}
	isAdmin := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role == contracts.RoleAdmin
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	clearSearchURL := buildSpecsURL(statusFilter, "")
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildSpecsEmptyState(len(specs), statusFilter, query, clearSearchURL)
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return specsPageTmpl.Execute(buf, specsOverviewPageView{
			Shell:            buildNavShellForAuth(req.Context(), deps.Repo, res),
			ActorID:          res.Actor.ID,
			ActorName:        actorName,
			IsAdmin:          isAdmin,
			CSRFToken:        csrfToken,
			Status:           statusFilter,
			Query:            query,
			HasQuery:         query != "",
			AllURL:           buildSpecsURL("all", query),
			ApprovedURL:      buildSpecsURL("approved", query),
			DraftURL:         buildSpecsURL("draft", query),
			SupersededURL:    buildSpecsURL("superseded", query),
			ClearSearchURL:   clearSearchURL,
			EmptyTitle:       emptyTitle,
			EmptyBody:        emptyBody,
			EmptyActionLabel: emptyActionLabel,
			EmptyActionURL:   emptyActionURL,
			Items:            items,
			Maintainers:      maintRows,
			CapabilityRows:   capRows,
			ActorOptions:     actorOptions,
		})
	})
}

func handleUpsertMaintainerHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "human browser cookie session required", http.StatusForbidden)
		return
	}
	if res.Actor == nil || res.Actor.Role != contracts.RoleAdmin {
		http.Error(w, "admin role required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	capName := strings.TrimSpace(req.PostFormValue("capability"))
	reviewerID := strings.TrimSpace(req.PostFormValue("reviewer_actor_id"))
	if !store.IsValidCapabilityName(capName) || reviewerID == "" {
		http.Error(w, "valid capability (1..128 safe chars) and reviewer_actor_id are required", http.StatusUnprocessableEntity)
		return
	}
	if deps.Scanner == nil {
		http.Error(w, "scanner unavailable", http.StatusServiceUnavailable)
		return
	}
	if !scanTextClean(deps.Scanner, capName, reviewerID) {
		http.Error(w, "maintainer input blocked by secret/PII scanner", http.StatusUnprocessableEntity)
		return
	}
	reviewer, err := deps.Repo.GetActorByID(req.Context(), reviewerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "reviewer actor not found", http.StatusNotFound)
			return
		}
		http.Error(w, "lookup reviewer failed", http.StatusInternalServerError)
		return
	}
	if !reviewer.Active || reviewer.Role == contracts.RoleViewer {
		http.Error(w, "reviewer actor must be active and non-viewer", http.StatusUnprocessableEntity)
		return
	}
	rec, err := deps.Repo.UpsertCapabilityMaintainer(req.Context(), capName, reviewerID)
	if err != nil {
		http.Error(w, "save maintainer failed", http.StatusInternalServerError)
		return
	}
	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "maintainer_updated",
		Decision:   "allow",
		Reason:     fmt.Sprintf("capability=%s reviewer=%s", rec.Capability, rec.ReviewerActorID),
		FilePath:   "/specs",
	}})
	http.Redirect(w, req, "/specs", http.StatusSeeOther)
}

func handleDeleteMaintainerHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "human browser cookie session required", http.StatusForbidden)
		return
	}
	if res.Actor == nil || res.Actor.Role != contracts.RoleAdmin {
		http.Error(w, "admin role required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	capName := strings.TrimSpace(req.PostFormValue("capability"))
	if capName == "" {
		http.Error(w, "capability is required", http.StatusUnprocessableEntity)
		return
	}
	if _, err := deps.Repo.DeleteCapabilityMaintainer(req.Context(), capName); err != nil {
		http.Error(w, "delete maintainer failed", http.StatusInternalServerError)
		return
	}
	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "maintainer_deleted",
		Decision:   "allow",
		Reason:     "capability=" + capName,
		FilePath:   "/specs",
	}})
	http.Redirect(w, req, "/specs", http.StatusSeeOther)
}

func handleGetSpecHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}
	rawSlug := chi.URLParam(req, "slug")
	if req.URL.RawPath != "" {
		unescaped, uErr := url.PathUnescape(rawSlug)
		if uErr != nil {
			http.Error(w, "invalid spec slug", http.StatusBadRequest)
			return
		}
		rawSlug = unescaped
	}
	slug := strings.TrimSpace(rawSlug)
	if slug == "" || len(slug) > 128 || strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		http.Error(w, "invalid spec slug", http.StatusBadRequest)
		return
	}
	spec, err := deps.Repo.GetSpecBySlug(req.Context(), slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "failed to load spec", http.StatusInternalServerError)
		return
	}
	bodyText := spec.BodyText
	// Если спецификация привязана к материалу, всегда проверяем ExposureActive и зону confirmed/team,
	// чтобы отозванный или карантинный материал не отображался через предзаполненный spec.BodyText.
	var specAbstractL0, specOverviewL1 string
	if strings.TrimSpace(spec.SourceMaterialID) != "" {
		mat, mErr := deps.Repo.GetMaterial(req.Context(), spec.SourceMaterialID)
		if mErr != nil {
			if errors.Is(mErr, store.ErrNotFound) {
				http.NotFound(w, req)
				return
			}
			http.Error(w, "failed to load spec material", http.StatusInternalServerError)
			return
		}
		if mat == nil || mat.Exposure != contracts.ExposureActive || (mat.Zone != contracts.ZoneConfirmed && mat.Zone != contracts.ZoneTeam) {
			http.NotFound(w, req)
			return
		}
		if strings.TrimSpace(bodyText) == "" {
			bodyText = mat.BodyText
		}
		specAbstractL0 = strings.TrimSpace(mat.AbstractL0)
		specOverviewL1 = strings.TrimSpace(mat.OverviewL1)
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = spec.Slug
	}
	if specAbstractL0 == "" || specOverviewL1 == "" {
		detL0, detL1 := store.ExtractDeterministicTiers(title, bodyText, nil)
		if specAbstractL0 == "" {
			specAbstractL0 = detL0
		}
		if specOverviewL1 == "" {
			specOverviewL1 = detL1
		}
	}
	overviewHTML, _, _ := renderEditorialMarkdown(specOverviewL1)
	var relatedDecisions []relatedDecisionView
	if approvedProps, pErr := deps.Repo.ListProposals(req.Context(), contracts.ProposalApproved); pErr == nil {
		for _, pr := range approvedProps {
			if pr.SpecID != spec.ID {
				continue
			}
			l0, _ := store.ExtractDeterministicTiers(pr.Title, pr.BodyText, nil)
			relatedDecisions = append(relatedDecisions, relatedDecisionView{
				Title:      pr.Title,
				VikingURI:  "viking://resources/team/decisions/" + pr.ID + ".md",
				ShortSHA:   shortSHA(pr.BlobSHA256),
				AbstractL0: l0,
			})
		}
	}
	renderBody := stripDuplicateLeadingH1(bodyText, title)
	bodyHTML, toc, err := renderEditorialMarkdown(renderBody)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	canOpenDecision := spec.Status != contracts.SpecApproved && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return specDetailPageTmpl.Execute(buf, specDetailPageView{
			Shell:            buildNavShellForAuth(req.Context(), deps.Repo, res),
			TOC:              toc,
			Slug:             spec.Slug,
			Title:            title,
			Status:           string(spec.Status),
			Revision:         spec.Revision,
			CurrentSHA256:    spec.CurrentSHA256,
			ShortSHA:         shortSHA(spec.CurrentSHA256),
			ApprovedBy:       spec.ApprovedBy,
			ApprovedSHA256:   spec.ApprovedSHA256,
			UpdatedAt:        spec.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			BodyHTML:         bodyHTML,
			AbstractL0:       specAbstractL0,
			OverviewHTML:     overviewHTML,
			RelatedDecisions: relatedDecisions,
			CanOpenDecision:  canOpenDecision,
			CanonicalPath:    "/s/" + url.PathEscape(spec.Slug),
			OpenDecisionPath: "/s/" + url.PathEscape(spec.Slug) + "/open-decision",
			CSRFToken:        csrf,
		})
	})
}

// stripDuplicateLeadingH1 убирает первый содержательный Markdown-блок H1 при рендеринге /s/{slug},
// если его видимый текст совпадает с заголовком страницы (не изменяя исходный документ в хранилище).
func stripDuplicateLeadingH1(body, title string) string {
	want := strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if want == "" || strings.TrimSpace(body) == "" {
		return body
	}
	work := strings.TrimPrefix(body, "\uFEFF")
	work = strings.ReplaceAll(work, "\r\n", "\n")
	src := []byte(work)
	doc := safeMarkdown.Parser().Parse(text.NewReader(src))
	first := doc.FirstChild()
	if first == nil {
		return body
	}
	h, ok := first.(*ast.Heading)
	if !ok || h.Level != 1 {
		return body
	}
	var textBuf strings.Builder
	_ = ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Text:
			textBuf.Write(node.Segment.Value(src))
			if node.SoftLineBreak() || node.HardLineBreak() {
				textBuf.WriteByte(' ')
			}
		case *ast.String:
			textBuf.Write(node.Value)
		}
		return ast.WalkContinue, nil
	})
	got := strings.Join(strings.Fields(strings.TrimSpace(textBuf.String())), " ")
	if !strings.EqualFold(got, want) {
		return body
	}
	lines := h.Lines()
	if lines.Len() == 0 {
		return body
	}
	end := lines.At(lines.Len() - 1).Stop
	for end < len(src) && src[end] != '\n' {
		end++
	}
	if end < len(src) && src[end] == '\n' {
		end++
	}
	// Если это Setext-заголовок (Title\n===), пропускаем также строку подчеркивания ===.
	if end < len(src) {
		nextEnd := end
		for nextEnd < len(src) && src[nextEnd] != '\n' {
			nextEnd++
		}
		if isSetextH1Underline(string(src[end:nextEnd])) {
			end = nextEnd
			if end < len(src) && src[end] == '\n' {
				end++
			}
		}
	}
	restLines := strings.Split(string(src[end:]), "\n")
	for len(restLines) > 0 && strings.TrimSpace(restLines[0]) == "" {
		restLines = restLines[1:]
	}
	return strings.Join(restLines, "\n")
}

func isSetextH1Underline(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	spaces := 0
	for spaces < len(trimmed) && trimmed[spaces] == ' ' {
		spaces++
	}
	if spaces > 3 || spaces >= len(trimmed) {
		return false
	}
	for i := spaces; i < len(trimmed); i++ {
		if trimmed[i] != '=' {
			return false
		}
	}
	return true
}

func nonEmptyPrefix(prefix, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	return prefix + val
}
