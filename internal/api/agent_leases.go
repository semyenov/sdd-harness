package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type LeaseHeartbeatInput struct {
	Body struct {
		WorktreeKey       string             `json:"worktree_key" minLength:"1" maxLength:"180"`
		ParentWorktreeKey string             `json:"parent_worktree_key,omitempty" maxLength:"180"`
		ParentSessionID   string             `json:"parent_session_id,omitempty" maxLength:"128"`
		Role              string             `json:"role,omitempty" maxLength:"32"`
		TaskID            string             `json:"task_id,omitempty"`
		RepoName          string             `json:"repo_name,omitempty" maxLength:"128"`
		Branch            string             `json:"branch,omitempty" maxLength:"128"`
		AgentKind         string             `json:"agent_kind,omitempty" maxLength:"32"`
		SessionID         string             `json:"session_id,omitempty" maxLength:"128"`
		Phase             contracts.SDDPhase `json:"phase,omitempty"`
		State             string             `json:"state,omitempty" enum:",working,waiting_human,idle"`
		WaitingPageID     string             `json:"waiting_page_id,omitempty"`
		ConflictSummary   string             `json:"conflict_summary,omitempty" maxLength:"300"`
		ActivitySummary   string             `json:"activity_summary,omitempty" maxLength:"160"`
		TaskProgress      string             `json:"task_progress,omitempty" maxLength:"32"`
		TTLSeconds        int                `json:"ttl_seconds,omitempty"`
	}
}

type LeaseTakeoverInput struct {
	Body struct {
		WorktreeKey       string             `json:"worktree_key" minLength:"1" maxLength:"180"`
		ParentWorktreeKey string             `json:"parent_worktree_key,omitempty" maxLength:"180"`
		ParentSessionID   string             `json:"parent_session_id,omitempty" maxLength:"128"`
		Role              string             `json:"role,omitempty" maxLength:"32"`
		TaskID            string             `json:"task_id,omitempty"`
		RepoName          string             `json:"repo_name,omitempty" maxLength:"128"`
		Branch            string             `json:"branch,omitempty" maxLength:"128"`
		AgentKind         string             `json:"agent_kind,omitempty" maxLength:"32"`
		SessionID         string             `json:"session_id,omitempty" maxLength:"128"`
		Phase             contracts.SDDPhase `json:"phase,omitempty"`
		State             string             `json:"state,omitempty" enum:",working,waiting_human,idle"`
		WaitingPageID     string             `json:"waiting_page_id,omitempty"`
		ConflictSummary   string             `json:"conflict_summary,omitempty" maxLength:"300"`
		ActivitySummary   string             `json:"activity_summary,omitempty" maxLength:"160"`
		TaskProgress      string             `json:"task_progress,omitempty" maxLength:"32"`
		Reason            string             `json:"reason,omitempty" maxLength:"240"`
		TTLSeconds        int                `json:"ttl_seconds,omitempty"`
	}
}

type LeaseReleaseInput struct {
	Body struct {
		WorktreeKey string `json:"worktree_key" minLength:"1" maxLength:"180"`
	}
}

type LeaseOutput struct {
	Body struct {
		Lease store.AgentLease `json:"lease"`
	}
}

type ListLeasesInput struct {
	ActiveOnly        string `query:"active_only"`
	TaskID            string `query:"task_id"`
	ActorID           string `query:"actor_id"`
	ParentWorktreeKey string `query:"parent_worktree_key"`
	Limit             int    `query:"limit"`
}

type ListLeasesOutput struct {
	Body struct {
		Leases []store.AgentLease `json:"leases"`
	}
}

