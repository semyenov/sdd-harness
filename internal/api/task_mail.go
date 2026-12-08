package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// TaskMessageDTO расширяет TaskMessage метаданными актуальности версии и явной меткой untrusted_content.
type TaskMessageDTO struct {
	store.TaskMessage
	LatestVersion    string `json:"latest_version,omitempty"`
	StaleVersion     bool   `json:"stale_version,omitempty"`
	UntrustedContent bool   `json:"untrusted_content"`
	MessagePath      string `json:"message_path"`
}

// InboxItem представляет один элемент в едином входящем ящике (/inbox и GET /api/v1/inbox).
type InboxItem struct {
	ItemType         string    `json:"item_type"` // "action_page", "review", "thread"
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id,omitempty"`
	TaskLabel        string    `json:"task_label,omitempty"`
	Title            string    `json:"title"`
	Subtitle         string    `json:"subtitle,omitempty"`
	URLPath          string    `json:"url_path"`
	AuthorActorID    string    `json:"author_actor_id,omitempty"`
	AuthorKind       string    `json:"author_kind,omitempty"`
	AuthorAgent      string    `json:"author_agent,omitempty"`
	RecipientActorID string    `json:"recipient_actor_id,omitempty"`
	Audience         string    `json:"audience"`
	Kind             string    `json:"kind,omitempty"`
	GateLevel        string    `json:"gate_level,omitempty"`
	RequirementRef   string    `json:"requirement_ref,omitempty"`
	VersionRef       string    `json:"version_ref,omitempty"`
	LatestVersion    string    `json:"latest_version,omitempty"`
	StaleVersion     bool      `json:"stale_version,omitempty"`
	MessageCount     int       `json:"message_count,omitempty"`
	Status           string    `json:"status"`
	ResponseSummary  string    `json:"response_summary,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
	// Внутренние метаданные для SSR 1-клик ответа L1 в /inbox (не сериализуются в JSON API).
	PageSHA256  string                   `json:"-"`
	PageMode    string                   `json:"-"`
	PageOptions []store.ActionPageOption `json:"-"`
	PageKind    string                   `json:"-"`
}

type PostTaskMessageInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		ParentID             string `json:"parent_id,omitempty"`
		IdempotencyKey       string `json:"idempotency_key,omitempty" maxLength:"128"`
		RecipientActorID     string `json:"recipient_actor_id,omitempty"`
		RecipientSessionID   string `json:"recipient_session_id,omitempty" maxLength:"128"`
		RecipientWorktreeKey string `json:"recipient_worktree_key,omitempty" maxLength:"180"`
		Audience             string `json:"audience,omitempty" enum:",team,restricted"`
		Kind                 string `json:"kind,omitempty" enum:",question,reply,handoff,status_note,consult,draft_answer"`
		RequirementRef       string `json:"requirement_ref,omitempty" maxLength:"64"`
		VersionRef           string `json:"version_ref,omitempty" maxLength:"64"`
		Capability           string `json:"capability,omitempty" maxLength:"128"`
		BodyMarkdown         string `json:"body_markdown" minLength:"1"`
	}
}

type PostTaskMessageOutput struct {
	Body struct {
		Message       TaskMessageDTO `json:"message"`
		ThreadPath    string         `json:"thread_path"`
		MessagePath   string         `json:"message_path"`
		ActionPageID  string         `json:"action_page_id,omitempty"`
		ActionPageURL string         `json:"action_page_url,omitempty"`
	}
}

type ListTaskMessagesInput struct {
	ID    string `path:"id" format:"uuid"`
	Limit int    `query:"limit"`
}

type ListTaskMessagesOutput struct {
	Body struct {
		TaskID        string           `json:"task_id"`
		TaskLabel     string           `json:"task_label,omitempty"`
		LatestVersion string           `json:"latest_version,omitempty"`
		ReviewPath    string           `json:"review_path,omitempty"`
		Messages      []TaskMessageDTO `json:"messages"`
	}
}

type GetInboxInput struct {
	Scope  string `query:"scope"` // mine (default), waiting, all
	Gate   string `query:"gate"`  // L3, L2, L1, L0
	TaskID string `query:"task_id"`
	Q      string `query:"q"`
	Limit  int    `query:"limit"`
}

type GetInboxOutput struct {
	Body struct {
		ActorID string      `json:"actor_id"`
		Scope   string      `json:"scope"`
		Items   []InboxItem `json:"items"`
	}
}

type UpsertMaintainerInput struct {
	Capability string `path:"capability" minLength:"1" maxLength:"128"`
	Body       struct {
		ReviewerActorID string `json:"reviewer_actor_id" minLength:"1"`
	}
}

type MaintainerOutput struct {
	Body store.CapabilityMaintainer
}

type MaintainerEntry struct {
	Capability      string    `json:"capability"`
	ReviewerActorID string    `json:"reviewer_actor_id"`
	ReviewerName    string    `json:"reviewer_name,omitempty"`
	ReviewerRole    string    `json:"reviewer_role,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type ListMaintainersOutput struct {
	Body struct {
		Maintainers []MaintainerEntry `json:"maintainers"`
	}
}

type DeleteMaintainerInput struct {
	Capability string `path:"capability" minLength:"1" maxLength:"128"`
}

type DeleteMaintainerOutput struct {
	Body struct {
		Capability string `json:"capability"`
		Deleted    bool   `json:"deleted"`
	}
}

type ResolveMaintainerInput struct {
	Capability string `query:"capability"`
	TaskID     string `query:"task_id"`
}

type ResolveMaintainerOutput struct {
	Body struct {
		Capability      string `json:"capability,omitempty"`
		ReviewerActorID string `json:"reviewer_actor_id,omitempty"`
		Source          string `json:"source"` // "maintainer", "task_assignee", "admin_fallback", "none"
	}
}

// canAccessTaskMail реализует единый ACL для HTML-страниц, REST API, /inbox и SSE.
func canAccessTaskMail(ctx context.Context, repo store.Repository, actor *store.Actor, audience, authorID, recipientID, taskID string, extraActorIDs ...string) bool {
	if actor == nil || !actor.Active {
		return false
	}
	if actor.Role == contracts.RoleAdmin {
		return true
	}
	aud := strings.TrimSpace(audience)
	if aud == "" || aud == store.AudienceTeam {
		return true
	}
	for _, allowedID := range collectRestrictedAudienceActors(ctx, repo, authorID, recipientID, taskID, extraActorIDs...) {
		if allowedID == actor.ID {
			return true
		}
	}
	return false
}

