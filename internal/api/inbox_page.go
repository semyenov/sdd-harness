package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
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
	rawFilterTaskID := strings.TrimSpace(req.URL.Query().Get("task_id"))
	filterTaskID := ""
	filterTaskLabel := ""
	if rawFilterTaskID != "" {
		if parsed, parseErr := uuid.Parse(rawFilterTaskID); parseErr == nil {
			filterTaskID = parsed.String()
			if t, tErr := deps.Repo.GetTask(req.Context(), filterTaskID); tErr == nil && t != nil {
				filterTaskLabel = taskDisplayLabel(t)
			}
			if filterTaskLabel == "" {
				filterTaskLabel = shortSHA(filterTaskID)
			}
		}
	}
	items, err := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, scope, rawFilterTaskID, 100)
	if err != nil {
		http.Error(w, "failed to load inbox", http.StatusInternalServerError)
		return
	}

	viewItems := make([]inboxItemView, 0, len(items))
	for _, it := range items {
		typeLabel := "Тред"
		switch it.ItemType {
		case "action_page":
			typeLabel = "Вопрос / Выбор"
		case "review":
			typeLabel = "Согласование"
		}
		statusLabel := ""
		isAnswered := false
		if it.ItemType == "action_page" {
			if it.Status == store.ActionPageStatusAnswered {
				statusLabel = "Отвечен"
				isAnswered = true
			} else {
				statusLabel = "Открыт"
			}
		}
		refLabel := formatRefVersionLabel(it.RequirementRef, it.VersionRef)
		viewItems = append(viewItems, inboxItemView{
			TypeLabel:        typeLabel,
			ItemType:         it.ItemType,
			StatusLabel:      statusLabel,
			IsAnswered:       isAnswered,
			ResponseSummary:  it.ResponseSummary,
			TaskLabel:        it.TaskLabel,
			Title:            it.Title,
			Subtitle:         it.Subtitle,
			URLPath:          it.URLPath,
			AuthorActorID:    it.AuthorActorID,
			RecipientActorID: it.RecipientActorID,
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
	view := inboxPageView{
		ActorID:         res.Actor.ID,
		ActorName:       actorName,
		Scope:           scope,
		FilterTaskID:    filterTaskID,
		FilterTaskLabel: filterTaskLabel,
		Items:           viewItems,
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return inboxPageTmpl.Execute(buf, view)
	})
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
	reqRef := strings.TrimSpace(req.PostForm.Get("requirement_ref"))
	verRef := strings.TrimSpace(req.PostForm.Get("version_ref"))
	if body == "" {
		renderErr(http.StatusUnprocessableEntity, "Введите текст ответа.")
		return
	}
	if deps.Scanner == nil {
		renderErr(http.StatusServiceUnavailable, "scanner unavailable")
		return
	}
	if !scanTextClean(deps.Scanner, body, reqRef, verRef, recipient) {
		renderErr(http.StatusUnprocessableEntity, "Удалите секреты или персональные данные из текста ответа.")
		return
	}

	if _, err := deps.Repo.GetTask(req.Context(), taskID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	audience := store.AudienceTeam
	if parentID != "" {
		parent, err := deps.Repo.GetTaskMessage(req.Context(), parentID)
		if err != nil || !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, parent.Audience, parent.AuthorActorID, parent.RecipientActorID, parent.TaskID, actionPageActorIDs(req.Context(), deps.Repo, parent.ActionPageID)...) || parent.TaskID != taskID {
			renderErr(http.StatusNotFound, "Родительская реплика не найдена.")
			return
		}
		if parent.Audience == store.AudienceRestricted {
			audience = store.AudienceRestricted
		}
		if reqRef == "" {
			reqRef = parent.RequirementRef
		}
		if verRef == "" {
			verRef = parent.VersionRef
		}
		if recipient == "" && parent.AuthorActorID != res.Actor.ID {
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

	created, isNew, err := deps.Repo.PostTaskMessage(req.Context(), store.TaskMessage{
		TaskID:           taskID,
		ParentID:         parentID,
		AuthorActorID:    res.Actor.ID,
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: recipient,
		Audience:         audience,
		Kind:             store.TaskMessageKindReply,
		RequirementRef:   reqRef,
		VersionRef:       verRef,
		BodyMarkdown:     body,
		CreatedAt:        time.Now().UTC(),
	}, nil)
	if err != nil {
		renderErr(http.StatusUnprocessableEntity, "Не удалось сохранить ответ.")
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
			Reason:     "kind=" + created.Kind + " audience=" + created.Audience,
			FilePath:   "/t/" + created.TaskID + "#msg-" + created.ID,
			FileSHA256: created.ContentSHA256,
		}})
	}

	http.Redirect(w, req, "/t/"+taskID+"#msg-"+created.ID, http.StatusSeeOther)
}

