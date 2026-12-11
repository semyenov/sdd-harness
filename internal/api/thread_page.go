package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func handleGetTaskThreadHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	rawParam := strings.TrimSpace(chi.URLParam(req, "task_id"))
	if _, vErr := contracts.ValidateURLLeafIdentifier(rawParam); vErr != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
		return
	}

	if parsed, pErr := uuid.Parse(rawParam); pErr == nil {
		taskID := parsed.String()
		task, tErr := deps.Repo.GetTask(req.Context(), taskID)
		if tErr != nil {
			if errors.Is(tErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if canonical, cErr := resolveTaskCanonicalURL(req.Context(), deps.Repo, task); cErr == nil && canonical != "" {
			writeCanonicalRedirect(w, req, canonical)
			return
		}
		renderTaskThreadHTML(w, req, deps, res, taskID)
		return
	}

	// Non-UUID: case-insensitive ticket_key lookup across accessible tasks.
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
		renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
		return
	case 1:
		t := matches[0]
		if canonical, cErr := resolveTaskCanonicalURL(req.Context(), deps.Repo, &t); cErr == nil && canonical != "" {
			writeCanonicalRedirect(w, req, canonical)
			return
		}
		renderTaskThreadHTML(w, req, deps, res, t.ID)
		return
	default:
		candidates := make([]views.DisambiguationCandidate, 0, len(matches))
		for _, t := range matches {
			proj := resolveTaskProjectKey(req.Context(), deps.Repo, &t)
			canon, cErr := resolveTaskCanonicalURL(req.Context(), deps.Repo, &t)
			if cErr != nil || canon == "" {
				canon = "/tasks/" + t.ID
			}
			candidates = append(candidates, views.DisambiguationCandidate{
				EntityLabel:  "Задача",
				ProjectID:    proj,
				Title:        firstNonEmpty(strings.TrimSpace(t.Title), t.TicketKey, t.ID),
				StatusLabel:  taskStatusLabel(t.Status),
				CanonicalURL: canon,
			})
		}
		renderDisambiguation(
			w, req, deps, res,
			"Выберите задачу",
			"Найдено несколько задач с таким ключом в разных проектах. Выберите нужную задачу.",
			rawParam,
			candidates,
		)
	}
}

func renderTaskThreadHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, taskID string) {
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
	renderTempl(w, req.Context(), http.StatusOK, views.ThreadPage(buildTaskThreadTemplData(view), uiAssets.viewPaths()))
}

func handlePostTaskThreadReplyHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
		return
	}
	handlePostTaskThreadReplyForTaskID(w, req, deps, parsed.String(), "/tasks/"+parsed.String())
}

func handlePostTaskThreadReplyForTaskID(w http.ResponseWriter, req *http.Request, deps Dependencies, taskID, redirectBase string) {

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
		renderTempl(w, req.Context(), status, views.ThreadPage(buildTaskThreadTemplData(view), uiAssets.viewPaths()))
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

	if strings.TrimSpace(redirectBase) == "" {
		redirectBase = "/tasks/" + taskID
	}
	http.Redirect(w, req, redirectBase+"#msg-"+created.ID, http.StatusSeeOther)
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
