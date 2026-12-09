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
)

func handleGetTaskThreadHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
		return
	}
	taskID := parsed.String()

	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	viewFilter := normalizeThreadViewFilter(req.URL.Query().Get("view"))
	view, status, err := buildTaskThreadView(req.Context(), deps, taskID, res, viewFilter, "")
	if err != nil {
		if status == http.StatusNotFound {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return threadPageTmpl.Execute(buf, buildTaskThreadRenderView(view))
	})
}

func handlePostTaskThreadReplyHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
		return
	}
	taskID := parsed.String()

	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusUnauthorized, "")
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		renderErrorPage(w, req, deps, http.StatusForbidden, "Требуется активная браузерная сессия.")
		return
	}
	if res.Actor == nil || res.Actor.Role == contracts.RoleViewer {
		renderErrorPage(w, req, deps, http.StatusForbidden, "У роли «Наблюдатель» нет прав на изменение.")
		return
	}

	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Не удалось прочитать данные формы.")
		return
	}
	csrf := strings.TrimSpace(req.PostForm.Get("_csrf"))
	if !constantTimeEqual(csrf, res.Session.CSRFToken) {
		renderErrorPage(w, req, deps, http.StatusForbidden, "Неверный или устаревший CSRF-токен. Обновите страницу и попробуйте снова.")
		return
	}

	renderErr := func(status int, msg string) {
		view, _, bErr := buildTaskThreadView(req.Context(), deps, taskID, res, normalizeThreadViewFilter(req.URL.Query().Get("view")), msg)
		if bErr != nil {
			renderErrorPage(w, req, deps, status, msg)
			return
		}
		renderHTML(w, status, func(buf *bytes.Buffer) error {
			return threadPageTmpl.Execute(buf, buildTaskThreadRenderView(view))
		})
	}

	body := strings.TrimSpace(req.PostForm.Get("body_markdown"))
	parentID := strings.TrimSpace(req.PostForm.Get("parent_id"))
	rawToAddress := strings.TrimSpace(req.PostForm.Get("to_address"))
	recipient := strings.TrimSpace(req.PostForm.Get("recipient_actor_id"))
	rawRecipientSession := strings.TrimSpace(req.PostForm.Get("recipient_session_id"))
	rawRecipientWorktree := strings.TrimSpace(req.PostForm.Get("recipient_worktree_key"))
	if rawToAddress == "" && strings.Contains(recipient, "@") {
		rawToAddress = recipient
		recipient = ""
	}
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
	if !scanTextClean(deps.Scanner, body, reqRef, verRef, recipient, rawToAddress, rawRecipientSession, rawRecipientWorktree) {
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
		// Автоподставляем автора родителя только если поле адресата не было явно передано формой.
		if !req.PostForm.Has("to_address") && !req.PostForm.Has("recipient_actor_id") && rawToAddress == "" && recipient == "" {
			if parent.FromAddress != "" && !contracts.EqualMailAddress(parent.FromAddress, contracts.FormatHumanMailAddress(res.Actor.ID)) {
				rawToAddress = parent.FromAddress
			} else if parent.AuthorActorID != res.Actor.ID && isActiveAssignableActor(req.Context(), deps.Repo, parent.AuthorActorID) {
				recipient = parent.AuthorActorID
			}
		}
	}

	fromAddress := contracts.FormatHumanMailAddress(res.Actor.ID)
	toAddress := ""
	recipientKind := ""
	recipientSession := contracts.SanitizeAgentSession(rawRecipientSession)
	recipientWorktree := contracts.SanitizeWorktreeKey(rawRecipientWorktree)
	recipientAgentKind := ""

	if rawToAddress != "" {
		parsedTo, parseErr := contracts.ParseMailAddress(rawToAddress)
		if parseErr != nil {
			renderErr(http.StatusUnprocessableEntity, "Некорректный адрес получателя.")
			return
		}
		toAddress = parsedTo.Raw
		recipientKind = parsedTo.Kind
		switch parsedTo.Kind {
		case contracts.MailRecipientHuman:
			if recipient == "" {
				recipient = parsedTo.Local
			}
		case contracts.MailRecipientAgent:
			recipientAgentKind = parsedTo.Local
			if leases, lErr := deps.Repo.ListAgentLeases(req.Context(), store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); lErr == nil {
				for _, l := range leases {
					wt := contracts.SanitizeWorktreeKey(l.WorktreeKey)
					if wt != "" && wt == parsedTo.Target && (contracts.SanitizeAgentKind(l.AgentKind) == "" || contracts.SanitizeAgentKind(l.AgentKind) == parsedTo.Local) {
						if recipient == "" {
							recipient = strings.TrimSpace(l.ActorID)
						}
						if recipientSession == "" {
							recipientSession = contracts.SanitizeAgentSession(l.SessionID)
						}
						if recipientWorktree == "" {
							recipientWorktree = wt
						}
						break
					}
				}
			}
			if recipientWorktree == "" && strings.Contains(parsedTo.Target, "/") {
				recipientWorktree = contracts.SanitizeWorktreeKey(parsedTo.Target)
			}
			if recipient == "" && !strings.Contains(parsedTo.Target, "/") {
				recipient = parsedTo.Target
			}
		case contracts.MailRecipientTeam, contracts.MailRecipientSystem:
			recipient = ""
			recipientSession = ""
			recipientWorktree = ""
		}
	}
	if toAddress == "" {
		_, derivedTo, derivedKind := contracts.DeriveTaskMessageAddresses(
			store.TaskMessageAuthorHuman, res.Actor.ID, "", "",
			recipientKind, recipient, recipientAgentKind, recipientWorktree,
		)
		toAddress = derivedTo
		recipientKind = derivedKind
	}
	// Проверка self-send по каноническому адресу: admin@human -> admin@human сбрасывается в team@all,
	// а admin@human -> agy@<worktree> сохраняет адресата.
	if contracts.EqualMailAddress(fromAddress, toAddress) {
		recipient = ""
		recipientSession = ""
		recipientWorktree = ""
		recipientKind = contracts.MailRecipientTeam
		toAddress = contracts.MailAddressTeamAll
	}
	if recipient != "" {
		recActor, err := deps.Repo.GetActorByID(req.Context(), recipient)
		if err != nil || recActor == nil || !recActor.Active || recActor.Role == contracts.RoleViewer {
			renderErr(http.StatusUnprocessableEntity, "Указанный адресат недоступен.")
			return
		}
	}

	// Любое не-status_note сообщение от человека публикует metadata-only SSE-уведомление
	// всем активным и подписанным агентским сессиям контекста задачи.
	var ev *contracts.Event
	if kind != store.TaskMessageKindStatusNote {
		payload := map[string]any{
			"task_id":            task.ID,
			"ticket_key":         task.TicketKey,
			"parent_id":          parentID,
			"author_actor_id":    res.Actor.ID,
			"author_kind":        store.TaskMessageAuthorHuman,
			"from_address":       fromAddress,
			"to_address":         toAddress,
			"recipient_kind":     recipientKind,
			"recipient_actor_id": recipient,
			"kind":               kind,
			"requirement_ref":    reqRef,
			"version_ref":        verRef,
			"audience":           audience,
			"thread_path":        "/tasks/" + task.ID,
		}
		if recipientSession != "" {
			payload["recipient_session_id"] = recipientSession
		}
		if recipientWorktree != "" {
			payload["recipient_worktree_key"] = recipientWorktree
		}
		if subAddrs, subSessions, subWTs := collectTaskSubscriberTargets(req.Context(), deps.Repo, task.ID); len(subAddrs) > 0 || len(subSessions) > 0 || len(subWTs) > 0 {
			if len(subAddrs) > 0 {
				payload["subscriber_addresses"] = subAddrs
			}
			if len(subSessions) > 0 {
				payload["subscriber_sessions"] = subSessions
			}
			if len(subWTs) > 0 {
				payload["subscriber_worktrees"] = subWTs
			}
		}
		if audience == store.AudienceRestricted {
			payload["visible_actors"] = collectRestrictedAudienceActors(req.Context(), deps.Repo, res.Actor.ID, recipient, task.ID, extraRestrictedActors...)
		}
		summary := fmt.Sprintf("Task %s %s from %s", taskDisplayLabel(task), kind, fromAddress)
		if toAddress != "" {
			summary += " to " + toAddress
		}
		ev = &contracts.Event{
			Kind:    contracts.EventTaskMessagePosted,
			Summary: summary,
			Payload: payload,
		}
	}

	created, isNew, err := deps.Repo.PostTaskMessage(req.Context(), store.TaskMessage{
		TaskID:               taskID,
		ParentID:             parentID,
		AuthorActorID:        res.Actor.ID,
		AuthorKind:           store.TaskMessageAuthorHuman,
		FromAddress:          fromAddress,
		ToAddress:            toAddress,
		RecipientKind:        recipientKind,
		RecipientActorID:     recipient,
		RecipientSessionID:   recipientSession,
		RecipientWorktreeKey: recipientWorktree,
		Audience:             audience,
		Kind:                 kind,
		RequirementRef:       reqRef,
		VersionRef:           verRef,
		BodyMarkdown:         body,
		CreatedAt:            time.Now().UTC(),
	}, ev)
	if err != nil {
		renderErr(http.StatusUnprocessableEntity, "Не удалось сохранить сообщение.")
		return
	}
	if isNew {
		autoSubscribeTaskMessageParticipants(req.Context(), deps.Repo, created)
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
			FilePath:   "/tasks/" + created.TaskID + "#msg-" + created.ID,
			FileSHA256: created.ContentSHA256,
		}})
	}

	http.Redirect(w, req, "/tasks/"+taskID+"#msg-"+created.ID, http.StatusSeeOther)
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

func normalizeThreadViewFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "docs":
		return "docs"
	case "messages":
		return "messages"
	default:
		return "all"
	}
}

func buildThreadPipelineSteps(status contracts.TaskStatus, hasPendingReview bool, activeAgents []activeAgentLeaseView) []threadPipelineStepView {
	steps := []threadPipelineStepView{
		{Key: "spec", Label: "Спецификация", State: "upcoming"},
		{Key: "implement", Label: "Реализация", State: "upcoming"},
		{Key: "review", Label: "Ревью", State: "upcoming"},
		{Key: "done", Label: "Завершена", State: "upcoming"},
	}
	if status == contracts.TaskStatusDone || status == contracts.TaskStatusArchived {
		for i := range steps {
			steps[i].State = "done"
			steps[i].IsDone = true
		}
		return steps
	}

	curIdx := 0
	if status == contracts.TaskStatusInReview || hasPendingReview {
		curIdx = 2
	} else if len(activeAgents) > 0 {
		switch contracts.SDDPhase(strings.ToLower(strings.TrimSpace(activeAgents[0].Phase))) {
		case contracts.PhaseReview:
			curIdx = 2
		case contracts.PhaseImplement:
			curIdx = 1
		case contracts.PhaseSpec:
			curIdx = 0
		default:
			if status == contracts.TaskStatusInProgress {
				curIdx = 1
			}
		}
	} else if status == contracts.TaskStatusInProgress {
		curIdx = 1
	}

	for i := range steps {
		switch {
		case i < curIdx:
			steps[i].State = "done"
			steps[i].IsDone = true
		case i == curIdx:
			steps[i].State = "current"
			steps[i].IsCurrent = true
		default:
			steps[i].State = "upcoming"
		}
	}
	return steps
}

