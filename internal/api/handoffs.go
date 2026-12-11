package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type CreateTaskHandoffInput struct {
	TaskID string `path:"task_id" format:"uuid"`
	Body   struct {
		ToActorID      string   `json:"to_actor_id,omitempty"`
		Capability     string   `json:"capability,omitempty" maxLength:"128"`
		WorktreeKey    string   `json:"worktree_key,omitempty" maxLength:"180"`
		TransferLease  bool     `json:"transfer_lease,omitempty"`
		Summary        string   `json:"summary" minLength:"1" maxLength:"4000"`
		ContextRefs    []string `json:"context_refs,omitempty"`
		IdempotencyKey string   `json:"idempotency_key,omitempty" maxLength:"128"`
	}
}

type TaskHandoffOutput struct {
	Body struct {
		Handoff    store.TaskHandoff `json:"handoff"`
		ThreadPath string            `json:"thread_path"`
	}
}

type ListTaskHandoffsInput struct {
	TaskID      string `query:"task_id"`
	FromActorID string `query:"from_actor_id"`
	ToActorID   string `query:"to_actor_id"`
	Status      string `query:"status"`
	Limit       int    `query:"limit"`
}

type ListTaskHandoffsOutput struct {
	Body struct {
		Handoffs []store.TaskHandoff `json:"handoffs"`
	}
}

type GetTaskHandoffInput struct {
	ID string `path:"id" format:"uuid"`
}

type HandoffActionInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		Note     string `json:"note,omitempty" maxLength:"2000"`
		LeaseTTL int    `json:"lease_ttl_seconds,omitempty"`
	}
}

type AcceptTaskHandoffOutput struct {
	Body store.AcceptTaskHandoffResult
}