func actionPageActorIDs(ctx context.Context, repo store.Repository, actionPageID string) []string {
	actionPageID = strings.TrimSpace(actionPageID)
	if actionPageID == "" || repo == nil {
		return nil
	}
	p, err := repo.GetActionPage(ctx, actionPageID)
	if err != nil {
		return nil
	}
	return []string{p.CreatedBy, p.RecipientActorID}
}

func collectRestrictedAudienceActors(ctx context.Context, repo store.Repository, authorID, recipientID, taskID string, extraActorIDs ...string) []string {
	seen := make(map[string]struct{}, 6+len(extraActorIDs))
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; !dup {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	add(authorID)
	add(recipientID)
	for _, extra := range extraActorIDs {
		add(extra)
	}
	if strings.TrimSpace(taskID) != "" && repo != nil {
		if task, err := repo.GetTask(ctx, taskID); err == nil && task != nil {
			add(task.CreatedBy)
			add(task.AssigneeActorID)
		}
		if wf, err := repo.ReadWorkflow(ctx, taskID); err == nil {
			if wf.Pending != nil {
				add(wf.Pending.Reviewer)
			}
			for _, a := range wf.Assignments {
				add(a.Assignee)
			}
		}
	}
	sort.Strings(out)
	return out
}

// canActorSeeEvent проверяет, имеет ли право подписчик SSE получить событие ev по живому ACL.
func canActorSeeEvent(ctx context.Context, repo store.Repository, actor *store.Actor, ev contracts.Event) bool {
	if actor == nil || !actor.Active {
		return false
	}
	if actor.Role == contracts.RoleAdmin {
		return true
	}
	if ev.Payload == nil {
		return true
	}
	aud, _ := ev.Payload["audience"].(string)
	if strings.TrimSpace(aud) != store.AudienceRestricted {
		return true
	}
	if repo != nil {
		authorID, _ := ev.Payload["author_actor_id"].(string)
		if authorID == "" {
			authorID, _ = ev.Payload["created_by"].(string)
		}
		recipientID, _ := ev.Payload["recipient_actor_id"].(string)
		taskID, _ := ev.Payload["task_id"].(string)
		var extra []string
		for _, key := range []string{"actor_id", "created_by", "author_actor_id"} {
			if id, _ := ev.Payload[key].(string); strings.TrimSpace(id) != "" {
				extra = append(extra, id)
			}
		}
		if pageID, _ := ev.Payload["page_id"].(string); strings.TrimSpace(pageID) != "" {
			extra = append(extra, actionPageActorIDs(ctx, repo, pageID)...)
		}
		return canAccessTaskMail(ctx, repo, actor, aud, authorID, recipientID, taskID, extra...)
	}
	switch raw := ev.Payload["visible_actors"].(type) {
	case []string:
		for _, id := range raw {
			if id == actor.ID {
				return true
			}
		}
	case []any:
		for _, item := range raw {
			if id, ok := item.(string); ok && id == actor.ID {
				return true
			}
		}
	}
	for _, key := range []string{"actor_id", "created_by", "author_actor_id", "recipient_actor_id"} {
		if id, _ := ev.Payload[key].(string); id == actor.ID {
			return true
		}
	}
	return false
}

func latestWorkflowVersion(wf store.Workflow) string {
	if strings.TrimSpace(wf.Draft) != "" {
		return strings.TrimSpace(wf.Draft)
	}
	if strings.TrimSpace(wf.Approved) != "" {
		return strings.TrimSpace(wf.Approved)
	}
	for i := len(wf.Events) - 1; i >= 0; i-- {
		if v := strings.TrimSpace(wf.Events[i].Version); v != "" {
			return v
		}
	}
	return ""
}

func isStaleVersionRef(versionRef, latestVersion string) bool {
	v := strings.TrimSpace(versionRef)
	l := strings.TrimSpace(latestVersion)
	return v != "" && l != "" && v != l
}

func taskDisplayLabel(task *contracts.Task) string {
	if task == nil {
		return ""
	}
	if strings.TrimSpace(task.TicketKey) != "" {
		return strings.TrimSpace(task.TicketKey)
	}
	return strings.TrimSpace(task.Title)
}

func isActiveAssignableActor(ctx context.Context, repo store.Repository, actorID string) bool {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" || repo == nil {
		return false
	}
	a, err := repo.GetActorByID(ctx, actorID)
	return err == nil && a != nil && a.Active && a.Role != contracts.RoleViewer
}

func resolveMaintainerActor(ctx context.Context, repo store.Repository, capability, taskID string) (string, string) {
	capName := strings.TrimSpace(capability)
	if capName != "" {
		if rec, err := repo.GetCapabilityMaintainer(ctx, capName); err == nil && isActiveAssignableActor(ctx, repo, rec.ReviewerActorID) {
			return rec.ReviewerActorID, "maintainer"
		}
	}
	if tid := strings.TrimSpace(taskID); tid != "" {
		if task, err := repo.GetTask(ctx, tid); err == nil && task != nil && isActiveAssignableActor(ctx, repo, task.AssigneeActorID) {
			return strings.TrimSpace(task.AssigneeActorID), "task_assignee"
		}
	}
	if actors, err := repo.ListActors(ctx); err == nil {
		for _, a := range actors {
			if a.Active && a.Role == contracts.RoleAdmin {
				return a.ID, "admin_fallback"
			}
		}
	}
	return "", "none"
}

