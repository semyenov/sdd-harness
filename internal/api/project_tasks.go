package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type MyAssignmentsOutput struct {
	Body struct {
		Items []store.ProjectAssignment `json:"items"`
	}
}
type ProjectTaskPath struct {
	Project string `path:"project" pattern:"^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$"`
	Ticket  string `path:"ticket" pattern:"^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$"`
}
type ResolveProjectTaskInput struct {
	ProjectTaskPath
	Body struct {
		Title   string `json:"title" minLength:"1" maxLength:"500"`
		LocalID string `json:"local_id,omitempty" format:"uuid"`
		RepoID  string `json:"repo_id,omitempty" maxLength:"255"`
	}
}
type ProjectTaskIdentity struct {
	ID string `json:"id"`
}
type ProjectTaskIdentityOutput struct{ Body ProjectTaskIdentity }

func registerProjectTaskRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{OperationID: "my-project-assignments", Method: http.MethodGet, Path: "/api/v1/projects/{project}/assignments/mine"}, func(ctx context.Context, in *struct {
		Project string `path:"project"`
	}) (*MyAssignmentsOutput, error) {
		items, err := deps.Repo.MyProjectAssignments(ctx, in.Project, actorFromCtx(ctx).ID)
		if err != nil {
			return nil, workflowError(err)
		}
		out := &MyAssignmentsOutput{}
		out.Body.Items = items
		return out, nil
	})
	const path = "/api/v1/projects/{project}/tickets/{ticket}"
	huma.Register(api, huma.Operation{OperationID: "lookup-project-task", Method: http.MethodGet, Path: path}, func(ctx context.Context, in *ProjectTaskPath) (*ProjectTaskIdentityOutput, error) {
		id, err := deps.Repo.LookupProjectTask(ctx, store.ProjectTaskKey{Project: in.Project, Ticket: in.Ticket})
		return projectTaskOutput(id, err)
	})
	huma.Register(api, huma.Operation{OperationID: "resolve-project-task", Method: http.MethodPut, Path: path}, func(ctx context.Context, in *ResolveProjectTaskInput) (*ProjectTaskIdentityOutput, error) {
		title := strings.TrimSpace(in.Body.Title)
		if title == "" {
			return nil, huma.Error422UnprocessableEntity("task title is required")
		}
		id, err := deps.Repo.ResolveProjectTask(ctx, store.ProjectTaskKey{Project: in.Project, Ticket: in.Ticket}, title, actorFromCtx(ctx).ID, in.Body.LocalID)
		return projectTaskOutput(id, err)
	})
}

func projectTaskOutput(id string, err error) (*ProjectTaskIdentityOutput, error) {
	if errors.Is(err, store.ErrConflict) {
		return nil, huma.Error409Conflict("project or local task binding conflicts with an existing task")
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("project task not found")
	}
	if err != nil {
		return nil, huma.Error500InternalServerError("project task request failed")
	}
	return &ProjectTaskIdentityOutput{Body: ProjectTaskIdentity{ID: id}}, nil
}
