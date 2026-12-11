package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func validatePostTaskMessageInput(deps Dependencies, actor *store.Actor, in *PostTaskMessageInput) error {
	if actor == nil || actor.Role == contracts.RoleViewer {
		return huma.Error403Forbidden("viewer role cannot post task messages")
	}
	if deps.Scanner == nil {
		return huma.Error503ServiceUnavailable("scanner unavailable")
	}
	var sizeBuf bytes.Buffer
	enc := json.NewEncoder(&sizeBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(in.Body); err != nil || sizeBuf.Len() > maxActionPageBodyBytes {
		return huma.Error422UnprocessableEntity("task message payload invalid or too large")
	}
	if !scanTextClean(deps.Scanner,
		in.Body.IdempotencyKey,
		in.Body.ToAddress,
		in.Body.RecipientSessionID,
		in.Body.RecipientWorktreeKey,
		in.Body.RequirementRef,
		in.Body.VersionRef,
		in.Body.Capability,
		in.Body.BodyMarkdown,
	) {
		return huma.Error422UnprocessableEntity("remove sensitive data or PII from message content")
	}
	return nil
}

func resolveParentTaskMessageContext(ctx context.Context, deps Dependencies, actor *store.Actor, taskID string, in *PostTaskMessageInput) (audience, reqRef, verRef, capability string, err error) {
	audience = strings.TrimSpace(in.Body.Audience)
	if audience == "" {
		audience = store.AudienceTeam
	}
	reqRef = strings.TrimSpace(in.Body.RequirementRef)
	verRef = strings.TrimSpace(in.Body.VersionRef)
	capability = strings.TrimSpace(in.Body.Capability)
	if parentID := strings.TrimSpace(in.Body.ParentID); parentID != "" {
		parent, pErr := deps.Repo.GetTaskMessage(ctx, parentID)
		if pErr != nil {
			if errors.Is(pErr, store.ErrNotFound) {
				return "", "", "", "", huma.Error404NotFound("parent message not found")
			}
			return "", "", "", "", huma.Error500InternalServerError("lookup parent message failed")
		}
		// Сначала проверяем ACL, затем принадлежность задаче, возвращая единый 404 (без existence oracle).
		if !canAccessTaskMail(ctx, deps.Repo, actor, parent.Audience, parent.AuthorActorID, parent.RecipientActorID, parent.TaskID, actionPageActorIDs(ctx, deps.Repo, parent.ActionPageID)...) || parent.TaskID != taskID {
			return "", "", "", "", huma.Error404NotFound("parent message not found")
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
		if capability == "" {
			capability = parent.Capability
		}
	}
	return audience, reqRef, verRef, capability, nil
}

func makePostTaskMessageHandler(deps Dependencies) func(context.Context, *PostTaskMessageInput) (*PostTaskMessageOutput, error) {
	return func(ctx context.Context, in *PostTaskMessageInput) (*PostTaskMessageOutput, error) {
		actor := actorFromCtx(ctx)
		if err := validatePostTaskMessageInput(deps, actor, in); err != nil {
			return nil, err
		}

		task, err := deps.Repo.GetTask(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("lookup task failed")
		}

		audience, reqRef, verRef, capability, err := resolveParentTaskMessageContext(ctx, deps, actor, task.ID, in)
		if err != nil {
			return nil, err
		}

		recipient := strings.TrimSpace(in.Body.RecipientActorID)
		rawRecipientSession := strings.TrimSpace(in.Body.RecipientSessionID)
		recipientSession := contracts.SanitizeAgentSession(rawRecipientSession)
		if rawRecipientSession != "" && recipientSession == "" {
			return nil, huma.Error422UnprocessableEntity("invalid recipient_session_id")
		}
		rawRecipientWorktree := strings.TrimSpace(in.Body.RecipientWorktreeKey)
		recipientWorktree := contracts.SanitizeWorktreeKey(rawRecipientWorktree)
		if rawRecipientWorktree != "" && recipientWorktree == "" {
			return nil, huma.Error422UnprocessableEntity("invalid recipient_worktree_key")
		}

		recipientKind := ""
		toAddress := ""
		recipientAgentKind := ""
		var activeLeases []store.AgentLease
		loadActiveLeases := func() []store.AgentLease {
			if activeLeases != nil {
				return activeLeases
			}
			leases, lErr := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200})
			if lErr == nil {
				activeLeases = leases
			} else {
				activeLeases = []store.AgentLease{}
			}
			return activeLeases
		}

		if rawTo := strings.TrimSpace(in.Body.ToAddress); rawTo != "" {
			parsedTo, parseErr := contracts.ParseMailAddress(rawTo)
			if parseErr != nil {
				return nil, huma.Error422UnprocessableEntity("invalid to_address")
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
				for _, l := range loadActiveLeases() {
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
				if recipientWorktree == "" && strings.Contains(parsedTo.Target, "/") {
					recipientWorktree = contracts.SanitizeWorktreeKey(parsedTo.Target)
				}
				if recipient == "" && !strings.Contains(parsedTo.Target, "/") {
					recipient = parsedTo.Target
				}
			case contracts.MailRecipientTeam:
				recipient = ""
				recipientSession = ""
				recipientWorktree = ""
			case contracts.MailRecipientSystem:
				recipient = ""
				recipientSession = ""
				recipientWorktree = ""
			}
		}

		if (recipient == "" || recipientSession == "" || recipientWorktree == "" || recipientAgentKind == "") && (recipientSession != "" || recipientWorktree != "") {
			for _, l := range loadActiveLeases() {
				if recipient != "" && strings.TrimSpace(l.ActorID) != recipient {
					continue
				}
				matched := false
				if recipientSession != "" && strings.TrimSpace(l.SessionID) == recipientSession {
					matched = true
				} else if recipientSession == "" && recipientWorktree != "" && contracts.SanitizeWorktreeKey(l.WorktreeKey) == recipientWorktree {
					matched = true
				}
				if !matched {
					continue
				}
				if recipient == "" {
					recipient = strings.TrimSpace(l.ActorID)
				}
				if recipientSession == "" {
					recipientSession = contracts.SanitizeAgentSession(l.SessionID)
				}
				if recipientWorktree == "" {
					recipientWorktree = contracts.SanitizeWorktreeKey(l.WorktreeKey)
				}
				if recipientAgentKind == "" {
					recipientAgentKind = contracts.SanitizeAgentKind(l.AgentKind)
				}
				break
			}
		}
		if recipient == "" && capability != "" {
			resolved, _ := resolveMaintainerActor(ctx, deps.Repo, capability, task.ID)
			recipient = resolved
		}
		kind := strings.TrimSpace(in.Body.Kind)
		if kind == "" {
			if strings.TrimSpace(in.Body.ParentID) != "" {
				kind = store.TaskMessageKindReply
			} else {
				kind = store.TaskMessageKindQuestion
			}
		}
		if kind == store.TaskMessageKindDraftAnswer && recipient == "" {
			resolved, _ := resolveMaintainerActor(ctx, deps.Repo, capability, task.ID)
			recipient = resolved
			if recipient == "" {
				return nil, huma.Error422UnprocessableEntity("draft_answer requires a resolvable maintainer or recipient_actor_id")
			}
		}
		if recipient != "" {
			recActor, err := deps.Repo.GetActorByID(ctx, recipient)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("recipient actor not found")
				}
				return nil, huma.Error500InternalServerError("lookup recipient failed")
			}
			if !recActor.Active || recActor.Role == contracts.RoleViewer {
				return nil, huma.Error422UnprocessableEntity("recipient actor must be active and non-viewer")
			}
		}

		exec := executorFromCtx(ctx)
		var authorKind string
		authorAgent := ""
		authorSession := ""
		switch {
		case authModeFromCtx(ctx) == "cookie":
			authorKind = store.TaskMessageAuthorHuman
		case exec.Kind == contracts.ExecutorAgent:
			authorKind = store.TaskMessageAuthorAgent
			authorAgent = exec.AgentKind
			authorSession = exec.SessionID
		case exec.ExplicitHuman:
			authorKind = store.TaskMessageAuthorHuman
		default:
			authorKind = store.TaskMessageAuthorAgent
		}

		authorWorktree := ""
		if authorKind == store.TaskMessageAuthorAgent && authorSession != "" {
			for _, l := range loadActiveLeases() {
				if strings.TrimSpace(l.SessionID) == authorSession {
					authorWorktree = contracts.SanitizeWorktreeKey(l.WorktreeKey)
					if authorAgent == "" {
						authorAgent = contracts.SanitizeAgentKind(l.AgentKind)
					}
					break
				}
			}
		}
		derivedFrom, derivedTo, derivedRecipientKind := contracts.DeriveTaskMessageAddresses(
			authorKind, actor.ID, authorAgent, authorWorktree,
			recipientKind, recipient, recipientAgentKind, recipientWorktree,
		)
		fromAddress := derivedFrom
		if toAddress == "" {
			toAddress = derivedTo
		}
		if recipientKind == "" {
			recipientKind = derivedRecipientKind
		}

		msg := store.TaskMessage{
			TaskID:               task.ID,
			ParentID:             strings.TrimSpace(in.Body.ParentID),
			IdempotencyKey:       strings.TrimSpace(in.Body.IdempotencyKey),
			AuthorActorID:        actor.ID,
			AuthorKind:           authorKind,
			AuthorAgent:          authorAgent,
			AuthorSession:        authorSession,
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
			Capability:           capability,
			BodyMarkdown:         in.Body.BodyMarkdown,
		}

		// Обычная реплика reply без recipient_session_id НЕ эмитит пробуждающее SSE-событие (анти-петля).
		// Адресный reply с recipient_session_id (отличным от author_session) или от человека к агенту
		// эмитит metadata-only событие для доставки ответа обратно целевой сессии (под защитой лимита max_peer_turns=4).
		// Для draft_answer событие эмитится ПОСЛЕ создания и привязки L2 ActionPage, чтобы payload содержал action_page_id.
		var ev *contracts.Event
		isAddressedPeerReply := kind == store.TaskMessageKindReply && recipientSession != "" && recipientSession != authorSession
		isHumanWakingMessage := authorKind == store.TaskMessageAuthorHuman && kind != store.TaskMessageKindStatusNote && kind != store.TaskMessageKindDraftAnswer
		if kind == store.TaskMessageKindQuestion || kind == store.TaskMessageKindHandoff || kind == store.TaskMessageKindConsult || isAddressedPeerReply || isHumanWakingMessage {
			payload := map[string]any{
				"task_id":            task.ID,
				"ticket_key":         task.TicketKey,
				"parent_id":          msg.ParentID,
				"author_actor_id":    actor.ID,
				"author_kind":        authorKind,
				"from_address":       fromAddress,
				"to_address":         toAddress,
				"recipient_kind":     recipientKind,
				"recipient_actor_id": recipient,
				"kind":               kind,
				"requirement_ref":    msg.RequirementRef,
				"version_ref":        msg.VersionRef,
				"audience":           audience,
				"thread_path":        resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task),
				"web_url":            resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task),
			}
			if authorSession != "" {
				payload["author_session"] = authorSession
			}
			if recipientSession != "" {
				payload["recipient_session_id"] = recipientSession
			}
			if recipientWorktree != "" {
				payload["recipient_worktree_key"] = recipientWorktree
			}
			if subAddrs, subSessions, subWTs := collectTaskSubscriberTargets(ctx, deps.Repo, task.ID); len(subAddrs) > 0 || len(subSessions) > 0 || len(subWTs) > 0 {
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
				payload["visible_actors"] = collectRestrictedAudienceActors(ctx, deps.Repo, actor.ID, recipient, task.ID)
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

		created, isNew, err := deps.Repo.PostTaskMessage(ctx, msg, ev)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrPeerConsultTurnLimit):
				return nil, huma.Error409Conflict("peer_consult_turn_limit_reached: max 4 consecutive agent turns without human reply; escalate to a human via action_page or question")
			case errors.Is(err, store.ErrConsultQuotaExceeded):
				return nil, huma.Error429TooManyRequests("agent consult hourly quota exceeded for recipient")
			case errors.Is(err, store.ErrRateLimited):
				return nil, huma.Error429TooManyRequests("agent mail quota exceeded for recipient")
			case errors.Is(err, store.ErrConsultHopLimit):
				return nil, huma.Error422UnprocessableEntity("consult hop limit exceeded (max_hops=2)")
			case errors.Is(err, store.ErrConsultCycle):
				return nil, huma.Error422UnprocessableEntity("consult cycle detected in delegation chain")
			case errors.Is(err, store.ErrConsultSelf):
				return nil, huma.Error422UnprocessableEntity("consult requires a different target recipient")
			case errors.Is(err, store.ErrConflict):
				return nil, huma.Error409Conflict("idempotency key conflict with different content")
			case errors.Is(err, store.ErrTaskMessageInput):
				return nil, huma.Error422UnprocessableEntity("invalid task message fields")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("referenced task or parent message not found")
			default:
				return nil, huma.Error500InternalServerError("post task message failed")
			}
		}

		actionPageID := created.ActionPageID
		actionPageURL := ""
		if created.Kind == store.TaskMessageKindDraftAnswer && actionPageID == "" {
			linkedPageID, linkErr := createDraftAnswerSignoffPage(ctx, deps, task, actor, exec, &created, authorKind, recipient, capability)
			if linkErr != nil {
				return nil, linkErr
			}
			actionPageID = linkedPageID
		}
		if actionPageID != "" {
			actionPageURL = resolveActionPageIDCanonicalURLWithFallback(ctx, deps.Repo, actionPageID)
		}

		canonicalThreadPath := resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task)
		canonicalMsgPath := resolveTaskAnchorURLWithFallback(ctx, deps.Repo, task, created.TaskID, "msg-", created.ID)
		if isNew {
			autoSubscribeTaskMessageParticipants(ctx, deps.Repo, created)
			auditAgent, auditSession := auditAgentAndSession(ctx)
			if authorKind == store.TaskMessageAuthorAgent && auditAgent == "cli" {
				auditAgent = "agent"
			}
			_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    actor.ID,
				AgentKind:  auditAgent,
				SessionID:  auditSession,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "task_message.posted",
				Decision:   "allow",
				Audience:   created.Audience,
				Reason:     "kind=" + created.Kind,
				FilePath:   canonicalMsgPath,
				FileSHA256: created.ContentSHA256,
			}})
		}

		wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
		dto := toTaskMessageDTOWithPath(created, latestWorkflowVersion(wf), canonicalMsgPath)
		out := &PostTaskMessageOutput{}
		out.Body.Message = dto
		out.Body.ThreadPath = canonicalThreadPath
		out.Body.MessagePath = dto.MessagePath
		out.Body.ActionPageID = actionPageID
		out.Body.ActionPageURL = actionPageURL
		return out, nil
	}
}

