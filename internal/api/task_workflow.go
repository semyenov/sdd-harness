package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type WorkflowInput struct {
	ID   string `path:"id" format:"uuid"`
	Body store.WorkflowCommand
}
type WorkflowOutput struct{ Body store.Workflow }
type WorkflowReceiptOutput struct{ Body store.WorkflowReceipt }

func registerWorkflowRoutes(api huma.API, deps Dependencies) {
	const path = "/api/v1/tasks/{id}/workflow"
	huma.Register(api, huma.Operation{OperationID: "read-task-workflow", Method: http.MethodGet, Path: path}, func(ctx context.Context, in *GetTaskInput) (*WorkflowOutput, error) {
		w, err := deps.Repo.ReadWorkflow(ctx, in.ID)
		if err != nil {
			return nil, workflowError(err)
		}
		return &WorkflowOutput{Body: w}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "update-task-workflow", Method: http.MethodPost, Path: path}, func(ctx context.Context, in *WorkflowInput) (*WorkflowReceiptOutput, error) {
		actor := actorFromCtx(ctx)
		command := in.Body
		// A bearer credential identifies the participant but does not attest a human gesture.
		if command.Action == "approve" || command.Action == "accept" || command.Action == "return" {
			return nil, workflowError(store.ErrWorkflowAuthority)
		}
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("workflow scanner unavailable")
		}
		raw, err := json.Marshal(command)
		if err != nil {
			return nil, workflowError(err)
		}
		if len(raw) > 128*1024 {
			return nil, huma.Error422UnprocessableEntity("workflow operation too large")
		}
		clean, findings := deps.Scanner.SanitizeForIngestion(string(raw))
		if len(findings) > 0 || clean != string(raw) {
			return nil, huma.Error422UnprocessableEntity("remove sensitive data from the workflow operation")
		}
		current, err := deps.Repo.ReadWorkflow(ctx, in.ID)
		if err != nil {
			return nil, workflowError(err)
		}
		if current.Revision > command.Expected {
			// A past revision cannot create a new operation. The store can only
			// replay the same actor's matching receipt or report a conflict.
			receipt, err := deps.Repo.WriteWorkflow(ctx, in.ID, actor.ID, command, false)
			if err != nil {
				return nil, workflowError(err)
			}
			return &WorkflowReceiptOutput{Body: receipt}, nil
		}
		if command.Action == "request" && command.Decision != nil {
			person, err := deps.Repo.GetActorByID(ctx, command.Decision.Reviewer)
			if err != nil {
				return nil, workflowError(err)
			}
			if !person.Active || person.Role != contracts.RoleAdmin {
				return nil, workflowError(store.ErrWorkflowAuthority)
			}
		}
		if command.Action == "assign" {
			person, err := deps.Repo.GetActorByID(ctx, command.Assignee)
			if err != nil {
				return nil, workflowError(err)
			}
			if !person.Active || person.Role == contracts.RoleViewer {
				return nil, huma.Error422UnprocessableEntity("assignee cannot submit work")
			}
		}
		if command.Spec != nil {
			for _, source := range command.Spec.Sources {
				material, err := deps.Repo.GetMaterial(ctx, source.MaterialID)
				if err != nil {
					return nil, workflowError(err)
				}
				if material.Exposure != contracts.ExposureActive || (material.Zone != contracts.ZoneTeam && material.Zone != contracts.ZoneConfirmed) {
					return nil, huma.Error404NotFound("source unavailable")
				}
				if material.BlobSHA256 != source.Version {
					return nil, huma.Error409Conflict("source SHA changed")
				}
			}
		}
		receipt, err := deps.Repo.WriteWorkflow(ctx, in.ID, actor.ID, command, false)
		if err != nil {
			return nil, workflowError(err)
		}
		return &WorkflowReceiptOutput{Body: receipt}, nil
	})
}

func workflowError(err error) error {
	switch {
	case errors.Is(err, store.ErrWorkflowAuthority):
		return huma.Error403Forbidden("verified human decision or assigned actor required")
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound("workflow resource not found")
	case errors.Is(err, store.ErrConflict):
		return huma.Error409Conflict("workflow version or operation key conflict")
	case errors.Is(err, store.ErrWorkflowInput):
		return huma.Error422UnprocessableEntity("incomplete or invalid workflow operation")
	default:
		return huma.Error500InternalServerError("workflow operation failed")
	}
}
