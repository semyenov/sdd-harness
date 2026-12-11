package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func autoSubscribeProposalParticipants(ctx context.Context, repo store.Repository, taskID string, pr *store.ProposalRecord, reviewerID string) {
	if repo == nil || strings.TrimSpace(taskID) == "" || pr == nil {
		return
	}
	if authorID := strings.TrimSpace(pr.AuthorActorID); authorID != "" {
		addr := contracts.FormatHumanMailAddress(authorID)
		if pr.AuthorKind == contracts.ExecutorAgent {
			if aAddr := contracts.FormatAgentMailAddress(pr.AuthorAgent, "", authorID); aAddr != "" {
				addr = aAddr
			}
		}
		if addr != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            taskID,
				SubscriberAddress: addr,
				ActorID:           authorID,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
	if rev := strings.TrimSpace(reviewerID); rev != "" {
		if addr := contracts.FormatHumanMailAddress(rev); addr != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            taskID,
				SubscriberAddress: addr,
				ActorID:           rev,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
}

func autoSubscribeTaskCreators(ctx context.Context, repo store.Repository, actor *store.Actor, task *contracts.Task) {
	if repo == nil || task == nil || strings.TrimSpace(task.ID) == "" {
		return
	}
	if actor != nil {
		viewer := resolveInboxViewer(ctx, repo, actor)
		if viewer.Address != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            task.ID,
				SubscriberAddress: viewer.Address,
				ActorID:           actor.ID,
				SessionID:         viewer.SessionID,
				WorktreeKey:       viewer.WorktreeKey,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	} else if creator := strings.TrimSpace(task.CreatedBy); creator != "" {
		if addr := contracts.FormatHumanMailAddress(creator); addr != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            task.ID,
				SubscriberAddress: addr,
				ActorID:           creator,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
	if assignee := strings.TrimSpace(task.AssigneeActorID); assignee != "" {
		if addr := contracts.FormatHumanMailAddress(assignee); addr != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            task.ID,
				SubscriberAddress: addr,
				ActorID:           assignee,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
}

func autoSubscribeTaskMessageParticipants(ctx context.Context, repo store.Repository, msg store.TaskMessage) {
	if repo == nil || strings.TrimSpace(msg.TaskID) == "" {
		return
	}
	if parsed, err := contracts.ParseMailAddress(msg.FromAddress); err == nil &&
		(parsed.Kind == contracts.MailRecipientHuman || parsed.Kind == contracts.MailRecipientAgent) {
		actorID := strings.TrimSpace(msg.AuthorActorID)
		if actorID == "" && parsed.Kind == contracts.MailRecipientHuman {
			actorID = parsed.Local
		}
		if actorID != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            msg.TaskID,
				SubscriberAddress: parsed.Raw,
				ActorID:           actorID,
				SessionID:         msg.AuthorSession,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
	if parsed, err := contracts.ParseMailAddress(msg.ToAddress); err == nil &&
		(parsed.Kind == contracts.MailRecipientHuman || parsed.Kind == contracts.MailRecipientAgent) {
		actorID := strings.TrimSpace(msg.RecipientActorID)
		if actorID == "" && parsed.Kind == contracts.MailRecipientHuman {
			actorID = parsed.Local
		}
		if actorID != "" {
			_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
				TaskID:            msg.TaskID,
				SubscriberAddress: parsed.Raw,
				ActorID:           actorID,
				SessionID:         msg.RecipientSessionID,
				WorktreeKey:       msg.RecipientWorktreeKey,
				Source:            store.TaskSubscriptionSourceAuto,
			})
		}
	}
}

func autoSubscribeLeaseAgent(ctx context.Context, repo store.Repository, lease *store.AgentLease) {
	if repo == nil || lease == nil || strings.TrimSpace(lease.TaskID) == "" {
		return
	}
	addr := contracts.FormatAgentMailAddress(lease.AgentKind, lease.WorktreeKey, lease.ActorID)
	if addr == "" || strings.TrimSpace(lease.ActorID) == "" {
		return
	}
	_, _ = repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
		TaskID:            lease.TaskID,
		SubscriberAddress: addr,
		ActorID:           lease.ActorID,
		SessionID:         lease.SessionID,
		WorktreeKey:       lease.WorktreeKey,
		Source:            store.TaskSubscriptionSourceAuto,
	})
}

func collectTaskSubscriberTargets(ctx context.Context, repo store.Repository, taskID string) (addresses, sessions, worktrees []string) {
	if repo == nil || strings.TrimSpace(taskID) == "" {
		return nil, nil, nil
	}
	subs, err := repo.ListTaskSubscriptions(ctx, taskID)
	if err != nil || len(subs) == 0 {
		return nil, nil, nil
	}
	seenAddr := make(map[string]struct{}, len(subs))
	seenSess := make(map[string]struct{}, len(subs))
	seenWT := make(map[string]struct{}, len(subs))
	for _, s := range subs {
		if s.SubscriberAddress != "" {
			if _, ok := seenAddr[s.SubscriberAddress]; !ok {
				seenAddr[s.SubscriberAddress] = struct{}{}
				addresses = append(addresses, s.SubscriberAddress)
			}
		}
		if s.SessionID != "" {
			if _, ok := seenSess[s.SessionID]; !ok {
				seenSess[s.SessionID] = struct{}{}
				sessions = append(sessions, s.SessionID)
			}
		}
		if s.WorktreeKey != "" {
			if _, ok := seenWT[s.WorktreeKey]; !ok {
				seenWT[s.WorktreeKey] = struct{}{}
				worktrees = append(worktrees, s.WorktreeKey)
			}
		}
	}
	return addresses, sessions, worktrees
}

type ListTaskSubscriptionsInput struct {
	TaskID string `path:"task_id"`
}

type ListTaskSubscriptionsOutput struct {
	Body struct {
		Subscriptions []store.TaskSubscription `json:"subscriptions"`
	}
}

type SubscribeTaskInput struct {
	TaskID string `path:"task_id"`
	Body   struct {
		SubscriberAddress string `json:"subscriber_address,omitempty"`
		WorktreeKey       string `json:"worktree_key,omitempty"`
	}
}

type SubscribeTaskOutput struct {
	Body struct {
		Subscription store.TaskSubscription `json:"subscription"`
	}
}

type UnsubscribeTaskInput struct {
	TaskID  string `path:"task_id"`
	Address string `query:"address"`
}

type UnsubscribeTaskOutput struct {
	Body struct {
		OK                bool   `json:"ok"`
		TaskID            string `json:"task_id"`
		SubscriberAddress string `json:"subscriber_address"`
	}
}

func registerTaskSubscriptionRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-task-subscriptions",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{task_id}/subscriptions",
		Summary:     "Список подписчиков задачи",
		Tags:        []string{"Tasks"},
	}, func(ctx context.Context, in *ListTaskSubscriptionsInput) (*ListTaskSubscriptionsOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if _, err := uuid.Parse(strings.TrimSpace(in.TaskID)); err != nil {
			return nil, huma.Error400BadRequest("invalid task_id")
		}
		if _, err := deps.Repo.GetTask(ctx, in.TaskID); errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task not found")
		} else if err != nil {
			return nil, huma.Error500InternalServerError("get task failed")
		}
		subs, err := deps.Repo.ListTaskSubscriptions(ctx, in.TaskID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list task subscriptions failed")
		}
		if subs == nil {
			subs = []store.TaskSubscription{}
		}
		out := &ListTaskSubscriptionsOutput{}
		out.Body.Subscriptions = subs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "subscribe-task",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{task_id}/subscriptions",
		Summary:     "Подписаться на тред задачи",
		Tags:        []string{"Tasks"},
	}, func(ctx context.Context, in *SubscribeTaskInput) (*SubscribeTaskOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if _, err := uuid.Parse(strings.TrimSpace(in.TaskID)); err != nil {
			return nil, huma.Error400BadRequest("invalid task_id")
		}
		if _, err := deps.Repo.GetTask(ctx, in.TaskID); errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task not found")
		} else if err != nil {
			return nil, huma.Error500InternalServerError("get task failed")
		}

		viewer := resolveInboxViewer(ctx, deps.Repo, actor)
		targetAddr := strings.TrimSpace(in.Body.SubscriberAddress)
		targetActorID := actor.ID
		targetSessionID := viewer.SessionID
		targetWorktree := viewer.WorktreeKey
		if wt := contracts.SanitizeWorktreeKey(in.Body.WorktreeKey); wt != "" {
			targetWorktree = wt
		}
		if targetAddr == "" {
			if viewer.Kind == contracts.MailRecipientAgent && targetWorktree != "" {
				targetAddr = contracts.FormatAgentMailAddress(viewer.AgentKind, targetWorktree, actor.ID)
			} else {
				targetAddr = viewer.Address
			}
		} else {
			parsed, err := contracts.ParseMailAddress(targetAddr)
			if err != nil || (parsed.Kind != contracts.MailRecipientHuman && parsed.Kind != contracts.MailRecipientAgent) {
				return nil, huma.Error422UnprocessableEntity("invalid subscriber_address")
			}
			targetAddr = parsed.Raw
			if parsed.Kind == contracts.MailRecipientHuman {
				if parsed.Local != actor.ID && actor.Role != contracts.RoleAdmin {
					return nil, huma.Error403Forbidden("only admin can subscribe another human actor")
				}
				targetActorID = parsed.Local
				targetSessionID = ""
				targetWorktree = ""
			} else if targetWorktree == "" {
				targetWorktree = contracts.SanitizeWorktreeKey(parsed.Target)
			}
		}

		sub, err := deps.Repo.UpsertTaskSubscription(ctx, store.TaskSubscriptionInput{
			TaskID:            in.TaskID,
			SubscriberAddress: targetAddr,
			ActorID:           targetActorID,
			SessionID:         targetSessionID,
			WorktreeKey:       targetWorktree,
			Source:            store.TaskSubscriptionSourceManual,
		})
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task or actor not found")
		}
		if errors.Is(err, contracts.ErrInvalidMailAddress) {
			return nil, huma.Error422UnprocessableEntity("invalid subscriber_address")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("subscribe task failed")
		}
		out := &SubscribeTaskOutput{}
		out.Body.Subscription = *sub
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unsubscribe-task",
		Method:      http.MethodDelete,
		Path:        "/api/v1/tasks/{task_id}/subscriptions",
		Summary:     "Отписаться от треда задачи",
		Tags:        []string{"Tasks"},
	}, func(ctx context.Context, in *UnsubscribeTaskInput) (*UnsubscribeTaskOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		if _, err := uuid.Parse(strings.TrimSpace(in.TaskID)); err != nil {
			return nil, huma.Error400BadRequest("invalid task_id")
		}

		viewer := resolveInboxViewer(ctx, deps.Repo, actor)
		targetAddr := strings.TrimSpace(in.Address)
		if targetAddr == "" {
			targetAddr = viewer.Address
		} else {
			parsed, err := contracts.ParseMailAddress(targetAddr)
			if err != nil || (parsed.Kind != contracts.MailRecipientHuman && parsed.Kind != contracts.MailRecipientAgent) {
				return nil, huma.Error422UnprocessableEntity("invalid address")
			}
			if parsed.Kind == contracts.MailRecipientHuman && parsed.Local != actor.ID && actor.Role != contracts.RoleAdmin {
				return nil, huma.Error403Forbidden("only admin can unsubscribe another human actor")
			}
			targetAddr = parsed.Raw
		}

		if err := deps.Repo.DeleteTaskSubscription(ctx, in.TaskID, targetAddr); err != nil {
			if errors.Is(err, contracts.ErrInvalidMailAddress) {
				return nil, huma.Error422UnprocessableEntity("invalid address")
			}
			return nil, huma.Error500InternalServerError("unsubscribe task failed")
		}
		out := &UnsubscribeTaskOutput{}
		out.Body.OK = true
		out.Body.TaskID = in.TaskID
		out.Body.SubscriberAddress = targetAddr
		return out, nil
	})
}