func canActorViewWaitingPage(ctx context.Context, repo store.Repository, actor *store.Actor, pageID string) (bool, error) {
	id := strings.TrimSpace(pageID)
	if id == "" {
		return true, nil
	}
	page, err := repo.GetActionPage(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	var extra []string
	if page.Response != nil && strings.TrimSpace(page.Response.ActorID) != "" {
		extra = append(extra, page.Response.ActorID)
	}
	return canAccessTaskMail(ctx, repo, actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID, extra...), nil
}

func scanLeaseTextFields(deps Dependencies, texts ...string) error {
	var nonEmpty []string
	for _, t := range texts {
		if strings.TrimSpace(t) != "" {
			nonEmpty = append(nonEmpty, t)
		}
	}
	if len(nonEmpty) == 0 {
		return nil
	}
	if deps.Scanner == nil {
		return huma.Error503ServiceUnavailable("scanner unavailable")
	}
	if !scanTextClean(deps.Scanner, nonEmpty...) {
		return huma.Error422UnprocessableEntity("remove sensitive data or PII from lease fields")
	}
	return nil
}

func registerAgentLeaseRoutes(r chi.Router, api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "heartbeat-agent-lease",
		Method:      http.MethodPost,
		Path:        "/api/v1/leases/heartbeat",
		Summary:     "Acquire or refresh an active agent lease for a logical worktree key",
	}, func(ctx context.Context, in *LeaseHeartbeatInput) (*LeaseOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot hold worktree leases")
		}
		normActivity := store.NormalizeLeaseActivitySummary(in.Body.ActivitySummary)
		if err := scanLeaseTextFields(deps, in.Body.RepoName, in.Body.Branch, in.Body.Role, in.Body.ConflictSummary, in.Body.ActivitySummary, normActivity, in.Body.TaskProgress); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Body.WaitingPageID) != "" {
			visible, vErr := canActorViewWaitingPage(ctx, deps.Repo, actor, in.Body.WaitingPageID)
			if vErr != nil {
				return nil, huma.Error500InternalServerError("verify waiting_page_id failed", vErr)
			}
			if !visible {
				return nil, huma.Error404NotFound("referenced task, page, or actor not found")
			}
		}
		exec := executorFromCtx(ctx)
		sessionID := contracts.SanitizeAgentSession(in.Body.SessionID)
		if sessionID == "" {
			sessionID = contracts.SanitizeAgentSession(exec.SessionID)
		}
		if sessionID == "" {
			return nil, huma.Error422UnprocessableEntity("valid session_id is required")
		}
		agentKind := contracts.SanitizeAgentKind(in.Body.AgentKind)
		if agentKind == "" {
			agentKind = contracts.SanitizeAgentKind(exec.AgentKind)
		}
		ttl := time.Duration(in.Body.TTLSeconds) * time.Second
		lease := store.AgentLease{
			WorktreeKey:       in.Body.WorktreeKey,
			ParentWorktreeKey: in.Body.ParentWorktreeKey,
			ParentSessionID:   in.Body.ParentSessionID,
			Role:              in.Body.Role,
			TaskID:            in.Body.TaskID,
			RepoName:          in.Body.RepoName,
			Branch:            in.Body.Branch,
			ActorID:           actor.ID,
			AgentKind:         agentKind,
			SessionID:         sessionID,
			Phase:             in.Body.Phase,
			State:             in.Body.State,
			WaitingPageID:     in.Body.WaitingPageID,
			ConflictSummary:   in.Body.ConflictSummary,
			ActivitySummary:   in.Body.ActivitySummary,
			TaskProgress:      in.Body.TaskProgress,
		}
		stored, err := deps.Repo.AcquireOrHeartbeatAgentLease(ctx, lease, ttl, false, actor.Role == contracts.RoleAdmin)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrLeaseConflict):
				return nil, huma.Error409Conflict(fmt.Sprintf(
					"worktree %s is held by %s (%s, session=%s, expires=%s)",
					stored.WorktreeKey, stored.ActorID, stored.AgentKind, stored.SessionID, stored.ExpiresAt.UTC().Format(time.RFC3339),
				))
			case errors.Is(err, store.ErrLeaseForbidden):
				return nil, huma.Error403Forbidden("only lease owner or admin can modify this lease")
			case errors.Is(err, store.ErrLeaseInput):
				return nil, huma.Error422UnprocessableEntity("invalid lease fields or worktree_key")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("referenced task, page, or actor not found")
			default:
				return nil, huma.Error500InternalServerError("heartbeat lease failed", err)
			}
		}
		autoSubscribeLeaseAgent(ctx, deps.Repo, &stored)
		out := &LeaseOutput{}
		out.Body.Lease = stored
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "takeover-agent-lease",
		Method:      http.MethodPost,
		Path:        "/api/v1/leases/takeover",
		Summary:     "Explicitly take over an agent lease (same actor or admin only)",
	}, func(ctx context.Context, in *LeaseTakeoverInput) (*LeaseOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot take over leases")
		}
		key := contracts.SanitizeWorktreeKey(in.Body.WorktreeKey)
		if key == "" {
			return nil, huma.Error422UnprocessableEntity("invalid worktree_key")
		}
		normActivity := store.NormalizeLeaseActivitySummary(in.Body.ActivitySummary)
		if err := scanLeaseTextFields(deps, in.Body.RepoName, in.Body.Branch, in.Body.Role, in.Body.ConflictSummary, in.Body.ActivitySummary, normActivity, in.Body.TaskProgress, in.Body.Reason); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Body.WaitingPageID) != "" {
			visible, vErr := canActorViewWaitingPage(ctx, deps.Repo, actor, in.Body.WaitingPageID)
			if vErr != nil {
				return nil, huma.Error500InternalServerError("verify waiting_page_id failed", vErr)
			}
			if !visible {
				return nil, huma.Error404NotFound("referenced task, page, or actor not found")
			}
		}
		exec := executorFromCtx(ctx)
		sessionID := contracts.SanitizeAgentSession(in.Body.SessionID)
		if sessionID == "" {
			sessionID = contracts.SanitizeAgentSession(exec.SessionID)
		}
		if sessionID == "" {
			return nil, huma.Error422UnprocessableEntity("valid session_id is required")
		}
		agentKind := contracts.SanitizeAgentKind(in.Body.AgentKind)
		if agentKind == "" {
			agentKind = contracts.SanitizeAgentKind(exec.AgentKind)
		}
		ttl := time.Duration(in.Body.TTLSeconds) * time.Second
		lease := store.AgentLease{
			WorktreeKey:       key,
			ParentWorktreeKey: in.Body.ParentWorktreeKey,
			ParentSessionID:   in.Body.ParentSessionID,
			Role:              in.Body.Role,
			TaskID:            in.Body.TaskID,
			RepoName:          in.Body.RepoName,
			Branch:            in.Body.Branch,
			ActorID:           actor.ID,
			AgentKind:         agentKind,
			SessionID:         sessionID,
			Phase:             in.Body.Phase,
			State:             in.Body.State,
			WaitingPageID:     in.Body.WaitingPageID,
			ConflictSummary:   in.Body.ConflictSummary,
			ActivitySummary:   in.Body.ActivitySummary,
			TaskProgress:      in.Body.TaskProgress,
		}
		stored, err := deps.Repo.AcquireOrHeartbeatAgentLease(ctx, lease, ttl, true, actor.Role == contracts.RoleAdmin)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrLeaseForbidden):
				return nil, huma.Error403Forbidden("only lease owner or admin can take over an active lease")
			case errors.Is(err, store.ErrLeaseInput):
				return nil, huma.Error422UnprocessableEntity("invalid lease fields")
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("referenced task, page, or actor not found")
			default:
				return nil, huma.Error500InternalServerError("takeover lease failed", err)
			}
		}
		autoSubscribeLeaseAgent(ctx, deps.Repo, &stored)
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      stored.Phase,
			HookEvent:  "agent_lease.takeover",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "worktree_key=" + stored.WorktreeKey,
		}})
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventAgentLeaseUpdated,
			EntityID: stored.WorktreeKey,
			Summary:  fmt.Sprintf("Lease %s taken over by %s", stored.WorktreeKey, actor.ID),
			Payload: map[string]any{
				"worktree_key":        stored.WorktreeKey,
				"parent_worktree_key": stored.ParentWorktreeKey,
				"parent_session_id":   stored.ParentSessionID,
				"role":                stored.Role,
				"task_id":             stored.TaskID,
				"actor_id":            stored.ActorID,
				"agent_kind":          stored.AgentKind,
				"session_id":          stored.SessionID,
				"phase":               string(stored.Phase),
				"state":               stored.State,
				"action":              "takeover",
			},
		})
		out := &LeaseOutput{}
		out.Body.Lease = stored
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "release-agent-lease",
		Method:      http.MethodPost,
		Path:        "/api/v1/leases/release",
		Summary:     "Release an agent worktree lease (same actor or admin only)",
	}, func(ctx context.Context, in *LeaseReleaseInput) (*LeaseOutput, error) {
		actor := actorFromCtx(ctx)
		released, status, msg := releaseAgentLeaseCore(ctx, deps, actor, in.Body.WorktreeKey)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &LeaseOutput{}
		out.Body.Lease = released
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-agent-leases",
		Method:      http.MethodGet,
		Path:        "/api/v1/leases",
		Summary:     "List active or historical agent worktree leases",
	}, func(ctx context.Context, in *ListLeasesInput) (*ListLeasesOutput, error) {
		actor := actorFromCtx(ctx)
		activeOnly := !strings.EqualFold(strings.TrimSpace(in.ActiveOnly), "false")
		leases, err := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{
			ActiveOnly:        activeOnly,
			TaskID:            in.TaskID,
			ActorID:           in.ActorID,
			ParentWorktreeKey: in.ParentWorktreeKey,
			Limit:             in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list leases failed", err)
		}
		// Редактируем waiting_page_id, если у вызывающего актора нет ACL на restricted-страницу.
		pageACL := make(map[string]bool)
		for i := range leases {
			pid := strings.TrimSpace(leases[i].WaitingPageID)
			if pid == "" {
				continue
			}
			allowed, checked := pageACL[pid]
			if !checked {
				var vErr error
				allowed, vErr = canActorViewWaitingPage(ctx, deps.Repo, actor, pid)
				if vErr != nil {
					allowed = false
				}
				pageACL[pid] = allowed
			}
			if !allowed {
				leases[i].WaitingPageID = ""
			}
		}
		out := &ListLeasesOutput{}
		out.Body.Leases = leases
		return out, nil
	})

	// Операторский пульт активных агентов GET /agents.
	r.Get("/agents", func(w http.ResponseWriter, req *http.Request) {
		handleGetAgentsHTML(w, req, deps)
	})

	// HTML форма освобождения lease из /agents, /inbox и /tasks (строго cookie + CSRF).
	r.Post("/leases/release", func(w http.ResponseWriter, req *http.Request) {
		res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || res.AuthMode != "cookie" || res.Session == nil {
			http.Error(w, "cookie session required", http.StatusForbidden)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
		if err := req.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
			http.Error(w, "invalid csrf token", http.StatusForbidden)
			return
		}
		webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
		_, status, msg := releaseAgentLeaseCore(webCtx, deps, res.Actor, req.PostFormValue("worktree_key"))
		if status != http.StatusOK {
			http.Error(w, msg, status)
			return
		}
		redirectTo := "/inbox"
		ret := strings.TrimSpace(req.PostFormValue("return_to"))
		if safeAgents := safeAgentsReturnPath(ret); safeAgents != "" {
			redirectTo = safeAgents
		} else if ret == "/tasks" || ret == "/inbox" {
			redirectTo = ret
		}
		http.Redirect(w, req, redirectTo, http.StatusSeeOther)
	})
}

