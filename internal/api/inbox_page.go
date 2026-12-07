package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerInboxAndThreadHTMLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/inbox", func(w http.ResponseWriter, req *http.Request) {
		handleGetInboxHTML(w, req, deps)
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
	filterTaskID := strings.TrimSpace(req.URL.Query().Get("task_id"))
	items, err := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, scope, filterTaskID, 100)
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
		refLabel := formatRefVersionLabel(it.RequirementRef, it.VersionRef)
		viewItems = append(viewItems, inboxItemView{
			TypeLabel:        typeLabel,
			ItemType:         it.ItemType,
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
		ActorID:      res.Actor.ID,
		ActorName:    actorName,
		Scope:        scope,
		FilterTaskID: filterTaskID,
		Items:        viewItems,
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

func nonEmptyPrefix(prefix, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	return prefix + val
}