func handleTaskSubscriptionToggle(deps Dependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "task_id")))
		if err != nil {
			renderErrorPage(w, r, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
			return
		}
		handleTaskSubscriptionToggleForTaskID(w, r, deps, parsed.String(), resolveTaskIDCanonicalURLWithFallback(r.Context(), deps.Repo, parsed.String()))
	}
}

func handleTaskSubscriptionToggleForTaskID(w http.ResponseWriter, r *http.Request, deps Dependencies, taskID, redirectPath string) {
	res, err := authenticateHTTPRequest(r.Context(), deps.Repo, r)
	if err != nil {
		renderErrorPage(w, r, deps, http.StatusUnauthorized, "")
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil || res.Actor == nil {
		renderErrorPage(w, r, deps, http.StatusForbidden, "Требуется активная браузерная сессия.")
		return
	}
	if err := r.ParseForm(); err != nil {
		renderErrorPage(w, r, deps, http.StatusBadRequest, "Не удалось прочитать данные формы.")
		return
	}
	csrf := strings.TrimSpace(r.PostForm.Get("_csrf"))
	if !constantTimeEqual(csrf, res.Session.CSRFToken) {
		renderErrorPage(w, r, deps, http.StatusForbidden, "Неверный или устаревший CSRF-токен.")
		return
	}
	if _, err := deps.Repo.GetTask(r.Context(), taskID); errors.Is(err, store.ErrNotFound) {
		renderErrorPage(w, r, deps, http.StatusNotFound, "Задача не найдена.")
		return
	} else if err != nil {
		renderErrorPage(w, r, deps, http.StatusInternalServerError, "Не удалось загрузить задачу.")
		return
	}
	addr := contracts.FormatHumanMailAddress(res.Actor.ID)
	action := strings.ToLower(strings.TrimSpace(r.PostForm.Get("action")))
	switch action {
	case "unsubscribe":
		_ = deps.Repo.DeleteTaskSubscription(r.Context(), taskID, addr)
	default:
		_, _ = deps.Repo.UpsertTaskSubscription(r.Context(), store.TaskSubscriptionInput{
			TaskID:            taskID,
			SubscriberAddress: addr,
			ActorID:           res.Actor.ID,
			Source:            store.TaskSubscriptionSourceManual,
		})
	}
	if strings.TrimSpace(redirectPath) == "" {
		redirectPath = resolveTaskIDCanonicalURLWithFallback(r.Context(), deps.Repo, taskID)
	}
	http.Redirect(w, r, redirectPath, http.StatusSeeOther)
}