func recordWorkflowDecisionNote(ctx context.Context, repo store.Repository, taskID, reviewerID, action, version, decisionID, snapshotSHA string, revision int64) {
	if repo == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(reviewerID) == "" {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Подтверждено решение **%s** (rev=%d", action, revision)
	if strings.TrimSpace(version) != "" {
		fmt.Fprintf(&b, ", версия %s", strings.TrimSpace(version))
	}
	reviewLink := "/r/" + taskID
	if sha := strings.TrimSpace(snapshotSHA); sha != "" {
		reviewLink += "?snapshot=" + sha
	}
	fmt.Fprintf(&b, ") через [%s](%s).", reviewLink, reviewLink)

	msg := store.TaskMessage{
		TaskID:         taskID,
		IdempotencyKey: "decision-note/" + strings.TrimSpace(decisionID),
		AuthorActorID:  reviewerID,
		AuthorKind:     store.TaskMessageAuthorSystem,
		Audience:       store.AudienceTeam,
		Kind:           store.TaskMessageKindDecisionNote,
		VersionRef:     strings.TrimSpace(version),
		DecisionID:     strings.TrimSpace(decisionID),
		BodyMarkdown:   b.String(),
	}
	// Системная заметка не эмитит task_message.posted, т.к. уже публикуется workflow.decision_recorded.
	_, _, _ = repo.PostTaskMessage(ctx, msg, nil)
}

func toTaskMessageDTO(m store.TaskMessage, latestVersion string) TaskMessageDTO {
	return TaskMessageDTO{
		TaskMessage:      m,
		LatestVersion:    latestVersion,
		StaleVersion:     isStaleVersionRef(m.VersionRef, latestVersion),
		UntrustedContent: m.AuthorKind != store.TaskMessageAuthorSystem,
		MessagePath:      fmt.Sprintf("/t/%s#msg-%s", m.TaskID, m.ID),
	}
}

func registerTaskMailRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "post-task-message",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{id}/messages",
		Summary:     "Отправить сообщение в асинхронный тред задачи",
	}, func(ctx context.Context, in *PostTaskMessageInput) (*PostTaskMessageOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot post task messages")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		var sizeBuf bytes.Buffer
		enc := json.NewEncoder(&sizeBuf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(in.Body); err != nil || sizeBuf.Len() > maxActionPageBodyBytes {
			return nil, huma.Error422UnprocessableEntity("task message payload invalid or too large")
		}
		if !scanTextClean(deps.Scanner,
			in.Body.IdempotencyKey,
			in.Body.RecipientSessionID,
			in.Body.RecipientWorktreeKey,
			in.Body.RequirementRef,
			in.Body.VersionRef,
			in.Body.Capability,
			in.Body.BodyMarkdown,
		) {
			return nil, huma.Error422UnprocessableEntity("remove sensitive data or PII from message content")
		}

		task, err := deps.Repo.GetTask(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("lookup task failed")
		}

		audience := strings.TrimSpace(in.Body.Audience)
		if audience == "" {
			audience = store.AudienceTeam
		}
		reqRef := strings.TrimSpace(in.Body.RequirementRef)
		verRef := strings.TrimSpace(in.Body.VersionRef)
		capability := strings.TrimSpace(in.Body.Capability)
		if parentID := strings.TrimSpace(in.Body.ParentID); parentID != "" {
			parent, err := deps.Repo.GetTaskMessage(ctx, parentID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return nil, huma.Error404NotFound("parent message not found")
				}
				return nil, huma.Error500InternalServerError("lookup parent message failed")
			}
			// Сначала проверяем ACL, затем принадлежность задаче, возвращая единый 404 (без existence oracle).
			if !canAccessTaskMail(ctx, deps.Repo, actor, parent.Audience, parent.AuthorActorID, parent.RecipientActorID, parent.TaskID, actionPageActorIDs(ctx, deps.Repo, parent.ActionPageID)...) || parent.TaskID != task.ID {
				return nil, huma.Error404NotFound("parent message not found")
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
		if (recipient == "" || recipientSession == "" || recipientWorktree == "") && (recipientSession != "" || recipientWorktree != "") {
			if leases, lErr := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 200}); lErr == nil {
				for _, l := range leases {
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
					break
				}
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
		authorKind := store.TaskMessageAuthorAgent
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

		msg := store.TaskMessage{
			TaskID:               task.ID,
			ParentID:             strings.TrimSpace(in.Body.ParentID),
			IdempotencyKey:       strings.TrimSpace(in.Body.IdempotencyKey),
			AuthorActorID:        actor.ID,
			AuthorKind:           authorKind,
			AuthorAgent:          authorAgent,
			AuthorSession:        authorSession,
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
		// Адресный reply с recipient_session_id (отличным от author_session) эмитит metadata-only событие
		// для доставки ответа обратно целевой сессии (под защитой лимита max_peer_turns=4).
		// Для draft_answer событие эмитится ПОСЛЕ создания и привязки L2 ActionPage, чтобы payload содержал action_page_id.
		var ev *contracts.Event
		isAddressedPeerReply := kind == store.TaskMessageKindReply && recipientSession != "" && recipientSession != authorSession
		if kind == store.TaskMessageKindQuestion || kind == store.TaskMessageKindHandoff || kind == store.TaskMessageKindConsult || isAddressedPeerReply {
			payload := map[string]any{
				"task_id":            task.ID,
				"parent_id":          msg.ParentID,
				"author_actor_id":    actor.ID,
				"author_kind":        authorKind,
				"recipient_actor_id": recipient,
				"kind":               kind,
				"requirement_ref":    msg.RequirementRef,
				"version_ref":        msg.VersionRef,
				"audience":           audience,
				"thread_path":        "/t/" + task.ID,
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
			if audience == store.AudienceRestricted {
				payload["visible_actors"] = collectRestrictedAudienceActors(ctx, deps.Repo, actor.ID, recipient, task.ID)
			}
			summary := fmt.Sprintf("Task %s %s from %s", taskDisplayLabel(task), kind, actor.ID)
			if recipient != "" {
				summary += " to " + recipient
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
				return nil, huma.Error500InternalServerError("create draft_answer signoff page failed")
			}
			if page.ParentMessageID != created.ID {
				return nil, huma.Error409Conflict("incompatible open action page collided with draft_answer")
			}
			if linkErr := deps.Repo.SetTaskMessageActionPage(ctx, created.ID, page.ID); linkErr != nil {
				return nil, huma.Error500InternalServerError("link draft_answer signoff page failed")
			}
			created.ActionPageID = page.ID
			actionPageID = page.ID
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
					FilePath:   "/p/" + page.ID,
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
					"thread_path":        "/t/" + task.ID,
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
		}
		if actionPageID != "" {
			actionPageURL = "/p/" + actionPageID
		}

		if isNew {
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
				FilePath:   fmt.Sprintf("/t/%s#msg-%s", created.TaskID, created.ID),
				FileSHA256: created.ContentSHA256,
			}})
		}

		wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
		dto := toTaskMessageDTO(created, latestWorkflowVersion(wf))
		out := &PostTaskMessageOutput{}
		out.Body.Message = dto
		out.Body.ThreadPath = "/t/" + created.TaskID
		out.Body.MessagePath = dto.MessagePath
		out.Body.ActionPageID = actionPageID
		out.Body.ActionPageURL = actionPageURL
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-task-messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}/messages",
		Summary:     "Прочитать тред переписки задачи с метаданными актуальности версии",
	}, func(ctx context.Context, in *ListTaskMessagesInput) (*ListTaskMessagesOutput, error) {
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
			if preview, err := decisionBody(task.ID, wf); err == nil {
				reviewPath = "/r/" + task.ID + "?snapshot=" + store.HashBytes([]byte(preview))
			} else {
				reviewPath = "/r/" + task.ID
			}
		}

		dtos := make([]TaskMessageDTO, 0, len(msgs))
		for _, m := range msgs {
			dtos = append(dtos, toTaskMessageDTO(m, latestVer))
		}
		out := &ListTaskMessagesOutput{}
		out.Body.TaskID = task.ID
		out.Body.TaskLabel = taskDisplayLabel(task)
		out.Body.LatestVersion = latestVer
		out.Body.ReviewPath = reviewPath
		out.Body.Messages = dtos
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-inbox",
		Method:      http.MethodGet,
		Path:        "/api/v1/inbox",
		Summary:     "Единый список входящих вопросов /p/{id}, согласований /r/{id} и тредов задач",
	}, func(ctx context.Context, in *GetInboxInput) (*GetInboxOutput, error) {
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
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-capability-maintainers",
		Method:      http.MethodGet,
		Path:        "/api/v1/maintainers",
		Summary:     "Получить список мейнтейнеров возможностей (MAINTAINERS)",
	}, func(ctx context.Context, _ *struct{}) (*ListMaintainersOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		recs, err := deps.Repo.ListCapabilityMaintainers(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list maintainers failed")
		}
		actors, _ := deps.Repo.ListActors(ctx)
		actorMap := make(map[string]store.Actor, len(actors))
		for _, a := range actors {
			actorMap[a.ID] = a
		}
		entries := make([]MaintainerEntry, 0, len(recs))
		for _, rec := range recs {
			entry := MaintainerEntry{
				Capability:      rec.Capability,
				ReviewerActorID: rec.ReviewerActorID,
				UpdatedAt:       rec.UpdatedAt,
			}
			if a, ok := actorMap[rec.ReviewerActorID]; ok {
				entry.ReviewerName = strings.TrimSpace(a.Name)
				entry.ReviewerRole = string(a.Role)
			}
			entries = append(entries, entry)
		}
		out := &ListMaintainersOutput{}
		out.Body.Maintainers = entries
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsert-capability-maintainer",
		Method:      http.MethodPut,
		Path:        "/api/v1/maintainers/{capability}",
		Summary:     "Назначить ответственного ревьюера для capability (MAINTAINERS)",
	}, func(ctx context.Context, in *UpsertMaintainerInput) (*MaintainerOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to configure maintainers")
		}
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		if !store.IsValidCapabilityName(in.Capability) {
			return nil, huma.Error422UnprocessableEntity("invalid capability name")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Capability, in.Body.ReviewerActorID) {
			return nil, huma.Error422UnprocessableEntity("maintainer mapping blocked by secret/PII scanner")
		}
		reviewerID := strings.TrimSpace(in.Body.ReviewerActorID)
		reviewer, err := deps.Repo.GetActorByID(ctx, reviewerID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("reviewer actor not found")
			}
			return nil, huma.Error500InternalServerError("lookup reviewer actor failed")
		}
		if !reviewer.Active || reviewer.Role == contracts.RoleViewer {
			return nil, huma.Error422UnprocessableEntity("reviewer actor must be active and non-viewer")
		}
		rec, err := deps.Repo.UpsertCapabilityMaintainer(ctx, in.Capability, reviewerID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("reviewer actor not found")
			}
			if errors.Is(err, store.ErrTaskMessageInput) {
				return nil, huma.Error422UnprocessableEntity("invalid maintainer mapping")
			}
			return nil, huma.Error500InternalServerError("save maintainer failed")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "maintainer_updated",
			Decision:   "allow",
			Reason:     fmt.Sprintf("capability=%s reviewer=%s", rec.Capability, rec.ReviewerActorID),
			FilePath:   "/specs",
		}})
		return &MaintainerOutput{Body: rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-capability-maintainer",
		Method:      http.MethodDelete,
		Path:        "/api/v1/maintainers/{capability}",
		Summary:     "Удалить назначение мейнтейнера для capability (MAINTAINERS)",
	}, func(ctx context.Context, in *DeleteMaintainerInput) (*DeleteMaintainerOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to remove maintainers")
		}
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		if !store.IsValidCapabilityName(in.Capability) {
			return nil, huma.Error422UnprocessableEntity("invalid capability name")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Capability) {
			return nil, huma.Error422UnprocessableEntity("capability blocked by secret/PII scanner")
		}
		deleted, err := deps.Repo.DeleteCapabilityMaintainer(ctx, in.Capability)
		if err != nil {
			if errors.Is(err, store.ErrTaskMessageInput) {
				return nil, huma.Error422UnprocessableEntity("invalid capability name")
			}
			return nil, huma.Error500InternalServerError("delete maintainer failed")
		}
		if !deleted {
			return nil, huma.Error404NotFound("maintainer mapping not found")
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "maintainer_deleted",
			Decision:   "allow",
			Reason:     "capability=" + strings.TrimSpace(in.Capability),
			FilePath:   "/specs",
		}})
		out := &DeleteMaintainerOutput{}
		out.Body.Capability = strings.TrimSpace(in.Capability)
		out.Body.Deleted = true
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resolve-capability-maintainer",
		Method:      http.MethodGet,
		Path:        "/api/v1/maintainers/resolve",
		Summary:     "Определить адресата-ревьюера по capability и задаче",
	}, func(ctx context.Context, in *ResolveMaintainerInput) (*ResolveMaintainerOutput, error) {
		reviewer, source := resolveMaintainerActor(ctx, deps.Repo, in.Capability, in.TaskID)
		out := &ResolveMaintainerOutput{}
		out.Body.Capability = strings.TrimSpace(in.Capability)
		out.Body.ReviewerActorID = reviewer
		out.Body.Source = source
		return out, nil
	})
}

func normalizeInboxScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "waiting":
		return "waiting"
	case "all":
		return "all"
	default:
		return "mine"
	}
}

func normalizeGateFilter(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case store.GateLevelL0:
		return store.GateLevelL0
	case store.GateLevelL1:
		return store.GateLevelL1
	case store.GateLevelL2:
		return store.GateLevelL2
	case store.GateLevelL3:
		return store.GateLevelL3
	default:
		return ""
	}
}

func gateLevelLabel(gate string) string {
	switch strings.ToUpper(strings.TrimSpace(gate)) {
	case store.GateLevelL3:
		return "L3 · Эскалация"
	case store.GateLevelL2:
		return "L2 · Чекпоинт"
	case store.GateLevelL1:
		return "L1 · Уточнение"
	case store.GateLevelL0:
		return "L0 · Инфо"
	default:
		return ""
	}
}

func gatePriorityRank(gate string) int {
	switch strings.ToUpper(strings.TrimSpace(gate)) {
	case store.GateLevelL3:
		return 3
	case store.GateLevelL2:
		return 2
	case store.GateLevelL1:
		return 1
	default:
		return 0
	}
}

func isInboxStatusOpen(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case store.ActionPageStatusOpen, "pending", "active":
		return true
	default:
		return false
	}
}