func createDraftAnswerSignoffPage(
	ctx context.Context,
	deps Dependencies,
	task *contracts.Task,
	actor *store.Actor,
	exec contracts.ExecutorIdentity,
	created *store.TaskMessage,
	authorKind, recipient, capability string,
) (string, error) {
	pageExecKind := string(contracts.ExecutorHuman)
	pageAgentKind := ""
	pageSessionID := ""
	if exec.Kind == contracts.ExecutorAgent {
		pageExecKind = string(contracts.ExecutorAgent)
		pageAgentKind = exec.AgentKind
		pageSessionID = exec.SessionID
	}
	subtitle := fmt.Sprintf("Черновик ответа от %s -- требуется подпись мейнтейнера (%s)", actor.ID, recipient)
	if capability != "" {
		subtitle = fmt.Sprintf("capability=%s | черновик от %s -- требуется подпись %s", capability, actor.ID, recipient)
	}
	body := "## Черновик ответа (`draft_answer`)\n\n" + strings.TrimSpace(created.BodyMarkdown) + "\n\n---\n\nПодтвердите, скорректируйте или отклоните черновик. Только человек-мейнтейнер может подписать ответ."
	signPage := store.ActionPage{
		IdempotencyKey:   "draft-answer-" + created.ID,
		Kind:             store.ActionPageKindSignoff,
		GateLevel:        store.GateLevelL2,
		TaskID:           task.ID,
		CreatedBy:        actor.ID,
		CreatedByKind:    pageExecKind,
		CreatedByAgent:   pageAgentKind,
		CreatedBySession: pageSessionID,
		RecipientActorID: recipient,
		Audience:         created.Audience,
		ParentMessageID:  created.ID,
		Capability:       created.Capability,
		RequirementRef:   created.RequirementRef,
		VersionRef:       created.VersionRef,
		Title:            fmt.Sprintf("Подписать черновик ответа (%s)", taskDisplayLabel(task)),
		Subtitle:         subtitle,
		BodyMarkdown:     body,
		Mode:             store.ActionPageModeSingle,
		AllowComment:     true,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Утвердить и подписать ответ", Description: "Опубликовать черновик как подписанное решение мейнтейнера", Style: "primary"},
			{ID: "E", Label: "Изменить / запросить доработку", Description: "Вернуть черновик на правку с вашими замечаниями", Style: "secondary"},
			{ID: "R", Label: "Отклонить черновик", Description: "Не публиковать предложенный ответ", Style: "danger"},
		},
	}
	page, pageIsNew, pageErr := deps.Repo.CreateActionPage(ctx, signPage)
	if pageErr != nil {
		return "", huma.Error500InternalServerError("create draft_answer signoff page failed")
	}
	if page.ParentMessageID != created.ID {
		return "", huma.Error409Conflict("incompatible open action page collided with draft_answer")
	}
	if linkErr := deps.Repo.SetTaskMessageActionPage(ctx, created.ID, page.ID); linkErr != nil {
		return "", huma.Error500InternalServerError("link draft_answer signoff page failed")
	}
	created.ActionPageID = page.ID
	if pageIsNew {
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "action_page.created",
			Decision:   "allow",
			Audience:   page.Audience,
			Reason:     "kind=signoff gate=L2",
			FilePath:   "/pages/" + page.ID,
			FileSHA256: page.ContentSHA256,
		}})
		draftPayload := map[string]any{
			"message_id":         created.ID,
			"task_id":            task.ID,
			"parent_id":          created.ParentID,
			"author_actor_id":    actor.ID,
			"author_kind":        authorKind,
			"recipient_actor_id": recipient,
			"kind":               created.Kind,
			"action_page_id":     page.ID,
			"requirement_ref":    created.RequirementRef,
			"version_ref":        created.VersionRef,
			"audience":           created.Audience,
			"thread_path":        "/tasks/" + task.ID,
		}
		if created.Audience == store.AudienceRestricted {
			draftPayload["visible_actors"] = collectRestrictedAudienceActors(ctx, deps.Repo, actor.ID, recipient, task.ID)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventTaskMessagePosted,
			EntityID: created.ID,
			Summary:  fmt.Sprintf("Task %s draft_answer from %s to %s", taskDisplayLabel(task), actor.ID, recipient),
			Payload:  draftPayload,
		})
	}
	return page.ID, nil
}