func releaseAgentLeaseCore(ctx context.Context, deps Dependencies, actor *store.Actor, rawKey string) (store.AgentLease, int, string) {
	if actor == nil || actor.Role == contracts.RoleViewer {
		return store.AgentLease{}, http.StatusForbidden, "viewer role cannot release leases"
	}
	key := contracts.SanitizeWorktreeKey(rawKey)
	if key == "" {
		return store.AgentLease{}, http.StatusUnprocessableEntity, "invalid worktree_key"
	}
	released, err := deps.Repo.ReleaseAgentLease(ctx, key, actor.ID, actor.Role == contracts.RoleAdmin)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return store.AgentLease{}, http.StatusNotFound, "lease not found"
		case errors.Is(err, store.ErrLeaseForbidden):
			return store.AgentLease{}, http.StatusForbidden, "only lease owner or admin can release a lease"
		case errors.Is(err, store.ErrLeaseInput):
			return store.AgentLease{}, http.StatusUnprocessableEntity, "invalid worktree_key"
		default:
			return store.AgentLease{}, http.StatusInternalServerError, "release lease failed"
		}
	}
	auditAgent, auditSession := auditAgentAndSession(ctx)
	_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    actor.ID,
		AgentKind:  auditAgent,
		SessionID:  auditSession,
		Phase:      released.Phase,
		HookEvent:  "agent_lease.released",
		Decision:   "allow",
		Audience:   store.AudienceTeam,
		Reason:     "worktree_key=" + released.WorktreeKey,
	}})
	_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventAgentLeaseUpdated,
		EntityID: released.WorktreeKey,
		Summary:  fmt.Sprintf("Lease %s released by %s", released.WorktreeKey, actor.ID),
		Payload: map[string]any{
			"worktree_key":        released.WorktreeKey,
			"parent_worktree_key": released.ParentWorktreeKey,
			"parent_session_id":   released.ParentSessionID,
			"role":                released.Role,
			"task_id":             released.TaskID,
			"actor_id":            released.ActorID,
			"agent_kind":          released.AgentKind,
			"session_id":          released.SessionID,
			"phase":               string(released.Phase),
			"state":               released.State,
			"action":              "released",
		},
	})
	return released, http.StatusOK, ""
}

func leaseStateLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case store.AgentLeaseStateWaitingHuman:
		return "Ждет ответа"
	case store.AgentLeaseStateIdle:
		return "Простаивает"
	case store.AgentLeaseStateReleased:
		return "Освобожден"
	default:
		return "Работает"
	}
}

func leasePhaseLabel(phase contracts.SDDPhase) string {
	switch phase {
	case contracts.PhaseSpec:
		return "Спецификация"
	case contracts.PhaseImplement:
		return "Реализация"
	case contracts.PhaseReview:
		return "Ревью"
	default:
		return string(phase)
	}
}

func formatRelativeHeartbeat(hb, now time.Time) string {
	if hb.IsZero() {
		return ""
	}
	d := now.Sub(hb)
	if d < 5*time.Second {
		return "только что"
	}
	if d < time.Minute {
		return fmt.Sprintf("%d сек назад", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d мин назад", int(d.Minutes()))
	}
	return fmt.Sprintf("%d ч назад", int(d.Hours()))
}

func truncateMaxRunes(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

// buildActiveAgentLeaseViews собирает список активных агентов для Go SSR панели /inbox и /tasks с ACL-проверкой ссылок на /pages/{id}.
func buildActiveAgentLeaseViews(
	ctx context.Context,
	repo store.Repository,
	res *authResult,
	actorNames map[string]string,
	visibleOpenPages []store.ActionPage,
) ([]activeAgentLeaseView, map[string]activeAgentLeaseView) {
	leases, err := repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 50})
	if err != nil || len(leases) == 0 {
		return nil, nil
	}
	return buildActiveAgentLeaseViewsFromLeases(ctx, repo, res, actorNames, visibleOpenPages, leases, true)
}