func registerTaskHandoffRoutes(r chi.Router, api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "create-task-handoff",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{task_id}/handoffs",
		Summary:     "Создать формальную передачу задачи (handoff) другому участнику или мейнтейнеру",
	}, func(ctx context.Context, in *CreateTaskHandoffInput) (*TaskHandoffOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role is read-only")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		scanFields := append([]string{in.Body.Summary, in.Body.Capability, in.Body.WorktreeKey}, in.Body.ContextRefs...)
		if !scanTextClean(deps.Scanner, scanFields...) {
			return nil, huma.Error422UnprocessableEntity("handoff payload blocked by secret/PII scanner")
		}

		task, err := deps.Repo.GetTask(ctx, in.TaskID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			return nil, huma.Error500InternalServerError("lookup task failed")
		}
		if !canInitiateTaskHandoff(ctx, deps.Repo, actor, task) {
			return nil, huma.Error403Forbidden("only task assignee, creator, workflow participant, or admin can initiate handoff")
		}

		toActorID := strings.TrimSpace(in.Body.ToActorID)
		capability := strings.TrimSpace(in.Body.Capability)
		if toActorID == "" && capability != "" {
			resolved, _ := resolveMaintainerActor(ctx, deps.Repo, capability, task.ID)
			toActorID = resolved
		}
		if toActorID == "" {
			return nil, huma.Error422UnprocessableEntity("to_actor_id or resolvable capability maintainer is required")
		}
		if toActorID == actor.ID {
			return nil, huma.Error422UnprocessableEntity("cannot create a self-handoff")
		}
		toActor, err := deps.Repo.GetActorByID(ctx, toActorID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("target actor not found")
			}
			return nil, huma.Error500InternalServerError("lookup target actor failed")
		}
		if !toActor.Active || toActor.Role == contracts.RoleViewer {
			return nil, huma.Error422UnprocessableEntity("target actor must be active and non-viewer")
		}

		exec := executorFromCtx(ctx)
		execKind := string(contracts.ExecutorHuman)
		agentKind := ""
		sessionID := ""
		if exec.Kind == contracts.ExecutorAgent {
			execKind = string(contracts.ExecutorAgent)
			agentKind = exec.AgentKind
			sessionID = exec.SessionID
		}

		worktreeKey := strings.TrimSpace(in.Body.WorktreeKey)
		if worktreeKey != "" {
			worktreeKey = contracts.SanitizeWorktreeKey(worktreeKey)
			if worktreeKey == "" {
				return nil, huma.Error422UnprocessableEntity("invalid worktree_key")
			}
		}
		if in.Body.TransferLease && worktreeKey == "" {
			return nil, huma.Error422UnprocessableEntity("transfer_lease requires worktree_key")
		}

		handoff := store.TaskHandoff{
			TaskID:           task.ID,
			FromActorID:      actor.ID,
			FromExecutorKind: execKind,
			FromAgentKind:    agentKind,
			FromSessionID:    sessionID,
			ToActorID:        toActorID,
			Capability:       capability,
			WorktreeKey:      worktreeKey,
			TransferLease:    in.Body.TransferLease,
			Status:           store.TaskHandoffStatusOpen,
			Summary:          in.Body.Summary,
			ContextRefs:      in.Body.ContextRefs,
			IdempotencyKey:   strings.TrimSpace(in.Body.IdempotencyKey),
		}
		if err := handoff.Normalize(); err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid handoff payload")
		}
		created, isNew, err := deps.Repo.CreateTaskHandoff(ctx, handoff)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrHandoffInput):
				return nil, huma.Error422UnprocessableEntity("invalid handoff payload")
			case errors.Is(err, store.ErrConflict):
				return nil, huma.Error409Conflict("handoff idempotency conflict")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("task or actor not found")
			default:
				return nil, huma.Error500InternalServerError("create handoff failed")
			}
		}

		if isNew {
			// Создаем связанное сообщение в треде ПОСЛЕ успешной валидации и создания handoff,
			// используя ограниченный по длине уникальный ключ "handoff:<uuid>" (44 символа <= 128).
			authorKind := store.TaskMessageAuthorHuman
			if exec.Kind == contracts.ExecutorAgent {
				authorKind = store.TaskMessageAuthorAgent
			}
			msgBody := fmt.Sprintf("**Передача задачи (`handoff`) -> %s**\n\n%s", toActorID, strings.TrimSpace(created.Summary))
			if worktreeKey != "" {
				msgBody += fmt.Sprintf("\n\n- Worktree: `%s` (transfer_lease=%v)", worktreeKey, created.TransferLease)
			}
			msg := store.TaskMessage{
				TaskID:           task.ID,
				IdempotencyKey:   "handoff:" + created.ID,
				AuthorActorID:    actor.ID,
				AuthorKind:       authorKind,
				AuthorAgent:      agentKind,
				AuthorSession:    sessionID,
				RecipientActorID: toActorID,
				Audience:         store.AudienceTeam,
				Kind:             store.TaskMessageKindHandoff,
				Capability:       capability,
				BodyMarkdown:     msgBody,
			}
			if postedMsg, _, msgErr := deps.Repo.PostTaskMessage(ctx, msg, nil); msgErr == nil && postedMsg.ID != "" {
				if linkErr := deps.Repo.SetTaskHandoffMessageID(ctx, created.ID, postedMsg.ID); linkErr == nil {
					created.MessageID = postedMsg.ID
				}
			}
			emitHandoffEventAndAudit(ctx, deps.Repo, actor.ID, created, "task_handoff.created")
		}

		out := &TaskHandoffOutput{}
		out.Body.Handoff = created
		out.Body.ThreadPath = resolveTaskAnchorURLWithFallback(ctx, deps.Repo, task, created.TaskID, "handoff-", created.ID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-task-handoffs",
		Method:      http.MethodGet,
		Path:        "/api/v1/handoffs",
		Summary:     "Получить список передач задач (handoffs)",
	}, func(ctx context.Context, in *ListTaskHandoffsInput) (*ListTaskHandoffsOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		status := strings.TrimSpace(in.Status)
		if status != "" {
			switch status {
			case store.TaskHandoffStatusOpen, store.TaskHandoffStatusAccepted, store.TaskHandoffStatusCompleted, store.TaskHandoffStatusDeclined:
			default:
				return nil, huma.Error422UnprocessableEntity("status must be open, accepted, completed, or declined")
			}
		}
		items, err := deps.Repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{
			TaskID:      strings.TrimSpace(in.TaskID),
			FromActorID: strings.TrimSpace(in.FromActorID),
			ToActorID:   strings.TrimSpace(in.ToActorID),
			Status:      status,
			Limit:       in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list handoffs failed")
		}
		out := &ListTaskHandoffsOutput{}
		out.Body.Handoffs = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-task-handoff",
		Method:      http.MethodGet,
		Path:        "/api/v1/handoffs/{id}",
		Summary:     "Получить детали передачи задачи (handoff)",
	}, func(ctx context.Context, in *GetTaskHandoffInput) (*TaskHandoffOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		h, err := deps.Repo.GetTaskHandoff(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("handoff not found")
			}
			return nil, huma.Error500InternalServerError("get handoff failed")
		}
		out := &TaskHandoffOutput{}
		out.Body.Handoff = h
		out.Body.ThreadPath = resolveTaskAnchorURLWithFallback(ctx, deps.Repo, nil, h.TaskID, "handoff-", h.ID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "accept-task-handoff",
		Method:      http.MethodPost,
		Path:        "/api/v1/handoffs/{id}/accept",
		Summary:     "Принять передачу задачи с атомарным переводом assignee и аренды",
	}, func(ctx context.Context, in *HandoffActionInput) (*AcceptTaskHandoffOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role is read-only")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Body.Note) {
			return nil, huma.Error422UnprocessableEntity("note blocked by secret/PII scanner")
		}
		existing, err := deps.Repo.GetTaskHandoff(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("handoff not found")
			}
			return nil, huma.Error500InternalServerError("lookup handoff failed")
		}
		isAdmin := actor.Role == contracts.RoleAdmin
		if existing.ToActorID != actor.ID && !isAdmin {
			return nil, huma.Error403Forbidden("only target actor or admin can accept handoff")
		}
		exec := executorFromCtx(ctx)
		agentKind := ""
		sessionID := ""
		if exec.Kind == contracts.ExecutorAgent {
			agentKind = exec.AgentKind
			sessionID = exec.SessionID
		}
		res, err := deps.Repo.AcceptTaskHandoff(ctx, store.AcceptTaskHandoffInput{
			HandoffID:     existing.ID,
			ActingActorID: actor.ID,
			CallerIsAdmin: isAdmin,
			AgentKind:     agentKind,
			SessionID:     sessionID,
			Note:          in.Body.Note,
			LeaseTTL:      time.Duration(in.Body.LeaseTTL) * time.Second,
		})
		if err != nil {
			switch {
			case errors.Is(err, store.ErrHandoffInvalidTransition):
				return nil, huma.Error409Conflict("handoff is not open")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("handoff or task not found")
			default:
				return nil, huma.Error500InternalServerError("accept handoff failed")
			}
		}
		emitHandoffAcceptedSideEffects(ctx, deps.Repo, actor.ID, res, agentKind, sessionID)
		return &AcceptTaskHandoffOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "complete-task-handoff",
		Method:      http.MethodPost,
		Path:        "/api/v1/handoffs/{id}/complete",
		Summary:     "Завершить принятую передачу задачи",
	}, func(ctx context.Context, in *HandoffActionInput) (*TaskHandoffOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role is read-only")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Body.Note) {
			return nil, huma.Error422UnprocessableEntity("note blocked by secret/PII scanner")
		}
		existing, err := deps.Repo.GetTaskHandoff(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("handoff not found")
			}
			return nil, huma.Error500InternalServerError("lookup handoff failed")
		}
		if actor.Role != contracts.RoleAdmin && actor.ID != existing.ToActorID && actor.ID != existing.AcceptedBy && actor.ID != existing.FromActorID {
			return nil, huma.Error403Forbidden("only handoff participants or admin can complete handoff")
		}
		updated, err := deps.Repo.CompleteTaskHandoff(ctx, existing.ID, actor.ID, in.Body.Note)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrHandoffInvalidTransition):
				return nil, huma.Error409Conflict("only accepted handoff can be completed")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("handoff not found")
			default:
				return nil, huma.Error500InternalServerError("complete handoff failed")
			}
		}
		emitHandoffEventAndAudit(ctx, deps.Repo, actor.ID, updated, "task_handoff.completed")
		out := &TaskHandoffOutput{}
		out.Body.Handoff = updated
		out.Body.ThreadPath = resolveTaskAnchorURLWithFallback(ctx, deps.Repo, nil, updated.TaskID, "handoff-", updated.ID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "decline-task-handoff",
		Method:      http.MethodPost,
		Path:        "/api/v1/handoffs/{id}/decline",
		Summary:     "Отклонить открытую передачу задачи без изменения владельца",
	}, func(ctx context.Context, in *HandoffActionInput) (*TaskHandoffOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role is read-only")
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("scanner unavailable")
		}
		if !scanTextClean(deps.Scanner, in.Body.Note) {
			return nil, huma.Error422UnprocessableEntity("note blocked by secret/PII scanner")
		}
		existing, err := deps.Repo.GetTaskHandoff(ctx, in.ID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("handoff not found")
			}
			return nil, huma.Error500InternalServerError("lookup handoff failed")
		}
		if actor.Role != contracts.RoleAdmin && actor.ID != existing.ToActorID && actor.ID != existing.FromActorID {
			return nil, huma.Error403Forbidden("only target, creator, or admin can decline handoff")
		}
		updated, err := deps.Repo.DeclineTaskHandoff(ctx, existing.ID, actor.ID, in.Body.Note)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrHandoffInvalidTransition):
				return nil, huma.Error409Conflict("only open handoff can be declined")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("handoff not found")
			default:
				return nil, huma.Error500InternalServerError("decline handoff failed")
			}
		}
		emitHandoffEventAndAudit(ctx, deps.Repo, actor.ID, updated, "task_handoff.declined")
		out := &TaskHandoffOutput{}
		out.Body.Handoff = updated
		out.Body.ThreadPath = resolveTaskAnchorURLWithFallback(ctx, deps.Repo, nil, updated.TaskID, "handoff-", updated.ID)
		return out, nil
	})

	// HTML cookie+CSRF маршруты для управления handoff с /tasks/{task_id} и /inbox.
	r.Post("/handoffs/{id}/accept", func(w http.ResponseWriter, req *http.Request) {
		handleHandoffActionHTML(w, req, deps, "accept")
	})
	r.Post("/handoffs/{id}/complete", func(w http.ResponseWriter, req *http.Request) {
		handleHandoffActionHTML(w, req, deps, "complete")
	})
	r.Post("/handoffs/{id}/decline", func(w http.ResponseWriter, req *http.Request) {
		handleHandoffActionHTML(w, req, deps, "decline")
	})
}

func handleHandoffActionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, action string) {
	parsedID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if err != nil {
		http.Error(w, "invalid handoff id", http.StatusBadRequest)
		return
	}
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
	req.Body = http.MaxBytesReader(w, req.Body, 32*1024)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	csrf := strings.TrimSpace(req.PostFormValue("csrf_token"))
	if csrf == "" {
		csrf = strings.TrimSpace(req.PostFormValue("_csrf"))
	}
	if !constantTimeEqual(csrf, res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	note := strings.TrimSpace(req.PostFormValue("note"))
	if utf8.RuneCountInString(note) > 2000 {
		http.Error(w, "note exceeds 2000 characters", http.StatusUnprocessableEntity)
		return
	}
	if deps.Scanner == nil {
		http.Error(w, "scanner unavailable", http.StatusServiceUnavailable)
		return
	}
	if !scanTextClean(deps.Scanner, note) {
		http.Error(w, "note blocked by scanner", http.StatusUnprocessableEntity)
		return
	}

	existing, err := deps.Repo.GetTaskHandoff(req.Context(), parsedID.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, req)
			return
		}
		http.Error(w, "lookup handoff failed", http.StatusInternalServerError)
		return
	}
	isAdmin := res.Actor.Role == contracts.RoleAdmin
	switch action {
	case "accept":
		if existing.ToActorID != res.Actor.ID && !isAdmin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		accepted, err := deps.Repo.AcceptTaskHandoff(req.Context(), store.AcceptTaskHandoffInput{
			HandoffID:     existing.ID,
			ActingActorID: res.Actor.ID,
			CallerIsAdmin: isAdmin,
			Note:          note,
		})
		if err != nil {
			if errors.Is(err, store.ErrHandoffInvalidTransition) {
				http.Error(w, "handoff is not open", http.StatusConflict)
				return
			}
			http.Error(w, "accept handoff failed", http.StatusInternalServerError)
			return
		}
		emitHandoffAcceptedSideEffects(req.Context(), deps.Repo, res.Actor.ID, accepted, "", "")
	case "complete":
		if !isAdmin && res.Actor.ID != existing.ToActorID && res.Actor.ID != existing.AcceptedBy && res.Actor.ID != existing.FromActorID {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		updated, err := deps.Repo.CompleteTaskHandoff(req.Context(), existing.ID, res.Actor.ID, note)
		if err != nil {
			if errors.Is(err, store.ErrHandoffInvalidTransition) {
				http.Error(w, "only accepted handoff can be completed", http.StatusConflict)
				return
			}
			http.Error(w, "complete handoff failed", http.StatusInternalServerError)
			return
		}
		emitHandoffEventAndAudit(req.Context(), deps.Repo, res.Actor.ID, updated, "task_handoff.completed")
	case "decline":
		if !isAdmin && res.Actor.ID != existing.ToActorID && res.Actor.ID != existing.FromActorID {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		updated, err := deps.Repo.DeclineTaskHandoff(req.Context(), existing.ID, res.Actor.ID, note)
		if err != nil {
			if errors.Is(err, store.ErrHandoffInvalidTransition) {
				http.Error(w, "only open handoff can be declined", http.StatusConflict)
				return
			}
			http.Error(w, "decline handoff failed", http.StatusInternalServerError)
			return
		}
		emitHandoffEventAndAudit(req.Context(), deps.Repo, res.Actor.ID, updated, "task_handoff.declined")
	default:
		http.Error(w, "unsupported handoff action", http.StatusBadRequest)
		return
	}

	target := resolveTaskAnchorURLWithFallback(req.Context(), deps.Repo, nil, existing.TaskID, "handoff-", existing.ID)
	if ret := safeInboxReturnPath(req.PostFormValue("return_to")); ret != "" {
		target = ret
	}
	http.Redirect(w, req, target, http.StatusSeeOther)
}

func canInitiateTaskHandoff(ctx context.Context, repo store.Repository, actor *store.Actor, task *contracts.Task) bool {
	if actor == nil || task == nil {
		return false
	}
	if actor.Role == contracts.RoleAdmin || actor.ID == task.AssigneeActorID || actor.ID == task.CreatedBy {
		return true
	}
	if repo == nil {
		return false
	}
	wf, err := repo.ReadWorkflow(ctx, task.ID)
	if err != nil {
		return false
	}
	if wf.Pending != nil && strings.TrimSpace(wf.Pending.Reviewer) == actor.ID {
		return true
	}
	for _, a := range wf.Assignments {
		if strings.TrimSpace(a.Assignee) == actor.ID {
			return true
		}
	}
	return false
}

func emitHandoffEventAndAudit(ctx context.Context, repo store.Repository, actingActorID string, h store.TaskHandoff, hookEvent string) {
	if repo == nil {
		return
	}
	handoffThreadPath := resolveTaskAnchorURLWithFallback(ctx, repo, nil, h.TaskID, "handoff-", h.ID)
	payload := map[string]any{
		"handoff_id":      h.ID,
		"task_id":         h.TaskID,
		"status":          h.Status,
		"acting_actor_id": actingActorID,
		"from_actor_id":   h.FromActorID,
		"to_actor_id":     h.ToActorID,
		"capability":      h.Capability,
		"worktree_key":    h.WorktreeKey,
		"transfer_lease":  h.TransferLease,
		"thread_path":     handoffThreadPath,
		"web_url":         handoffThreadPath,
	}
	if h.FromSessionID != "" {
		payload["from_session_id"] = h.FromSessionID
	}
	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventTaskHandoffUpdated,
		EntityID: h.ID,
		Summary:  fmt.Sprintf("Handoff %s (%s -> %s): %s", shortSHA(h.ID), h.FromActorID, h.ToActorID, h.Status),
		Payload:  payload,
	})
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actingActorID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      contracts.PhaseSpec,
		HookEvent:  hookEvent,
		Decision:   "allow",
		Reason:     fmt.Sprintf("handoff=%s status=%s to=%s", h.ID, h.Status, h.ToActorID),
		FilePath:   handoffThreadPath,
	}})
}