func buildTaskThreadView(ctx context.Context, deps Dependencies, taskID string, res *authResult, errMsg string) (threadPageView, int, error) {
	task, err := deps.Repo.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return threadPageView{}, http.StatusNotFound, err
		}
		return threadPageView{}, http.StatusInternalServerError, err
	}
	msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 500})
	if err != nil {
		return threadPageView{}, http.StatusInternalServerError, err
	}
	wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
	latestVer := latestWorkflowVersion(wf)
	reviewPath := ""
	if wf.Pending != nil {
		if preview, pErr := decisionBody(task.ID, wf); pErr == nil {
			reviewPath = "/review/" + task.ID + "?snapshot=" + store.HashBytes([]byte(preview))
		} else {
			reviewPath = "/review/" + task.ID
		}
	}

	// Фильтруем сообщения по единому ACL (без existence oracle: пустой видимый список отдает 200 OK).
	visible := make([]store.TaskMessage, 0, len(msgs))
	var hasRestricted bool
	for _, m := range msgs {
		if !canAccessTaskMail(ctx, deps.Repo, res.Actor, m.Audience, m.AuthorActorID, m.RecipientActorID, task.ID, actionPageActorIDs(ctx, deps.Repo, m.ActionPageID)...) {
			continue
		}
		if m.Audience == store.AudienceRestricted {
			hasRestricted = true
		}
		visible = append(visible, m)
	}

	ordered := orderThreadMessagesTree(visible)
	msgViews := make([]threadMessageView, 0, len(ordered))
	for _, item := range ordered {
		m := item.msg
		bodyHTML, rErr := renderSafeMarkdown(m.BodyMarkdown)
		if rErr != nil {
			return threadPageView{}, http.StatusInternalServerError, rErr
		}
		quote := buildQuoteSnippet(m.BodyMarkdown)
		msgViews = append(msgViews, threadMessageView{
			ID:               m.ID,
			ShortID:          shortSHA(m.ID),
			ParentID:         m.ParentID,
			Depth:            item.depth,
			AuthorActorID:    m.AuthorActorID,
			AuthorKind:       m.AuthorKind,
			RecipientActorID: m.RecipientActorID,
			AudienceLabel:    audienceLabel(m.Audience),
			IsRestricted:     m.Audience == store.AudienceRestricted,
			Kind:             m.Kind,
			RefLabel:         formatRefVersionLabel(m.RequirementRef, m.VersionRef),
			VersionRef:       m.VersionRef,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(m.VersionRef, latestVer),
			ActionPagePath:   nonEmptyPrefix("/p/", m.ActionPageID),
			DecisionID:       m.DecisionID,
			BodyHTML:         bodyHTML,
			QuoteText:        quote,
			CreatedAt:        m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	// Открытые страницы действий по задаче (также фильтруем по ACL).
	openPages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		TaskID: task.ID,
		Status: store.ActionPageStatusOpen,
		Limit:  20,
	})
	var openPageLinks []threadOpenPageView
	for _, p := range openPages {
		if !canAccessTaskMail(ctx, deps.Repo, res.Actor, p.Audience, p.CreatedBy, p.RecipientActorID, task.ID) {
			continue
		}
		openPageLinks = append(openPageLinks, threadOpenPageView{
			Title:            p.Title,
			Path:             "/p/" + p.ID,
			RecipientActorID: p.RecipientActorID,
			RefLabel:         formatRefVersionLabel(p.RequirementRef, p.VersionRef),
			StaleVersion:     isStaleVersionRef(p.VersionRef, latestVer),
		})
	}

	canReply := res != nil && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	csrfToken := ""
	if res != nil && res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}

	visLabel := "Видно команде"
	if hasRestricted {
		visLabel = "Содержит ограниченные реплики"
	}
	return threadPageView{
		TaskID:        task.ID,
		TaskLabel:     taskDisplayLabel(task),
		TaskTitle:     task.Title,
		LatestVersion: latestVer,
		ReviewPath:    reviewPath,
		AudienceLabel: visLabel,
		OpenPages:     openPageLinks,
		Messages:      msgViews,
		CanReply:      canReply,
		CSRFToken:     csrfToken,
		ErrorMessage:  errMsg,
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
	tasks, err := deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 200})
	if err != nil {
		http.Error(w, "failed to list tasks", http.StatusInternalServerError)
		return
	}
	pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{Limit: 200})
	if err != nil {
		http.Error(w, "failed to list action pages", http.StatusInternalServerError)
		return
	}
	msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{Limit: 500})
	if err != nil {
		http.Error(w, "failed to list task messages", http.StatusInternalServerError)
		return
	}

	taskByID := make(map[string]*contracts.Task, len(tasks))
	wfByID := make(map[string]store.Workflow, len(tasks))
	for i := range tasks {
		t := tasks[i]
		taskByID[t.ID] = &t
		if wf, wErr := deps.Repo.ReadWorkflow(ctx, t.ID); wErr == nil {
			wfByID[t.ID] = wf
		}
	}
	pageByID := make(map[string]*store.ActionPage, len(pages))
	for i := range pages {
		cp := pages[i]
		pageByID[cp.ID] = &cp
	}
	getPageCached := func(id string) *store.ActionPage {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil
		}
		if p, ok := pageByID[id]; ok {
			return p
		}
		p, pErr := deps.Repo.GetActionPage(ctx, id)
		if pErr != nil {
			pageByID[id] = nil
			return nil
		}
		cp := p
		pageByID[id] = &cp
		return &cp
	}
	canAccess := func(audience, authorID, recipientID, taskID, actionPageID string) bool {
		if res.Actor == nil || !res.Actor.Active {
			return false
		}
		if res.Actor.Role == contracts.RoleAdmin {
			return true
		}
		aud := strings.TrimSpace(audience)
		if aud == "" || aud == store.AudienceTeam {
			return true
		}
		if res.Actor.ID == strings.TrimSpace(authorID) || res.Actor.ID == strings.TrimSpace(recipientID) {
			return true
		}
		if p := getPageCached(actionPageID); p != nil {
			if res.Actor.ID == strings.TrimSpace(p.CreatedBy) || res.Actor.ID == strings.TrimSpace(p.RecipientActorID) {
				return true
			}
		}
		if t := taskByID[taskID]; t != nil {
			if res.Actor.ID == strings.TrimSpace(t.CreatedBy) || res.Actor.ID == strings.TrimSpace(t.AssigneeActorID) {
				return true
			}
		}
		wf := wfByID[taskID]
		if wf.Pending != nil && res.Actor.ID == strings.TrimSpace(wf.Pending.Reviewer) {
			return true
		}
		for _, a := range wf.Assignments {
			if res.Actor.ID == strings.TrimSpace(a.Assignee) {
				return true
			}
		}
		return false
	}

	openPagesByTask := make(map[string]int)
	totalPagesByTask := make(map[string]int)
	for _, p := range pages {
		if p.TaskID == "" || !canAccess(p.Audience, p.CreatedBy, p.RecipientActorID, p.TaskID, "") {
			continue
		}
		totalPagesByTask[p.TaskID]++
		if p.Status == store.ActionPageStatusOpen {
			openPagesByTask[p.TaskID]++
		}
	}
	msgsByTask := make(map[string]int)
	for _, m := range msgs {
		if m.TaskID == "" || !canAccess(m.Audience, m.AuthorActorID, m.RecipientActorID, m.TaskID, m.ActionPageID) {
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

	items := make([]taskOverviewItemView, 0, len(tasks))
	for _, t := range tasks {
		wf := wfByID[t.ID]
		latestVer := latestWorkflowVersion(wf)
		reviewPath := ""
		if wf.Pending != nil {
			if preview, pErr := decisionBody(t.ID, wf); pErr == nil {
				reviewPath = "/review/" + t.ID + "?snapshot=" + store.HashBytes([]byte(preview))
			}
		}
		items = append(items, taskOverviewItemView{
			ID:              t.ID,
			TicketKey:       t.TicketKey,
			Title:           t.Title,
			Description:     truncateSnippet(t.Description, 180),
			Status:          string(t.Status),
			AssigneeActorID: t.AssigneeActorID,
			CreatedBy:       t.CreatedBy,
			LatestVersion:   latestVer,
			ThreadPath:      "/t/" + t.ID,
			ArchivePath:     "/inbox?scope=all&task_id=" + t.ID,
			ReviewPath:      reviewPath,
			OpenPageCount:   openPagesByTask[t.ID],
			TotalPageCount:  totalPagesByTask[t.ID],
			MessageCount:    msgsByTask[t.ID],
			UpdatedAt:       t.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return tasksPageTmpl.Execute(buf, tasksOverviewPageView{
			ActorID:   res.Actor.ID,
			ActorName: actorName,
			Items:     items,
		})
	})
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
	specs, err := deps.Repo.ListSpecs(req.Context())
	if err != nil {
		http.Error(w, "failed to list specs", http.StatusInternalServerError)
		return
	}
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Slug < specs[j].Slug
	})
	items := make([]specOverviewItemView, 0, len(specs))
	for _, s := range specs {
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = s.Slug
		}
		items = append(items, specOverviewItemView{
			Slug:       s.Slug,
			Title:      title,
			Status:     string(s.Status),
			Revision:   s.Revision,
			ShortSHA:   shortSHA(s.CurrentSHA256),
			ApprovedBy: s.ApprovedBy,
			URLPath:    "/s/" + url.PathEscape(s.Slug),
			UpdatedAt:  s.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return specsPageTmpl.Execute(buf, specsOverviewPageView{
			ActorID:   res.Actor.ID,
			ActorName: actorName,
			Items:     items,
		})
	})
}

func handleGetSpecHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	if _, err := authenticateHTTPRequest(req.Context(), deps.Repo, req); err != nil {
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
	}
	bodyHTML, err := renderSafeMarkdown(bodyText)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = spec.Slug
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return specDetailPageTmpl.Execute(buf, specDetailPageView{
			Slug:           spec.Slug,
			Title:          title,
			Status:         string(spec.Status),
			Revision:       spec.Revision,
			CurrentSHA256:  spec.CurrentSHA256,
			ShortSHA:       shortSHA(spec.CurrentSHA256),
			ApprovedBy:     spec.ApprovedBy,
			ApprovedSHA256: spec.ApprovedSHA256,
			UpdatedAt:      spec.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			BodyHTML:       bodyHTML,
		})
	})
}

func nonEmptyPrefix(prefix, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	return prefix + val
}