func buildTaskThreadView(ctx context.Context, deps Dependencies, taskID string, res *authResult, viewFilter, errMsg string) (threadPageView, int, error) {
	viewFilter = normalizeThreadViewFilter(viewFilter)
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
	var humanRecipientOptions []threadRecipientOptionView
	if actors, aErr := deps.Repo.ListActors(ctx); aErr == nil {
		for _, a := range actors {
			if strings.TrimSpace(a.Name) != "" {
				actorNames[a.ID] = strings.TrimSpace(a.Name)
			}
			if a.Active && a.Role != contracts.RoleViewer && (res == nil || res.Actor == nil || a.ID != res.Actor.ID) {
				addr := contracts.FormatHumanMailAddress(a.ID)
				if addr == "" {
					continue
				}
				label := addr
				if strings.TrimSpace(a.Name) != "" && strings.TrimSpace(a.Name) != a.ID {
					label = strings.TrimSpace(a.Name) + " (" + addr + ")"
				}
				humanRecipientOptions = append(humanRecipientOptions, threadRecipientOptionView{
					ID:    addr,
					Label: label,
				})
			}
		}
	}
	sort.Slice(humanRecipientOptions, func(i, j int) bool {
		return humanRecipientOptions[i].Label < humanRecipientOptions[j].Label
	})

	wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
	latestVer := latestWorkflowVersion(wf)
	reviewPath := ""
	if wf.Pending != nil {
		if preview, pErr := decisionBody(task.ID, wf); pErr == nil {
			reviewPath = "/reviews/" + task.ID + "?snapshot=" + store.HashBytes([]byte(preview))
		} else {
			reviewPath = "/reviews/" + task.ID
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
	pageTimes := make([]time.Time, 0, len(visiblePages))
	for _, p := range visiblePages {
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
			Path:                "/pages/" + p.ID,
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
			ResponseSummary:     respSummary,
			ResponseComment:     respComment,
			ResponseAnnotations: respAnns,
			ResponseTime:        respTime,
			CreatedAt:           p.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
		pageTimes = append(pageTimes, p.CreatedAt)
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
	hasChild := make(map[string]bool, len(ordered))
	for _, item := range ordered {
		if item.msg.ParentID != "" {
			hasChild[item.msg.ParentID] = true
		}
	}
	msgViews := make([]threadMessageView, 0, len(ordered))
	msgTimes := make([]time.Time, 0, len(ordered))
	lastCompactKey := ""
	for _, item := range ordered {
		m := item.msg
		isCompactL0 := m.Kind == "status_note" && item.depth == 0 && !hasChild[m.ID] && m.ActionPageID == ""
		compactKey := ""
		if isCompactL0 {
			compactKey = m.AuthorActorID + "\x00" + strings.TrimSpace(m.BodyMarkdown)
			if len(msgViews) > 0 && msgViews[len(msgViews)-1].IsCompactL0 && lastCompactKey == compactKey {
				msgViews[len(msgViews)-1].RepeatCount++
				msgViews[len(msgViews)-1].CreatedAt = m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC")
				msgTimes[len(msgTimes)-1] = m.CreatedAt
				continue
			}
		}
		lastCompactKey = compactKey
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
			FromAddress:      m.FromAddress,
			ToAddress:        m.ToAddress,
			RecipientKind:    m.RecipientKind,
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
			ActionPagePath:   nonEmptyPrefix("/pages/", m.ActionPageID),
			DecisionID:       m.DecisionID,
			BodyHTML:         bodyHTML,
			QuoteText:        quote,
			ReplyExcerpt:     excerpt,
			CreatedAt:        m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			IsCompactL0:      isCompactL0,
			RepeatCount:      1,
		})
		msgTimes = append(msgTimes, m.CreatedAt)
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
				URLPath:    "/specs/" + url.PathEscape(sp.Slug),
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
	var activeAgents []activeAgentLeaseView
	var recipientOptions []threadRecipientOptionView
	if leases, lErr := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{
		TaskID:     task.ID,
		ActiveOnly: true,
		Limit:      10,
	}); lErr == nil && len(leases) > 0 {
		activeAgents, _ = buildActiveAgentLeaseViewsFromLeases(ctx, deps.Repo, res, actorNames, allPages, leases, false)
		seenAgentAddr := make(map[string]bool, len(leases))
		for _, l := range leases {
			addr := contracts.FormatAgentMailAddress(l.AgentKind, l.WorktreeKey, l.ActorID)
			if addr == "" || seenAgentAddr[addr] {
				continue
			}
			seenAgentAddr[addr] = true
			recipientOptions = append(recipientOptions, threadRecipientOptionView{
				ID:    addr,
				Label: "Агент: " + addr,
			})
		}
	}
	recipientOptions = append(recipientOptions, humanRecipientOptions...)
	pipelineSteps := buildThreadPipelineSteps(task.Status, wf.Pending != nil, activeAgents)

	var decisionNotes []threadMessageView
	for _, m := range msgViews {
		if m.Kind == store.TaskMessageKindDecisionNote {
			decisionNotes = append(decisionNotes, m)
		}
	}
	docsCount := len(taskPages) + len(handoffViews) + len(decisionNotes)
	messagesCount := len(msgViews)
	timeline := buildThreadTimeline(viewFilter, taskPages, pageTimes, msgViews, msgTimes)

	shell := buildNavShellForAuth(ctx, deps.Repo, res)
	shell.BreadcrumbTitle = taskDisplayLabel(task)
	shell.BreadcrumbSubtitle = task.Title
	shell.BreadcrumbStatus = taskStatusLabel(task.Status)
	switch strings.ToLower(string(task.Status)) {
	case "done":
		shell.BreadcrumbTone = "ok"
	case "in_review":
		shell.BreadcrumbTone = "accent"
	default:
		shell.BreadcrumbTone = "warn"
	}

	subs, _ := deps.Repo.ListTaskSubscriptions(ctx, task.ID)
	currentHumanAddr := contracts.FormatHumanMailAddress(currentActorID)
	isSubscribed := false
	for _, s := range subs {
		if contracts.EqualMailAddress(s.SubscriberAddress, currentHumanAddr) {
			isSubscribed = true
			break
		}
	}
	canToggleSub := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil

	return threadPageView{
		Shell:                 shell,
		TOC:                   threadTOC,
		TaskID:                task.ID,
		TaskLabel:             taskDisplayLabel(task),
		TaskTitle:             task.Title,
		TaskDescriptionHTML:   descHTML,
		TaskStatusLabel:       taskStatusLabel(task.Status),
		TaskCreatedByName:     displayActorName(actorNames, task.CreatedBy),
		TaskAssigneeName:      displayActorName(actorNames, task.AssigneeActorID),
		LatestVersion:         latestVer,
		ReviewPath:            reviewPath,
		AudienceLabel:         visLabel,
		PipelineSteps:         pipelineSteps,
		ActiveAgents:          activeAgents,
		View:                  viewFilter,
		ViewAllURL:            "/tasks/" + task.ID,
		ViewDocsURL:           "/tasks/" + task.ID + "?view=docs",
		ViewMessagesURL:       "/tasks/" + task.ID + "?view=messages",
		DocsCount:             docsCount,
		MessagesCount:         messagesCount,
		DecisionNotes:         decisionNotes,
		TaskPages:             taskPages,
		Handoffs:              handoffViews,
		Messages:              msgViews,
		Timeline:              timeline,
		RecipientOptions:      recipientOptions,
		CurrentActorID:        currentActorID,
		CanReply:              canReply,
		CSRFToken:             csrfToken,
		ErrorMessage:          errMsg,
		TaskContextItems:      taskContextItems,
		SourceProposalID:      task.SourceProposalID,
		Subscriptions:         subs,
		IsSubscribed:          isSubscribed,
		CanToggleSubscription: canToggleSub,
	}, http.StatusOK, nil
}

type threadPageRenderView struct {
	threadPageView
	NextAction *nextActionView
}

func buildTaskThreadRenderView(view threadPageView) threadPageRenderView {
	waitingPagePath := ""
	hasConflict := false
	for _, ag := range view.ActiveAgents {
		if waitingPagePath == "" && strings.TrimSpace(ag.WaitingPagePath) != "" {
			waitingPagePath = strings.TrimSpace(ag.WaitingPagePath)
		}
		if strings.TrimSpace(ag.ConflictSummary) != "" {
			hasConflict = true
		}
	}
	if waitingPagePath == "" {
		for i := len(view.TaskPages) - 1; i >= 0; i-- {
			p := view.TaskPages[i]
			if !p.IsAnswered && !p.IsClosed && strings.TrimSpace(p.Path) != "" {
				waitingPagePath = strings.TrimSpace(p.Path)
				break
			}
		}
	}
	hasOpenHandoff := false
	for _, h := range view.Handoffs {
		if h.Status == store.TaskHandoffStatusOpen {
			hasOpenHandoff = true
			break
		}
	}
	handoffPath := "#task-handoffs"
	if view.View == "messages" && strings.TrimSpace(view.ViewDocsURL) != "" {
		handoffPath = view.ViewDocsURL + "#task-handoffs"
	}
	taskPath := ""
	if strings.TrimSpace(view.TaskID) != "" {
		taskPath = "/tasks/" + strings.TrimSpace(view.TaskID)
	}
	return threadPageRenderView{
		threadPageView: view,
		NextAction: resolveNextAction(nextActionInput{
			TaskPath:        taskPath,
			WaitingPagePath: waitingPagePath,
			HasOpenHandoff:  hasOpenHandoff,
			HandoffPath:     handoffPath,
			HasConflict:     hasConflict,
		}),
	}
}

type orderedThreadMsg struct {
	msg   store.TaskMessage
	depth int
}

type threadTimelineBlock struct {
	kind   string // "checkpoint" or "message"
	sortAt time.Time
	sortID string
	items  []threadTimelineItemView
}

func buildThreadTimeline(viewFilter string, taskPages []threadTaskPageView, pageTimes []time.Time, msgViews []threadMessageView, msgTimes []time.Time) []threadTimelineItemView {
	includePages := viewFilter != "messages"
	includeAllMessages := viewFilter != "docs"
	includeDecisionNotesOnly := viewFilter == "docs"

	var blocks []threadTimelineBlock
	if includePages {
		for i := range taskPages {
			p := taskPages[i]
			var ts time.Time
			if i < len(pageTimes) {
				ts = pageTimes[i]
			}
			blocks = append(blocks, threadTimelineBlock{
				kind:   "checkpoint",
				sortAt: ts,
				sortID: p.ID,
				items: []threadTimelineItemView{{
					Kind: "checkpoint",
					Page: &p,
				}},
			})
		}
	}

	if includeAllMessages {
		for i := 0; i < len(msgViews); {
			m := msgViews[i]
			var ts time.Time
			if i < len(msgTimes) {
				ts = msgTimes[i]
			}
			block := threadTimelineBlock{
				kind:   "message",
				sortAt: ts,
				sortID: m.ID,
				items: []threadTimelineItemView{{
					Kind:    "message",
					Message: &m,
				}},
			}
			i++
			for i < len(msgViews) && msgViews[i].Depth > 0 {
				child := msgViews[i]
				block.items = append(block.items, threadTimelineItemView{
					Kind:    "message",
					Message: &child,
				})
				i++
			}
			blocks = append(blocks, block)
		}
	} else if includeDecisionNotesOnly {
		for i := range msgViews {
			if msgViews[i].Kind != store.TaskMessageKindDecisionNote {
				continue
			}
			m := msgViews[i]
			var ts time.Time
			if i < len(msgTimes) {
				ts = msgTimes[i]
			}
			blocks = append(blocks, threadTimelineBlock{
				kind:   "message",
				sortAt: ts,
				sortID: m.ID,
				items: []threadTimelineItemView{{
					Kind:    "message",
					Message: &m,
				}},
			})
		}
	}

	sort.SliceStable(blocks, func(i, j int) bool {
		if !blocks[i].sortAt.Equal(blocks[j].sortAt) {
			return blocks[i].sortAt.Before(blocks[j].sortAt)
		}
		if blocks[i].kind != blocks[j].kind {
			return blocks[i].kind == "checkpoint"
		}
		return blocks[i].sortID < blocks[j].sortID
	})

	out := make([]threadTimelineItemView, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, b.items...)
	}
	return out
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