func emitHandoffAcceptedSideEffects(ctx context.Context, repo store.Repository, actingActorID string, res store.AcceptTaskHandoffResult, agentKind, sessionID string) {
	emitHandoffEventAndAudit(ctx, repo, actingActorID, res.Handoff, "task_handoff.accepted")
	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventTaskUpdated,
		EntityID: res.Task.ID,
		Summary:  fmt.Sprintf("Task %s reassigned to %s via handoff", shortSHA(res.Task.ID), res.Task.AssigneeActorID),
		Payload: map[string]any{
			"task_id":           res.Task.ID,
			"assignee_actor_id": res.Task.AssigneeActorID,
			"revision":          res.Task.Revision,
		},
	})
	if res.LeaseTransferred || res.LeaseReleased {
		action := "released"
		if res.LeaseTransferred {
			action = "takeover"
		}
		_, _ = repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventAgentLeaseUpdated,
			EntityID: res.Handoff.WorktreeKey,
			Summary:  fmt.Sprintf("Lease %s %s via handoff", res.Handoff.WorktreeKey, action),
			Payload: map[string]any{
				"action":       action,
				"worktree_key": res.Handoff.WorktreeKey,
				"actor_id":     res.Handoff.ToActorID,
				"agent_kind":   agentKind,
				"session_id":   sessionID,
			},
		})
	}
}