func buildUnifiedInbox(ctx context.Context, repo store.Repository, actor *store.Actor, scope, gateFilter, filterTaskID, query string, limit int) ([]InboxItem, error) {
	if actor == nil || !actor.Active {
		return []InboxItem{}, nil
	}
	if filterTaskID != "" {
		parsed, err := uuid.Parse(filterTaskID)
		if err != nil {
			return []InboxItem{}, nil
		}
		filterTaskID = parsed.String()
	}
	query = strings.TrimSpace(query)
	qLower := strings.ToLower(query)
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	isAdmin := actor.Role == contracts.RoleAdmin

	// 1. Загружаем задачи и пакетно workflows (без N+1 ReadWorkflow).
	var tasks []contracts.Task
	var err error
	if filterTaskID != "" {
		if t, gErr := repo.GetTask(ctx, filterTaskID); gErr == nil && t != nil {
			tasks = []contracts.Task{*t}
		} else if gErr != nil && !errors.Is(gErr, store.ErrNotFound) {
			return nil, gErr
		}
	} else {
		tasks, err = repo.ListTasks(ctx, store.TaskFilter{Limit: 200})
		if err != nil {
			return nil, err
		}
		if query != "" {
			if qTasks, qErr := repo.ListTasks(ctx, store.TaskFilter{Query: query, Limit: 200}); qErr == nil && len(qTasks) > 0 {
				seenTask := make(map[string]struct{}, len(tasks))
				for i := range tasks {
					seenTask[tasks[i].ID] = struct{}{}
				}
				for _, qt := range qTasks {
					if _, dup := seenTask[qt.ID]; !dup {
						seenTask[qt.ID] = struct{}{}
						tasks = append(tasks, qt)
					}
				}
			}
		}
	}
	taskCache := make(map[string]*contracts.Task, len(tasks))
	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		t := tasks[i]
		taskCache[t.ID] = &t
		taskIDs = append(taskIDs, t.ID)
	}
	wfCache, wfErr := repo.ListWorkflows(ctx, taskIDs)
	if wfErr != nil || wfCache == nil {
		wfCache = make(map[string]store.Workflow)
	}
	getTask := func(id string) *contracts.Task {
		if id == "" {
			return nil
		}
		if t, ok := taskCache[id]; ok {
			return t
		}
		t, _ := repo.GetTask(ctx, id)
		taskCache[id] = t
		return t
	}
	getWorkflow := func(id string) store.Workflow {
		if id == "" {
			return store.Workflow{}
		}
		if wf, ok := wfCache[id]; ok {
			return wf
		}
		wf, _ := repo.ReadWorkflow(ctx, id)
		wfCache[id] = wf
		return wf
	}

	var items []InboxItem

	// 2. Страницы действий /p/{id}: ACL и поиск выполняются на уровне SQL/store ДО LIMIT.
	gateFilter = normalizeGateFilter(gateFilter)
	if gateFilter != store.GateLevelL0 {
		pageStatus := store.ActionPageStatusOpen
		if scope == "all" {
			pageStatus = ""
		}
		pages, err := repo.ListActionPages(ctx, store.ActionPageFilter{
			TaskID:        filterTaskID,
			Status:        pageStatus,
			GateLevel:     gateFilter,
			Query:         query,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			if p.Kind == store.ActionPageKindProposalApprove || p.Kind == store.ActionPageKindSpecApprove {
				if !matchesDecisionPageInboxScope(scope, actor.ID, isAdmin, p.CreatedBy) {
					continue
				}
			} else if !matchesInboxScope(scope, actor.ID, p.CreatedBy, p.RecipientActorID) {
				continue
			}
			task := getTask(p.TaskID)
			latestVer := latestWorkflowVersion(getWorkflow(p.TaskID))
			aud := p.Audience
			if aud == "" {
				aud = store.AudienceTeam
			}
			updatedAt := p.CreatedAt
			respSummary := ""
			if p.Status == store.ActionPageStatusAnswered && p.Response != nil {
				if !p.Response.RespondedAt.IsZero() {
					updatedAt = p.Response.RespondedAt
				}
				respSummary = formatActionPageResponseSummary(p)
			} else if p.Status == store.ActionPageStatusClosed {
				if p.ClosedAt != nil && !p.ClosedAt.IsZero() {
					updatedAt = *p.ClosedAt
				}
				respSummary = formatActionPageClosedSummary(p)
			}
			kind := p.Kind
			if kind == "" || kind == store.ActionPageKindQuestion {
				kind = p.Mode
			}
			gateLvl := p.GateLevel
			if gateLvl == "" {
				gateLvl = store.GateLevelL2
			}
			items = append(items, InboxItem{
				ItemType:         "action_page",
				ID:               p.ID,
				TaskID:           p.TaskID,
				TaskLabel:        taskDisplayLabel(task),
				Title:            p.Title,
				Subtitle:         p.Subtitle,
				URLPath:          "/p/" + p.ID,
				AuthorActorID:    p.CreatedBy,
				AuthorKind:       p.CreatedByKind,
				AuthorAgent:      p.CreatedByAgent,
				RecipientActorID: p.RecipientActorID,
				Audience:         aud,
				Kind:             kind,
				GateLevel:        gateLvl,
				RequirementRef:   p.RequirementRef,
				VersionRef:       p.VersionRef,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(p.VersionRef, latestVer),
				Status:           p.Status,
				ResponseSummary:  respSummary,
				UpdatedAt:        updatedAt,
				PageSHA256:       p.ContentSHA256,
				PageMode:         p.Mode,
				PageOptions:      p.Options,
				PageKind:         p.Kind,
			})
		}
	}

	// 3. Ожидающие формальные решения /r/{task_id} (из пакетного wfCache, без N+1).
	if gateFilter == "" || gateFilter == store.GateLevelL2 {
		for i := range tasks {
			t := tasks[i]
			wf := wfCache[t.ID]
			if wf.Pending == nil {
				continue
			}
			if !matchesInboxScope(scope, actor.ID, t.CreatedBy, wf.Pending.Reviewer) {
				continue
			}
			title := fmt.Sprintf("Согласование (%s): %s", wf.Pending.Action, t.Title)
			if qLower != "" &&
				!strings.Contains(strings.ToLower(title), qLower) &&
				!strings.Contains(strings.ToLower(wf.Pending.Reason), qLower) &&
				!strings.Contains(strings.ToLower(t.TicketKey), qLower) &&
				!strings.Contains(strings.ToLower(t.Title), qLower) {
				continue
			}
			reviewPath := "/r/" + t.ID
			if preview, err := decisionBody(t.ID, wf); err == nil {
				reviewPath += "?snapshot=" + store.HashBytes([]byte(preview))
			}
			latestVer := latestWorkflowVersion(wf)
			items = append(items, InboxItem{
				ItemType:         "review",
				ID:               t.ID,
				TaskID:           t.ID,
				TaskLabel:        taskDisplayLabel(&t),
				Title:            title,
				Subtitle:         wf.Pending.Reason,
				URLPath:          reviewPath,
				AuthorActorID:    t.CreatedBy,
				AuthorKind:       contracts.ExecutorHuman,
				RecipientActorID: wf.Pending.Reviewer,
				Audience:         store.AudienceTeam,
				Kind:             wf.Pending.Action,
				GateLevel:        store.GateLevelL2,
				VersionRef:       wf.Pending.Version,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(wf.Pending.Version, latestVer),
				Status:           "pending",
				UpdatedAt:        t.UpdatedAt,
			})
		}
	}

	// 4. Активные треды task_messages: ACL и поиск q выполняются на уровне SQL/store ДО LIMIT.
	// Вкладка waiting с gate=L0 всегда пуста: L0-заметки не требуют ответа.
	if !(scope == "waiting" && gateFilter == store.GateLevelL0) {
		var msgs []store.TaskMessage
		if gateFilter == store.GateLevelL0 {
			// При gate=L0 запрашиваем status_note и decision_note на уровне store ДО LIMIT 500,
			// чтобы >500 более свежих L1-реплик не вытесняли L0-заметки из выборки.
			statusMsgs, sErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Kind:          store.TaskMessageKindStatusNote,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if sErr != nil {
				return nil, sErr
			}
			decisionMsgs, dErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Kind:          store.TaskMessageKindDecisionNote,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if dErr != nil {
				return nil, dErr
			}
			msgs = make([]store.TaskMessage, 0, len(statusMsgs)+len(decisionMsgs))
			seenL0 := make(map[string]struct{}, len(statusMsgs)+len(decisionMsgs))
			for _, m := range statusMsgs {
				if _, dup := seenL0[m.ID]; !dup {
					seenL0[m.ID] = struct{}{}
					msgs = append(msgs, m)
				}
			}
			for _, m := range decisionMsgs {
				if _, dup := seenL0[m.ID]; !dup {
					seenL0[m.ID] = struct{}{}
					msgs = append(msgs, m)
				}
			}
		} else {
			msgs, err = repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        filterTaskID,
				Query:         query,
				ViewerActorID: actor.ID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         500,
			})
			if err != nil {
				return nil, err
			}
		}
		type threadAgg struct {
			taskID string
			count  int
			latest store.TaskMessage
			msgs   []store.TaskMessage
		}
		threads := make(map[string]*threadAgg)
		for _, m := range msgs {
			agg, ok := threads[m.TaskID]
			if !ok {
				agg = &threadAgg{taskID: m.TaskID, latest: m}
				threads[m.TaskID] = agg
			}
			agg.count++
			agg.msgs = append(agg.msgs, m)
			if m.CreatedAt.After(agg.latest.CreatedAt) || (m.CreatedAt.Equal(agg.latest.CreatedAt) && m.ID > agg.latest.ID) {
				agg.latest = m
			}
		}
		selectNewest := func(candidates []store.TaskMessage) (store.TaskMessage, bool) {
			if len(candidates) == 0 {
				return store.TaskMessage{}, false
			}
			best := candidates[0]
			for _, c := range candidates[1:] {
				if c.CreatedAt.After(best.CreatedAt) || (c.CreatedAt.Equal(best.CreatedAt) && c.ID > best.ID) {
					best = c
				}
			}
			return best, true
		}
		for _, agg := range threads {
			scopeMsgs := agg.msgs
			// Если активен поиск q, подгружаем полный видимый тред и объединяем с найденными сообщениями,
			// чтобы старые совпадения за пределами 500 последних реплик не терялись, а сортировка и счетчик были точными.
			if qLower != "" {
				if fullThread, fErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
					TaskID:        agg.taskID,
					ViewerActorID: actor.ID,
					ViewerIsAdmin: isAdmin,
					EnforceACL:    true,
					Limit:         500,
				}); fErr == nil && len(fullThread) > 0 {
					merged := make([]store.TaskMessage, 0, len(fullThread)+len(agg.msgs))
					seenMsg := make(map[string]struct{}, len(fullThread))
					for _, fm := range fullThread {
						seenMsg[fm.ID] = struct{}{}
						merged = append(merged, fm)
					}
					for _, am := range agg.msgs {
						if _, dup := seenMsg[am.ID]; !dup {
							seenMsg[am.ID] = struct{}{}
							merged = append(merged, am)
						}
					}
					scopeMsgs = merged
				}
			}
			fullLatest, _ := selectNewest(scopeMsgs)
			repliedParents := make(map[string]bool, len(scopeMsgs))
			var nonStatusMsgs []store.TaskMessage
			for _, m := range scopeMsgs {
				if m.Kind != store.TaskMessageKindStatusNote && m.Kind != store.TaskMessageKindDecisionNote {
					nonStatusMsgs = append(nonStatusMsgs, m)
					if m.ParentID != "" {
						repliedParents[m.ParentID] = true
					}
				}
			}
			nonStatusLatest, hasNonStatus := selectNewest(nonStatusMsgs)

			// Выбираем самую свежую реплику, непосредственно совпавшую с q в тексте/метаданных сообщения.
			var textMatchedMsgs []store.TaskMessage
			if qLower != "" {
				for _, m := range agg.msgs {
					isL0 := m.Kind == store.TaskMessageKindStatusNote || m.Kind == store.TaskMessageKindDecisionNote
					if gateFilter == store.GateLevelL0 {
						if !isL0 {
							continue
						}
					} else if (scope == "mine" || scope == "waiting") && isL0 {
						continue
					}
					if taskMessageMatchesText(m, qLower) {
						textMatchedMsgs = append(textMatchedMsgs, m)
					}
				}
			}
			newestTextMatch, hasTextMatch := selectNewest(textMatchedMsgs)

			anchor := fullLatest
			if hasNonStatus && gateFilter != store.GateLevelL0 &&
				(fullLatest.Kind == store.TaskMessageKindStatusNote || fullLatest.Kind == store.TaskMessageKindDecisionNote) {
				anchor = nonStatusLatest
			}
			if hasTextMatch {
				anchor = newestTextMatch
			}
			// Собираем ID сообщений, привязанных к формальным task_handoffs, чтобы не дублировать их в треде/inbox.
			handoffMsgIDs := make(map[string]struct{})
			if taskHandoffs, hErr := repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{TaskID: agg.taskID, Limit: 200}); hErr == nil {
				for _, h := range taskHandoffs {
					if h.MessageID != "" {
						handoffMsgIDs[h.MessageID] = struct{}{}
					}
				}
			}

			task := getTask(agg.taskID)
			if gateFilter == store.GateLevelL0 && (scope == "mine" || scope == "all") {
				taskMatchesQuery := qLower != "" && task != nil &&
					(strings.Contains(strings.ToLower(task.Title), qLower) || strings.Contains(strings.ToLower(task.TicketKey), qLower))
				l0Source := scopeMsgs
				if qLower != "" && !taskMatchesQuery {
					l0Source = textMatchedMsgs
				}
				var l0Candidates []store.TaskMessage
				for _, m := range l0Source {
					if m.Kind == store.TaskMessageKindStatusNote || m.Kind == store.TaskMessageKindDecisionNote {
						l0Candidates = append(l0Candidates, m)
					}
				}
				if len(l0Candidates) == 0 {
					continue
				}
				if !hasTextMatch {
					anchor, _ = selectNewest(l0Candidates)
				}
			} else {
				switch scope {
				case "mine":
					var mineCandidates []store.TaskMessage
					for _, m := range scopeMsgs {
						if m.Kind == store.TaskMessageKindDecisionNote || m.Kind == store.TaskMessageKindStatusNote {
							continue
						}
						if _, isHandoffBacker := handoffMsgIDs[m.ID]; isHandoffBacker {
							continue
						}
						if m.Kind == store.TaskMessageKindDraftAnswer && m.ActionPageID != "" {
							continue
						}
						if m.RecipientActorID == actor.ID {
							if (hasNonStatus && m.ID == nonStatusLatest.ID) || ((m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff || m.Kind == store.TaskMessageKindConsult) && !repliedParents[m.ID]) {
								mineCandidates = append(mineCandidates, m)
							}
						} else if m.RecipientActorID == "" && m.AuthorActorID != actor.ID &&
							(m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff || m.Kind == store.TaskMessageKindConsult) &&
							!repliedParents[m.ID] {
							mineCandidates = append(mineCandidates, m)
						}
					}
					if len(mineCandidates) == 0 {
						continue
					}
					if !hasTextMatch {
						anchor, _ = selectNewest(mineCandidates)
					}
				case "waiting":
					var waitCandidates []store.TaskMessage
					for _, m := range scopeMsgs {
						if _, isHandoffBacker := handoffMsgIDs[m.ID]; isHandoffBacker {
							continue
						}
						if m.Kind == store.TaskMessageKindDraftAnswer && m.ActionPageID != "" {
							continue
						}
						if (m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff || m.Kind == store.TaskMessageKindConsult) &&
							m.AuthorActorID == actor.ID &&
							(m.RecipientActorID == "" || m.RecipientActorID != actor.ID) &&
							!repliedParents[m.ID] {
							waitCandidates = append(waitCandidates, m)
						}
					}
					if len(waitCandidates) == 0 {
						continue
					}
					if !hasTextMatch {
						anchor, _ = selectNewest(waitCandidates)
					}
				}
			}
			latestVer := latestWorkflowVersion(getWorkflow(agg.taskID))
			title := taskDisplayLabel(task)
			if task != nil && task.Title != "" && task.Title != title {
				title = title + ": " + task.Title
			}
			if title == "" {
				title = "Тред " + shortSHA(agg.taskID)
			}
			updatedAt := anchor.CreatedAt
			if updatedAt.IsZero() {
				updatedAt = fullLatest.CreatedAt
			}
			threadGate := store.GateLevelL1
			if anchor.Kind == store.TaskMessageKindStatusNote || anchor.Kind == store.TaskMessageKindDecisionNote {
				threadGate = store.GateLevelL0
			}
			if gateFilter != "" && threadGate != gateFilter {
				continue
			}
			items = append(items, InboxItem{
				ItemType:         "thread",
				ID:               anchor.ID,
				TaskID:           agg.taskID,
				TaskLabel:        taskDisplayLabel(task),
				Title:            title,
				Subtitle:         truncateSnippet(anchor.BodyMarkdown, 140),
				URLPath:          fmt.Sprintf("/t/%s#msg-%s", agg.taskID, anchor.ID),
				AuthorActorID:    anchor.AuthorActorID,
				AuthorKind:       anchor.AuthorKind,
				AuthorAgent:      anchor.AuthorAgent,
				RecipientActorID: anchor.RecipientActorID,
				Audience:         anchor.Audience,
				Kind:             anchor.Kind,
				GateLevel:        threadGate,
				RequirementRef:   anchor.RequirementRef,
				VersionRef:       anchor.VersionRef,
				LatestVersion:    latestVer,
				StaleVersion:     isStaleVersionRef(anchor.VersionRef, latestVer),
				MessageCount:     len(scopeMsgs),
				Status:           "active",
				UpdatedAt:        updatedAt,
			})
		}
	}

	// 5. Открытые формальные передачи задач (task_handoffs) как L2-элементы в /inbox.
	if gateFilter == "" || gateFilter == store.GateLevelL2 {
		hFilter := store.TaskHandoffFilter{
			TaskID: filterTaskID,
			Limit:  100,
		}
		if scope == "mine" {
			hFilter.ToActorID = actor.ID
			hFilter.Status = store.TaskHandoffStatusOpen
		} else if scope == "waiting" {
			hFilter.FromActorID = actor.ID
			hFilter.Status = store.TaskHandoffStatusOpen
		}
		if handoffs, hErr := repo.ListTaskHandoffs(ctx, hFilter); hErr == nil {
			for _, h := range handoffs {
				task := getTask(h.TaskID)
				if qLower != "" {
					hay := strings.ToLower(h.Summary + " " + h.Capability + " " + h.WorktreeKey + " " + h.FromActorID + " " + h.ToActorID)
					if task != nil {
						hay += " " + strings.ToLower(task.TicketKey+" "+task.Title)
					}
					if !strings.Contains(hay, qLower) {
						continue
					}
				}
				title := "Передача задачи"
				if lbl := taskDisplayLabel(task); lbl != "" {
					title += " · " + lbl
				}
				items = append(items, InboxItem{
					ItemType:         "handoff",
					ID:               h.ID,
					TaskID:           h.TaskID,
					TaskLabel:        taskDisplayLabel(task),
					Title:            title,
					Subtitle:         truncateSnippet(h.Summary, 140),
					URLPath:          fmt.Sprintf("/t/%s#handoff-%s", h.TaskID, h.ID),
					AuthorActorID:    h.FromActorID,
					AuthorKind:       h.FromExecutorKind,
					AuthorAgent:      h.FromAgentKind,
					RecipientActorID: h.ToActorID,
					Audience:         store.AudienceTeam,
					Kind:             "handoff",
					GateLevel:        store.GateLevelL2,
					Status:           h.Status,
					UpdatedAt:        h.UpdatedAt,
				})
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		openI := isInboxStatusOpen(items[i].Status)
		openJ := isInboxStatusOpen(items[j].Status)
		if openI != openJ {
			return openI
		}
		if openI {
			rankI := gatePriorityRank(items[i].GateLevel)
			rankJ := gatePriorityRank(items[j].GateLevel)
			if rankI != rankJ {
				return rankI > rankJ
			}
		}
		if !items[i].UpdatedAt.Equal(items[j].UpdatedAt) {
			return items[i].UpdatedAt.After(items[j].UpdatedAt)
		}
		return items[i].ID > items[j].ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []InboxItem{}
	}
	return items, nil
}

func formatActionPageResponseSummary(p store.ActionPage) string {
	if p.Response == nil {
		return ""
	}
	labelByID := make(map[string]string, len(p.Options))
	for _, opt := range p.Options {
		labelByID[opt.ID] = opt.Label
	}
	selected := make([]string, 0, len(p.Response.SelectedIDs))
	for _, id := range p.Response.SelectedIDs {
		if lbl, ok := labelByID[id]; ok && strings.TrimSpace(lbl) != "" {
			selected = append(selected, lbl)
		} else if strings.TrimSpace(id) != "" {
			selected = append(selected, id)
		}
	}
	who := strings.TrimSpace(p.Response.ActorName)
	if who == "" {
		who = strings.TrimSpace(p.Response.ActorID)
	}
	switch {
	case who != "" && len(selected) > 0:
		return fmt.Sprintf("Ответил %s: %s", who, strings.Join(selected, ", "))
	case len(selected) > 0:
		return "Выбрано: " + strings.Join(selected, ", ")
	case who != "":
		return "Ответил " + who
	default:
		return "Ответ записан"
	}
}

func formatActionPageClosedSummary(p store.ActionPage) string {
	reason := strings.TrimSpace(p.CloseReason)
	by := strings.TrimSpace(p.ClosedBy)
	switch {
	case reason != "" && by != "":
		return fmt.Sprintf("Закрыт (%s): %s", by, reason)
	case reason != "":
		return "Закрыт: " + reason
	case by != "":
		return "Закрыт (" + by + ")"
	default:
		return "Запрос закрыт"
	}
}

func matchesInboxScope(scope, actorID, authorID, recipientID string) bool {
	switch scope {
	case "mine":
		if recipientID != "" {
			return recipientID == actorID
		}
		return authorID != actorID
	case "waiting":
		return authorID == actorID && (recipientID == "" || recipientID != actorID)
	default:
		return true
	}
}

func matchesDecisionPageInboxScope(scope, actorID string, isAdmin bool, createdBy string) bool {
	switch scope {
	case "mine":
		return isAdmin
	case "waiting":
		return !isAdmin && createdBy == actorID
	default:
		return true
	}
}

func taskMessageMatchesText(m store.TaskMessage, qLower string) bool {
	if qLower == "" {
		return false
	}
	return strings.Contains(strings.ToLower(m.BodyMarkdown), qLower) ||
		strings.Contains(strings.ToLower(m.RequirementRef), qLower) ||
		strings.Contains(strings.ToLower(m.VersionRef), qLower) ||
		strings.Contains(strings.ToLower(m.AuthorActorID), qLower) ||
		strings.Contains(strings.ToLower(m.RecipientActorID), qLower)
}
