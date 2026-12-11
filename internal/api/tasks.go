package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type ListTasksInput struct {
	Status     string `query:"status"`
	Phase      string `query:"phase"`
	Assignee   string `query:"assignee"`
	SpecID     string `query:"spec_id"`
	Repo       string `query:"repo"`
	ChangeSlug string `query:"change_slug"`
	Q          string `query:"q"`
	Limit      int    `query:"limit" default:"100"`
}

type ListTasksOutput struct {
	Body struct {
		Tasks []contracts.Task `json:"tasks"`
	}
}

type CreateTaskRequestInput struct {
	Body struct {
		ProjectKey      string               `json:"project_key,omitempty"`
		TicketKey       string               `json:"ticket_key,omitempty"`
		ChangeSlug      string               `json:"change_slug,omitempty"`
		Title           string               `json:"title" minLength:"1"`
		Description     string               `json:"description,omitempty"`
		Goal            string               `json:"goal,omitempty"`
		ExpectedOutcome string               `json:"expected_outcome,omitempty"`
		Status          contracts.TaskStatus `json:"status,omitempty"`
		Phase           contracts.SDDPhase   `json:"phase,omitempty"`
		AssigneeActorID string               `json:"assignee_actor_id,omitempty"`
		SpecID          string               `json:"spec_id,omitempty"`
		SpecSlug        string               `json:"spec_slug,omitempty"`
		RequirementRefs []string             `json:"requirement_refs,omitempty"`
		ScenarioIDs     []string             `json:"scenario_ids,omitempty"`
		LinkRole        string               `json:"link_role,omitempty"`
		IdempotencyKey  string               `json:"idempotency_key,omitempty"`
		RepoID          string               `json:"repo_id,omitempty"`
		RepoIDs         []string             `json:"repo_ids,omitempty"`
		PinnedURIs      []string             `json:"pinned_uris,omitempty"`
	}
}

type TaskOutput struct {
	Body contracts.Task
}

type GetTaskInput struct {
	ID string `path:"id" format:"uuid"`
}

type TaskDetailOutput struct {
	Body struct {
		Task       contracts.Task            `json:"task"`
		Pins       []contracts.TaskPinDetail `json:"pins"`
		Proposals  []store.ProposalRecord    `json:"proposals"`
		Admissions []contracts.Admission     `json:"admissions"`
	}
}

type PatchTaskInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		ExpectedRevision int64                      `json:"expected_revision" minimum:"1"`
		TicketKey        *string                    `json:"ticket_key,omitempty"`
		ChangeSlug       *string                    `json:"change_slug,omitempty"`
		Title            *string                    `json:"title,omitempty"`
		Description      *string                    `json:"description,omitempty"`
		Status           *contracts.TaskStatus      `json:"status,omitempty"`
		Phase            *contracts.SDDPhase        `json:"phase,omitempty"`
		AssigneeActorID  *string                    `json:"assignee_actor_id,omitempty"`
		SpecID           *string                    `json:"spec_id,omitempty"`
		PinnedURIs       *[]string                  `json:"pinned_uris,omitempty"`
		ExecutionReport  *contracts.ExecutionReport `json:"execution_report,omitempty"`
		Force            bool                       `json:"force,omitempty"`
	}
}

