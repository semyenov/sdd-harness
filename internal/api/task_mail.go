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
	RecipientActorID string    `json:"recipient_actor_id,omitempty"`
	Audience         string    `json:"audience"`
	Kind             string    `json:"kind,omitempty"`
	RequirementRef   string    `json:"requirement_ref,omitempty"`
	VersionRef       string    `json:"version_ref,omitempty"`
	LatestVersion    string    `json:"latest_version,omitempty"`
	StaleVersion     bool      `json:"stale_version,omitempty"`
	MessageCount     int       `json:"message_count,omitempty"`
	Status           string    `json:"status"`
	ResponseSummary  string    `json:"response_summary,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type PostTaskMessageInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		ParentID         string `json:"parent_id,omitempty"`
		IdempotencyKey   string `json:"idempotency_key,omitempty" maxLength:"128"`
		RecipientActorID string `json:"recipient_actor_id,omitempty"`
		Audience         string `json:"audience,omitempty" enum:",team,restricted"`
		Kind             string `json:"kind,omitempty" enum:",question,reply,handoff"`
		RequirementRef   string `json:"requirement_ref,omitempty" maxLength:"64"`
		VersionRef       string `json:"version_ref,omitempty" maxLength:"64"`
		Capability       string `json:"capability,omitempty" maxLength:"128"`
		BodyMarkdown     string `json:"body_markdown" minLength:"1"`
	}
}

type PostTaskMessageOutput struct {
	Body struct {
		Message     TaskMessageDTO `json:"message"`
		ThreadPath  string         `json:"thread_path"`
		MessagePath string         `json:"message_path"`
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
	TaskID string `query:"task_id"`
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
	reviewLink := "/review/" + taskID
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
		if recipient == "" && strings.TrimSpace(in.Body.Capability) != "" {
			resolved, _ := resolveMaintainerActor(ctx, deps.Repo, in.Body.Capability, task.ID)
			recipient = resolved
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

		authorKind := store.TaskMessageAuthorAgent
		if authModeFromCtx(ctx) == "cookie" {
			authorKind = store.TaskMessageAuthorHuman
		}
		kind := strings.TrimSpace(in.Body.Kind)
		if kind == "" {
			if strings.TrimSpace(in.Body.ParentID) != "" {
				kind = store.TaskMessageKindReply
			} else {
				kind = store.TaskMessageKindQuestion
			}
		}

		msg := store.TaskMessage{
			TaskID:           task.ID,
			ParentID:         strings.TrimSpace(in.Body.ParentID),
			IdempotencyKey:   strings.TrimSpace(in.Body.IdempotencyKey),
			AuthorActorID:    actor.ID,
			AuthorKind:       authorKind,
			RecipientActorID: recipient,
			Audience:         audience,
			Kind:             kind,
			RequirementRef:   reqRef,
			VersionRef:       verRef,
			Capability:       capability,
			BodyMarkdown:     in.Body.BodyMarkdown,
		}

		// Обычная реплика reply НЕ эмитит пробуждающее SSE-событие, чтобы исключить петли агент <-> агент.
		var ev *contracts.Event
		if kind == store.TaskMessageKindQuestion || kind == store.TaskMessageKindHandoff {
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
			case errors.Is(err, store.ErrRateLimited):
				return nil, huma.Error429TooManyRequests("agent mail quota exceeded for recipient")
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

		if isNew {
			_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    actor.ID,
				AgentKind:  authorKind,
				Phase:      contracts.PhaseSpec,
				HookEvent:  "task_message.posted",
				Decision:   "allow",
				Reason:     "kind=" + created.Kind + " audience=" + created.Audience,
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
		// Читаем буфер до 500 сообщений и применяем in.Limit ПОСЛЕ фильтрации по ACL,
		// чтобы скрытые restricted-сообщения не обрезали видимые team-реплики.
		fetchLimit := 500
		if in.Limit > fetchLimit {
			fetchLimit = in.Limit
		}
		msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
			TaskID: task.ID,
			Limit:  fetchLimit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list task messages failed")
		}
		wf, _ := deps.Repo.ReadWorkflow(ctx, task.ID)
		latestVer := latestWorkflowVersion(wf)
		reviewPath := ""
		if wf.Pending != nil {
			if preview, err := decisionBody(task.ID, wf); err == nil {
				reviewPath = "/review/" + task.ID + "?snapshot=" + store.HashBytes([]byte(preview))
			} else {
				reviewPath = "/review/" + task.ID
			}
		}

		dtos := make([]TaskMessageDTO, 0, len(msgs))
		for _, m := range msgs {
			if !canAccessTaskMail(ctx, deps.Repo, actor, m.Audience, m.AuthorActorID, m.RecipientActorID, m.TaskID, actionPageActorIDs(ctx, deps.Repo, m.ActionPageID)...) {
				continue
			}
			dtos = append(dtos, toTaskMessageDTO(m, latestVer))
		}
		if in.Limit > 0 && len(dtos) > in.Limit {
			dtos = dtos[len(dtos)-in.Limit:]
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
		Summary:     "Единый список входящих вопросов /p/{id}, согласований /review/{id} и тредов задач",
	}, func(ctx context.Context, in *GetInboxInput) (*GetInboxOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		scope := normalizeInboxScope(in.Scope)
		items, err := buildUnifiedInbox(ctx, deps.Repo, actor, scope, strings.TrimSpace(in.TaskID), in.Limit)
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
		OperationID: "upsert-capability-maintainer",
		Method:      http.MethodPut,
		Path:        "/api/v1/maintainers/{capability}",
		Summary:     "Назначить ответственного ревьюера для capability (MAINTAINERS)",
	}, func(ctx context.Context, in *UpsertMaintainerInput) (*MaintainerOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to configure maintainers")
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
		return &MaintainerOutput{Body: rec}, nil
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

func buildUnifiedInbox(ctx context.Context, repo store.Repository, actor *store.Actor, scope, filterTaskID string, limit int) ([]InboxItem, error) {
	if filterTaskID != "" {
		parsed, err := uuid.Parse(filterTaskID)
		if err != nil {
			return []InboxItem{}, nil
		}
		filterTaskID = parsed.String()
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}

	taskCache := make(map[string]*contracts.Task)
	wfCache := make(map[string]store.Workflow)
	pageCache := make(map[string]*store.ActionPage)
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
	getPage := func(id string) *store.ActionPage {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil
		}
		if p, ok := pageCache[id]; ok {
			return p
		}
		p, err := repo.GetActionPage(ctx, id)
		if err != nil {
			pageCache[id] = nil
			return nil
		}
		cp := p
		pageCache[id] = &cp
		return &cp
	}
	canAccessCached := func(audience, authorID, recipientID, taskID, actionPageID string) bool {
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
		if actor.ID == strings.TrimSpace(authorID) || actor.ID == strings.TrimSpace(recipientID) {
			return true
		}
		if p := getPage(actionPageID); p != nil {
			if actor.ID == strings.TrimSpace(p.CreatedBy) || actor.ID == strings.TrimSpace(p.RecipientActorID) {
				return true
			}
		}
		if strings.TrimSpace(taskID) != "" {
			if t := getTask(taskID); t != nil {
				if actor.ID == strings.TrimSpace(t.CreatedBy) || actor.ID == strings.TrimSpace(t.AssigneeActorID) {
					return true
				}
			}
			wf := getWorkflow(taskID)
			if wf.Pending != nil && actor.ID == strings.TrimSpace(wf.Pending.Reviewer) {
				return true
			}
			for _, a := range wf.Assignments {
				if actor.ID == strings.TrimSpace(a.Assignee) {
					return true
				}
			}
		}
		return false
	}

	var items []InboxItem

	// 1. Страницы действий /p/{id}: в scope=all показываем и открытые, и отвеченные (история/архив).
	pageStatus := store.ActionPageStatusOpen
	if scope == "all" {
		pageStatus = ""
	}
	pages, err := repo.ListActionPages(ctx, store.ActionPageFilter{
		TaskID: filterTaskID,
		Status: pageStatus,
		Limit:  200,
	})
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		cp := p
		pageCache[p.ID] = &cp
		if !canAccessCached(p.Audience, p.CreatedBy, p.RecipientActorID, p.TaskID, "") {
			continue
		}
		if !matchesInboxScope(scope, actor.ID, p.CreatedBy, p.RecipientActorID) {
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
		items = append(items, InboxItem{
			ItemType:         "action_page",
			ID:               p.ID,
			TaskID:           p.TaskID,
			TaskLabel:        taskDisplayLabel(task),
			Title:            p.Title,
			Subtitle:         p.Subtitle,
			URLPath:          "/p/" + p.ID,
			AuthorActorID:    p.CreatedBy,
			RecipientActorID: p.RecipientActorID,
			Audience:         aud,
			Kind:             p.Mode,
			RequirementRef:   p.RequirementRef,
			VersionRef:       p.VersionRef,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(p.VersionRef, latestVer),
			Status:           p.Status,
			ResponseSummary:  respSummary,
			UpdatedAt:        updatedAt,
		})
	}

	// 2. Ожидающие формальные решения /review/{task_id}.
	var tasks []contracts.Task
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
	}
	for i := range tasks {
		t := tasks[i]
		taskCache[t.ID] = &t
		wf := getWorkflow(t.ID)
		if wf.Pending == nil {
			continue
		}
		if !matchesInboxScope(scope, actor.ID, t.CreatedBy, wf.Pending.Reviewer) {
			continue
		}
		reviewPath := "/review/" + t.ID
		if preview, err := decisionBody(t.ID, wf); err == nil {
			reviewPath += "?snapshot=" + store.HashBytes([]byte(preview))
		}
		latestVer := latestWorkflowVersion(wf)
		items = append(items, InboxItem{
			ItemType:         "review",
			ID:               t.ID,
			TaskID:           t.ID,
			TaskLabel:        taskDisplayLabel(&t),
			Title:            fmt.Sprintf("Согласование (%s): %s", wf.Pending.Action, t.Title),
			Subtitle:         wf.Pending.Reason,
			URLPath:          reviewPath,
			AuthorActorID:    t.CreatedBy,
			RecipientActorID: wf.Pending.Reviewer,
			Audience:         store.AudienceTeam,
			Kind:             wf.Pending.Action,
			VersionRef:       wf.Pending.Version,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(wf.Pending.Version, latestVer),
			Status:           "pending",
			UpdatedAt:        t.UpdatedAt,
		})
	}

	// 3. Активные треды task_messages (сгруппированные по task_id).
	msgs, err := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
		TaskID: filterTaskID,
		Limit:  500,
	})
	if err != nil {
		return nil, err
	}
	type threadAgg struct {
		taskID string
		count  int
		latest store.TaskMessage
		msgs   []store.TaskMessage
	}
	threads := make(map[string]*threadAgg)
	for _, m := range msgs {
		if !canAccessCached(m.Audience, m.AuthorActorID, m.RecipientActorID, m.TaskID, m.ActionPageID) {
			continue
		}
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
	for _, agg := range threads {
		switch scope {
		case "mine":
			repliedParents := make(map[string]bool, len(agg.msgs))
			for _, m := range agg.msgs {
				if m.ParentID != "" {
					repliedParents[m.ParentID] = true
				}
			}
			hasPendingForMe := false
			for _, m := range agg.msgs {
				if m.Kind == store.TaskMessageKindDecisionNote {
					continue
				}
				if m.RecipientActorID == actor.ID {
					if m.ID == agg.latest.ID || ((m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff) && !repliedParents[m.ID]) {
						hasPendingForMe = true
						break
					}
				}
			}
			unaddressedOpen := agg.latest.RecipientActorID == "" && agg.latest.AuthorActorID != actor.ID &&
				(agg.latest.Kind == store.TaskMessageKindQuestion || agg.latest.Kind == store.TaskMessageKindHandoff)
			if !hasPendingForMe && !unaddressedOpen {
				continue
			}
		case "waiting":
			repliedParents := make(map[string]bool, len(agg.msgs))
			for _, m := range agg.msgs {
				if m.ParentID != "" {
					repliedParents[m.ParentID] = true
				}
			}
			hasUnansweredWait := false
			for _, m := range agg.msgs {
				if (m.Kind == store.TaskMessageKindQuestion || m.Kind == store.TaskMessageKindHandoff) &&
					m.AuthorActorID == actor.ID &&
					(m.RecipientActorID == "" || m.RecipientActorID != actor.ID) &&
					!repliedParents[m.ID] {
					hasUnansweredWait = true
					break
				}
			}
			if !hasUnansweredWait {
				continue
			}
		}
		task := getTask(agg.taskID)
		latestVer := latestWorkflowVersion(getWorkflow(agg.taskID))
		title := taskDisplayLabel(task)
		if task != nil && task.Title != "" && task.Title != title {
			title = title + ": " + task.Title
		}
		if title == "" {
			title = "Тред " + shortSHA(agg.taskID)
		}
		items = append(items, InboxItem{
			ItemType:         "thread",
			ID:               agg.latest.ID,
			TaskID:           agg.taskID,
			TaskLabel:        taskDisplayLabel(task),
			Title:            title,
			URLPath:          fmt.Sprintf("/t/%s#msg-%s", agg.taskID, agg.latest.ID),
			AuthorActorID:    agg.latest.AuthorActorID,
			RecipientActorID: agg.latest.RecipientActorID,
			Audience:         agg.latest.Audience,
			Kind:             agg.latest.Kind,
			RequirementRef:   agg.latest.RequirementRef,
			VersionRef:       agg.latest.VersionRef,
			LatestVersion:    latestVer,
			StaleVersion:     isStaleVersionRef(agg.latest.VersionRef, latestVer),
			MessageCount:     agg.count,
			Status:           "active",
			UpdatedAt:        agg.latest.CreatedAt,
		})
	}

	sort.Slice(items, func(i, j int) bool {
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