func makeListTaskMessagesHandler(deps Dependencies) func(context.Context, *ListTaskMessagesInput) (*ListTaskMessagesOutput, error) {
	return func(ctx context.Context, in *ListTaskMessagesInput) (*ListTaskMessagesOutput, error) {
		actor := actorFromCtx(ctx)
		task, err := deps.Repo.GetTask(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("lookup task failed")
		}
		msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
			TaskID:        task.ID,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: actor.Role == contracts.RoleAdmin,
			EnforceACL:    true,
			Limit:         in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list task messages failed")
		}
		wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
		latestVer := latestWorkflowVersion(wf)
		reviewPath := ""
		if wf.Pending != nil {
			reviewBase := resolveReviewCanonicalURLWithFallback(ctx, deps.Repo, task, task.ID)
			if preview, err := decisionBody(task.ID, wf); err == nil {
				reviewPath = reviewBase + "?snapshot=" + store.HashBytes([]byte(preview))
			} else {
				reviewPath = reviewBase
			}
		}

		dtos := make([]TaskMessageDTO, 0, len(msgs))
		for _, m := range msgs {
			msgPath := resolveTaskAnchorURLWithFallback(ctx, deps.Repo, task, m.TaskID, "msg-", m.ID)
			dtos = append(dtos, toTaskMessageDTOWithPath(m, latestVer, msgPath))
		}
		out := &ListTaskMessagesOutput{}
		out.Body.TaskID = task.ID
		out.Body.TaskLabel = taskDisplayLabel(task)
		out.Body.LatestVersion = latestVer
		out.Body.ThreadPath = resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, task)
		out.Body.ReviewPath = reviewPath
		out.Body.Messages = dtos
		return out, nil
	}
}

func makeGetInboxHandler(deps Dependencies) func(context.Context, *GetInboxInput) (*GetInboxOutput, error) {
	return func(ctx context.Context, in *GetInboxInput) (*GetInboxOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		scope := normalizeInboxScope(in.Scope)
		gate := normalizeGateFilter(in.Gate)
		items, err := buildUnifiedInbox(ctx, deps.Repo, actor, scope, gate, strings.TrimSpace(in.TaskID), strings.TrimSpace(in.Q), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("build inbox failed")
		}
		out := &GetInboxOutput{}
		out.Body.ActorID = actor.ID
		out.Body.Scope = scope
		out.Body.Items = items
		return out, nil
	}
}