func validateTaskPinnedURIs(uris []string) ([]string, error) {
	if len(uris) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]struct{}, len(uris))
	out := make([]string, 0, len(uris))
	for _, raw := range uris {
		clean, err := openviking.ValidateResourceURI(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid pinned_uri %q: %w", raw, err)
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out, nil
}

func registerTaskRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-tasks",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks",
		Summary:     "List team tasks with optional status, phase, assignee, spec, and search filters",
	}, func(ctx context.Context, in *ListTasksInput) (*ListTasksOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 100
		}
		if limit > 500 {
			limit = 500
		}
		filter := store.TaskFilter{
			AssigneeActorID: strings.TrimSpace(in.Assignee),
			SpecID:          strings.TrimSpace(in.SpecID),
			RepoID:          strings.TrimSpace(in.Repo),
			ChangeSlug:      strings.TrimSpace(in.ChangeSlug),
			Query:           strings.TrimSpace(in.Q),
			Limit:           limit,
		}
		if s := strings.TrimSpace(in.Status); s != "" {
			st := contracts.TaskStatus(s)
			if !contracts.IsValidTaskStatus(st) {
				return nil, huma.Error400BadRequest("invalid task status filter")
			}
			filter.Status = st
		}
		if p := strings.TrimSpace(in.Phase); p != "" {
			ph := contracts.SDDPhase(p)
			if !contracts.IsValidSDDPhase(ph) {
				return nil, huma.Error400BadRequest("invalid SDD phase filter")
			}
			filter.Phase = ph
		}
		tasks, err := deps.Repo.ListTasks(ctx, filter)
		if err != nil {
			return nil, huma.Error500InternalServerError("list tasks failed", err)
		}
		out := &ListTasksOutput{}
		out.Body.Tasks = tasks
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-task",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks",
		Summary:     "Create a new team task bound to optional spec and viking://resources/ URIs",
	}, func(ctx context.Context, in *CreateTaskRequestInput) (*TaskOutput, error) {
		actor := actorFromCtx(ctx)
		title := strings.TrimSpace(in.Body.Title)
		if title == "" {
			return nil, huma.Error422UnprocessableEntity("task title is required")
		}
		status := in.Body.Status
		if status == "" {
			status = contracts.TaskStatusTodo
		} else if !contracts.IsValidTaskStatus(status) {
			return nil, huma.Error422UnprocessableEntity("invalid task status")
		}
		phase := in.Body.Phase
		if phase == "" {
			phase = contracts.PhaseSpec
		} else if !contracts.IsValidSDDPhase(phase) {
			return nil, huma.Error422UnprocessableEntity("invalid SDD phase")
		}
		pinnedURIs, err := validateTaskPinnedURIs(in.Body.PinnedURIs)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		var taskID string
		if idemKey := strings.TrimSpace(in.Body.IdempotencyKey); idemKey != "" {
			detID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("ctx:task:idem:"+actor.ID+":"+idemKey)).String()
			if existing, gErr := deps.Repo.GetTask(ctx, detID); gErr == nil && existing != nil {
				return &TaskOutput{Body: *existing}, nil
			}
			taskID = detID
		}

		repoLinks, err := resolveTaskRepositoriesOnCreate(ctx, deps.Repo, in.Body.RepoID, in.Body.RepoIDs, in.Body.SpecID)
		if err != nil {
			return nil, err
		}
		primaryRepo := strings.TrimSpace(in.Body.RepoID)
		if primaryRepo == "" && len(repoLinks) > 0 {
			primaryRepo = repoLinks[0].RepoID
		}

		traceSvc := newTaskTraceabilityService(deps)
		resolvedSpec, err := traceSvc.EnsureSpecForNewTask(ctx, service.EnsureTaskSpecInput{
			ActorID:         actor.ID,
			RepoName:        primaryRepo,
			SpecID:          strings.TrimSpace(in.Body.SpecID),
			SpecSlug:        strings.TrimSpace(in.Body.SpecSlug),
			IdempotencyKey:  strings.TrimSpace(in.Body.IdempotencyKey),
			ChangeSlug:      strings.TrimSpace(in.Body.ChangeSlug),
			TicketKey:       strings.TrimSpace(in.Body.TicketKey),
			Title:           title,
			Description:     in.Body.Description,
			Goal:            in.Body.Goal,
			ExpectedOutcome: in.Body.ExpectedOutcome,
		})
		if err != nil {
			return nil, mapTraceabilityError(err)
		}

		primaryRepoID := ""
		for _, link := range repoLinks {
			if link.Role == "primary" {
				primaryRepoID = link.RepoID
				break
			}
		}

		created, err := deps.Repo.CreateTask(ctx, store.CreateTaskInput{
			ID:              taskID,
			ProjectKey:      strings.TrimSpace(in.Body.ProjectKey),
			PrimaryRepoID:   primaryRepoID,
			TicketKey:       strings.TrimSpace(in.Body.TicketKey),
			ChangeSlug:      strings.TrimSpace(in.Body.ChangeSlug),
			Title:           title,
			Description:     in.Body.Description,
			Status:          status,
			Phase:           phase,
			AssigneeActorID: strings.TrimSpace(in.Body.AssigneeActorID),
			CreatedBy:       actor.ID,
			SpecID:          resolvedSpec.ID,
			PinnedURIs:      pinnedURIs,
		})
		if errors.Is(err, contracts.ErrInvalidURLSegment) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound(err.Error())
		}
		if errors.Is(err, store.ErrConflict) {
			if taskID != "" {
				if existing, gErr := deps.Repo.GetTask(ctx, taskID); gErr == nil && existing != nil {
					return &TaskOutput{Body: *existing}, nil
				}
			}
			return nil, huma.Error409Conflict("task already exists")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("create task failed", err)
		}

		if _, linkErr := traceSvc.BindTaskToSpecInternal(ctx, created.ID, resolvedSpec, in.Body.RequirementRefs, in.Body.ScenarioIDs, in.Body.LinkRole); linkErr != nil {
			return nil, mapTraceabilityError(linkErr)
		}

		if len(repoLinks) > 0 {
			if err := deps.Repo.SetTaskRepositories(ctx, created.ID, repoLinks); err != nil {
				return nil, huma.Error500InternalServerError("bind task repositories failed", err)
			}
		}

		autoSubscribeTaskCreators(ctx, deps.Repo, actor, created)

		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventTaskCreated,
			EntityID: created.ID,
			SpecID:   created.SpecID,
			Revision: created.Revision,
			Summary:  fmt.Sprintf("Task %q created by %s", created.Title, actor.ID),
			Payload: map[string]any{
				"task_id":    created.ID,
				"ticket_key": created.TicketKey,
				"status":     created.Status,
				"phase":      created.Phase,
			},
		})
		return &TaskOutput{Body: *created}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-task",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}",
		Summary:     "Get full task card including pinned materials, linked proposals, and spec admissions",
	}, func(ctx context.Context, in *GetTaskInput) (*TaskDetailOutput, error) {
		task, err := deps.Repo.GetTask(ctx, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get task failed", err)
		}

		rawPins, err := deps.Repo.TaskPins(ctx, task.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("get task pins failed", err)
		}
		pinDetails := make([]contracts.TaskPinDetail, 0, len(rawPins))
		for _, p := range rawPins {
			detail := contracts.TaskPinDetail{
				MaterialID:    p.ID,
				Title:         p.Title,
				PinnedSHA256:  p.SHA,
				LatestSHA256:  p.LatestSHA,
				Outdated:      p.LatestSHA != "" && p.LatestSHA != p.SHA,
				SourceVersion: p.Version,
			}
			if mat, err := deps.Repo.GetMaterial(ctx, p.ID); err == nil {
				detail.VikingURI = mat.VikingURI
				detail.Zone = mat.Zone
				if detail.Title == "" {
					detail.Title = mat.Title
				}
			}
			pinDetails = append(pinDetails, detail)
		}

		allProposals, err := deps.Repo.ListProposals(ctx, "")
		if err != nil {
			return nil, huma.Error500InternalServerError("list task proposals failed", err)
		}
		linkedProposals := make([]store.ProposalRecord, 0)
		for _, prop := range allProposals {
			if prop.TaskUUID == task.ID {
				linkedProposals = append(linkedProposals, prop)
			}
		}

		admissions := make([]contracts.Admission, 0)
		seenAdm := make(map[string]struct{})
		if directAdms, err := deps.Repo.ListTaskAdmissions(ctx, task.ID, 20); err == nil {
			for _, adm := range directAdms {
				seenAdm[adm.ID] = struct{}{}
				admissions = append(admissions, adm)
			}
		}
		if task.SpecID != "" {
			if adms, err := deps.Repo.ListAdmissions(ctx, task.SpecID, 20); err == nil {
				for _, adm := range adms {
					if _, dup := seenAdm[adm.ID]; dup {
						continue
					}
					if adm.TaskID != "" && adm.TaskID != task.ID {
						continue
					}
					seenAdm[adm.ID] = struct{}{}
					admissions = append(admissions, adm)
				}
			}
		}

		out := &TaskDetailOutput{}
		out.Body.Task = *task
		out.Body.Pins = pinDetails
		out.Body.Proposals = linkedProposals
		out.Body.Admissions = admissions
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "patch-task",
		Method:      http.MethodPatch,
		Path:        "/api/v1/tasks/{id}",
		Summary:     "Update task fields using optimistic concurrency (expected_revision)",
	}, func(ctx context.Context, in *PatchTaskInput) (*TaskOutput, error) {
		actor := actorFromCtx(ctx)
		if in.Body.Title != nil && strings.TrimSpace(*in.Body.Title) == "" {
			return nil, huma.Error422UnprocessableEntity("task title cannot be empty")
		}
		if in.Body.Status != nil && !contracts.IsValidTaskStatus(*in.Body.Status) {
			return nil, huma.Error422UnprocessableEntity("invalid task status")
		}
		if in.Body.Phase != nil && !contracts.IsValidSDDPhase(*in.Body.Phase) {
			return nil, huma.Error422UnprocessableEntity("invalid SDD phase")
		}
		var cleanURIs *[]string
		if in.Body.PinnedURIs != nil {
			validated, err := validateTaskPinnedURIs(*in.Body.PinnedURIs)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			cleanURIs = &validated
		}

		if in.Body.Status != nil && *in.Body.Status == contracts.TaskStatusDone {
			current, err := deps.Repo.GetTask(ctx, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("task not found")
			}
			if err != nil {
				return nil, huma.Error500InternalServerError("get task failed", err)
			}
			if current.Status != contracts.TaskStatusDone && !(in.Body.Force && actor.Role == contracts.RoleAdmin) {
				approvedPages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
					TaskID: current.ID,
					Status: store.ActionPageStatusAnswered,
					Limit:  1,
				})
				if err != nil {
					return nil, huma.Error500InternalServerError("list action pages failed", err)
				}
				if len(approvedPages) == 0 {
					return nil, huma.Error409Conflict("Нельзя перевести задачу в done без утверждённого CHECKPOINT 2 (/pages/{id}). Опубликуйте checkpoint --stage review и дождитесь утверждения.")
				}
			}
		}

		updated, err := deps.Repo.UpdateTask(ctx, in.ID, store.UpdateTaskInput{
			ExpectedRevision: in.Body.ExpectedRevision,
			TicketKey:        in.Body.TicketKey,
			ChangeSlug:       in.Body.ChangeSlug,
			Title:            in.Body.Title,
			Description:      in.Body.Description,
			Status:           in.Body.Status,
			Phase:            in.Body.Phase,
			AssigneeActorID:  in.Body.AssigneeActorID,
			SpecID:           in.Body.SpecID,
			PinnedURIs:       cleanURIs,
		})
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound(err.Error())
		}
		if errors.Is(err, store.ErrConflict) {
			curRev := int64(0)
			if cur, getErr := deps.Repo.GetTask(ctx, in.ID); getErr == nil {
				curRev = cur.Revision
			}
			return nil, huma.Error409Conflict(fmt.Sprintf("task revision conflict: current revision is %d", curRev))
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("update task failed", err)
		}

		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventTaskUpdated,
			EntityID: updated.ID,
			SpecID:   updated.SpecID,
			Revision: updated.Revision,
			Summary:  fmt.Sprintf("Task %q updated to %s (%s) by %s", updated.Title, updated.Status, updated.Phase, actor.ID),
			Payload: map[string]any{
				"task_id":  updated.ID,
				"status":   updated.Status,
				"phase":    updated.Phase,
				"revision": updated.Revision,
			},
		})
		if updated.Status == contracts.TaskStatusDone || updated.Status == contracts.TaskStatusArchived {
			autoCloseOpenTaskActionPages(ctx, deps, actor, updated)
		}
		if updated.Status == contracts.TaskStatusDone && in.Body.ExecutionReport != nil {
			publishTaskExecutionReport(ctx, deps, actor, updated, *in.Body.ExecutionReport)
		}
		return &TaskOutput{Body: *updated}, nil
	})

	registerTaskTraceabilityRoutes(api, deps)
}