// buildActiveAgentLeaseViewsFromLeases преобразует заранее загруженные agent_leases в view-модели
// с ACL-проверкой ссылок на /pages/{id} (строго по visibleOpenPages) и опциональной предзагрузкой метаданных задач/L0 status_note.
func buildActiveAgentLeaseViewsFromLeases(
	ctx context.Context,
	repo store.Repository,
	res *authResult,
	actorNames map[string]string,
	visibleOpenPages []store.ActionPage,
	leases []store.AgentLease,
	loadTaskMeta bool,
) ([]activeAgentLeaseView, map[string]activeAgentLeaseView) {
	if len(leases) == 0 {
		return nil, nil
	}
	type actorSessionKey struct {
		actorID   string
		sessionID string
	}
	openByID := make(map[string]store.ActionPage, len(visibleOpenPages))
	openByActorSession := make(map[actorSessionKey]store.ActionPage, len(visibleOpenPages))
	for _, p := range visibleOpenPages {
		if p.Status != store.ActionPageStatusOpen {
			continue
		}
		openByID[p.ID] = p
		if p.CreatedBy != "" && p.CreatedBySession != "" {
			k := actorSessionKey{actorID: p.CreatedBy, sessionID: p.CreatedBySession}
			if _, exists := openByActorSession[k]; !exists {
				openByActorSession[k] = p
			}
		}
	}

	canCookieMutate := res != nil && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	isAdmin := res != nil && res.Actor != nil && res.Actor.Role == contracts.RoleAdmin
	var viewerActor *store.Actor
	viewerActorID := ""
	if res != nil && res.Actor != nil {
		viewerActor = res.Actor
		viewerActorID = res.Actor.ID
	}

	// Предзагружаем метаданные задач и последние ACL-проверенные L0 status_note по уникальным task_id,
	// только когда это требуется (например, для списков /inbox и /tasks).
	taskByID := make(map[string]*contracts.Task)
	statusNoteByTask := make(map[string]string)
	if loadTaskMeta && repo != nil {
		seenTasks := make(map[string]bool)
		for _, l := range leases {
			tid := strings.TrimSpace(l.TaskID)
			if tid == "" || seenTasks[tid] {
				continue
			}
			seenTasks[tid] = true
			if t, tErr := repo.GetTask(ctx, tid); tErr == nil && t != nil {
				taskByID[tid] = t
			}
			if viewerActor == nil {
				continue
			}
			msgs, mErr := repo.ListTaskMessages(ctx, store.TaskMessageFilter{
				TaskID:        tid,
				Kind:          store.TaskMessageKindStatusNote,
				ViewerActorID: viewerActorID,
				ViewerIsAdmin: isAdmin,
				EnforceACL:    true,
				Limit:         20,
			})
			if mErr != nil || len(msgs) == 0 {
				continue
			}
			var bestMsg *store.TaskMessage
			for i := range msgs {
				m := &msgs[i]
				if m.Kind != store.TaskMessageKindStatusNote {
					continue
				}
				if !canAccessTaskMail(ctx, repo, viewerActor, m.Audience, m.AuthorActorID, m.RecipientActorID, m.TaskID) {
					continue
				}
				if strings.TrimSpace(stripMarkdownSnippetNoise(m.BodyMarkdown)) == "" {
					continue
				}
				if bestMsg == nil || m.CreatedAt.After(bestMsg.CreatedAt) {
					bestMsg = m
				}
			}
			if bestMsg != nil {
				statusNoteByTask[tid] = truncateMaxRunes(stripMarkdownSnippetNoise(bestMsg.BodyMarkdown), 140)
			}
		}
	}

	now := time.Now().UTC()
	views := make([]activeAgentLeaseView, 0, len(leases))
	byTask := make(map[string]activeAgentLeaseView)
	for _, l := range leases {
		waitingPath := ""
		if l.WaitingPageID != "" {
			// Ссылку на страницу показываем строго если страница прошла SQL/store ACL в visibleOpenPages.
			if wp, ok := openByID[l.WaitingPageID]; ok {
				waitingPath = resolveActionPageCanonicalURLWithFallback(ctx, repo, wp)
			}
		} else if p, ok := openByActorSession[actorSessionKey{actorID: l.ActorID, sessionID: l.SessionID}]; ok {
			waitingPath = resolveActionPageCanonicalURLWithFallback(ctx, repo, p)
		}
		state := l.State
		if waitingPath != "" && (state == store.AgentLeaseStateWorking || state == store.AgentLeaseStateIdle) {
			state = store.AgentLeaseStateWaitingHuman
		}
		branch := strings.TrimSpace(l.Branch)
		if branch == "" {
			branch = l.WorktreeKey
		}
		taskPath := ""
		taskTitle := ""
		ticketKey := ""
		statusNote := ""
		if l.TaskID != "" {
			if t, ok := taskByID[l.TaskID]; ok {
				taskTitle = t.Title
				ticketKey = t.TicketKey
				taskPath = resolveTaskCanonicalURLWithFallback(ctx, repo, t)
			} else {
				taskPath = resolveTaskIDCanonicalURLWithFallback(ctx, repo, l.TaskID)
			}
			statusNote = statusNoteByTask[l.TaskID]
		}
		v := activeAgentLeaseView{
			WorktreeKey:       l.WorktreeKey,
			ParentWorktreeKey: l.ParentWorktreeKey,
			ParentSessionID:   l.ParentSessionID,
			Role:              l.Role,
			Branch:            branch,
			ActorName:         resolveActorName(actorNames, l.ActorID),
			AgentBadge:        formatExecutorBadge(contracts.ExecutorAgent, l.AgentKind),
			Phase:             string(l.Phase),
			PhaseLabel:        leasePhaseLabel(l.Phase),
			State:             state,
			StateLabel:        leaseStateLabel(state),
			IsWaiting:         state == store.AgentLeaseStateWaitingHuman,
			WaitingPagePath:   waitingPath,
			TaskPath:          taskPath,
			TaskTitle:         taskTitle,
			TicketKey:         ticketKey,
			ActivitySummary:   l.ActivitySummary,
			TaskProgress:      l.TaskProgress,
			StatusNote:        statusNote,
			ConflictSummary:   l.ConflictSummary,
			HeartbeatAt:       l.HeartbeatAt.UTC().Format("15:04:05 UTC"),
			HeartbeatRelative: formatRelativeHeartbeat(l.HeartbeatAt, now),
			CanRelease:        canCookieMutate && (isAdmin || l.ActorID == res.Actor.ID),
		}
		views = append(views, v)
		if l.TaskID != "" {
			if _, exists := byTask[l.TaskID]; !exists {
				byTask[l.TaskID] = v
			}
		}
	}
	return views, byTask
}
