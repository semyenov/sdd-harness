package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type pinsInput struct {
	Task string `path:"task" format:"uuid"`
}
type pinsOutput struct{ Body []store.PinnedMaterial }
type pinUpdate struct {
	Task string `path:"task" format:"uuid"`
	ID   string `path:"id"`
	Body struct {
		Expected string `json:"expected" pattern:"^([0-9a-f]{64})?$"`
		Next     string `json:"next" pattern:"^([0-9a-f]{64})?$"`
	}
}

func registerPinRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{OperationID: "list-task-pins", Method: "GET", Path: "/api/v1/tasks/{task}/pins"}, func(ctx context.Context, in *pinsInput) (*pinsOutput, error) {
		pins, err := deps.Repo.TaskPins(ctx, in.Task)
		if err != nil {
			return nil, huma.Error500InternalServerError("cannot read task pins")
		}
		return &pinsOutput{Body: pins}, nil
	})
	huma.Register(api, huma.Operation{OperationID: "set-task-pin", Method: "PUT", Path: "/api/v1/tasks/{task}/pins/{id}"}, func(ctx context.Context, in *pinUpdate) (*struct{}, error) {
		err := deps.Repo.SetTaskPin(ctx, in.Task, in.ID, in.Body.Expected, in.Body.Next)
		if errors.Is(err, store.ErrConflict) {
			return nil, huma.Error409Conflict("material or pin revision changed")
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task or material unavailable")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("cannot set task pin")
		}
		action := "pinned"
		if in.Body.Next == "" {
			action = "unpinned"
		}
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventTaskPinsUpdated,
			EntityID: in.Task,
			Summary:  fmt.Sprintf("Material %s %s on task %s", in.ID, action, in.Task),
			Payload: map[string]any{
				"task_id":     in.Task,
				"material_id": in.ID,
				"action":      action,
				"next_sha256": in.Body.Next,
			},
		})
		return nil, nil
	})
}