func publishTaskExecutionReport(ctx context.Context, deps Dependencies, actor *store.Actor, task *contracts.Task, report contracts.ExecutionReport) {
	if deps.Repo == nil || task == nil {
		return
	}
	body := contracts.FormatExecutionReportMarkdown(report)
	if body == "" {
		return
	}
	authorID := "system"
	authorKind := store.TaskMessageAuthorSystem
	fromAddr := "system@ctx"
	if actor != nil && strings.TrimSpace(actor.ID) != "" {
		authorID = actor.ID
		fromAddr = actor.ID + "@ctx"
	}
	msg := store.TaskMessage{
		TaskID:         task.ID,
		IdempotencyKey: fmt.Sprintf("exec-report:%s:%d", task.ID, task.Revision),
		AuthorActorID:  authorID,
		AuthorKind:     authorKind,
		FromAddress:    fromAddr,
		ToAddress:      "team@all",
		Audience:       store.AudienceTeam,
		Kind:           store.TaskMessageKindStatusNote,
		BodyMarkdown:   body,
	}
	ev := &contracts.Event{
		Kind:     contracts.EventTaskMessagePosted,
		EntityID: task.ID,
		SpecID:   task.SpecID,
		Revision: task.Revision,
		Summary:  fmt.Sprintf("Execution report posted for task %q by %s", task.Title, authorID),
		Payload: map[string]any{
			"task_id":      task.ID,
			"kind":         store.TaskMessageKindStatusNote,
			"from_address": fromAddr,
			"to_address":   "team@all",
			"commit_sha":   strings.TrimSpace(report.CommitSHA),
		},
	}
	_, _, _ = deps.Repo.PostTaskMessage(ctx, msg, ev)
}

func autoCloseOpenTaskActionPages(ctx context.Context, deps Dependencies, actor *store.Actor, task *contracts.Task) {
	if deps.Repo == nil || task == nil || actor == nil {
		return
	}
	openPages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		TaskID: task.ID,
		Status: store.ActionPageStatusOpen,
		Limit:  200,
	})
	if err != nil || len(openPages) == 0 {
		return
	}
	closeReason := fmt.Sprintf("Задача завершена (%s)", task.Status)
	auditAgent, auditSession := auditAgentAndSession(ctx)
	for _, p := range openPages {
		closed, closedNow, cErr := deps.Repo.CloseActionPage(ctx, p.ID, actor.ID, closeReason)
		if cErr != nil || !closedNow {
			continue
		}
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    actor.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "action_page.closed",
			Decision:   "allow",
			Audience:   closed.Audience,
			Reason:     "auto_close_on_task_" + string(task.Status),
			FilePath:   "/pages/" + closed.ID,
			FileSHA256: closed.ContentSHA256,
		}})
		evPayload := map[string]any{
			"page_id":            closed.ID,
			"task_id":            closed.TaskID,
			"actor_id":           actor.ID,
			"recipient_actor_id": closed.RecipientActorID,
			"audience":           closed.Audience,
			"reason":             closeReason,
		}
		if closed.Audience == store.AudienceRestricted {
			evPayload["visible_actors"] = collectRestrictedAudienceActors(ctx, deps.Repo, closed.CreatedBy, closed.RecipientActorID, closed.TaskID)
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventActionPageClosed,
			EntityID: closed.ID,
			Summary:  "Action page " + shortSHA(closed.ID) + " auto-closed on task " + string(task.Status),
			Payload:  evPayload,
		})
	}
}
