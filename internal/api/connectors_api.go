package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
)

// TriggerConnectorIngestInput is the Huma v2 request for POST /api/v1/connectors/{kind}/ingest.
type TriggerConnectorIngestInput struct {
	Kind string `path:"kind" enum:"owa,achat"`
	Body struct {
		TargetIDs []string   `json:"target_ids,omitempty"`
		Since     *time.Time `json:"since,omitempty"`
		MaxItems  int        `json:"max_items,omitempty" minimum:"0" maximum:"100"`
		TaskID    string     `json:"task_id,omitempty" maxLength:"128"`
	}
}

// TriggerConnectorIngestOutput is the 202 Accepted response for trigger ingestion.
type TriggerConnectorIngestOutput struct {
	Status int
	Body   struct {
		Status  string                           `json:"status"`
		JobID   string                           `json:"job_id"`
		Trigger contracts.ConnectorIngestTrigger `json:"trigger"`
	}
}

// ConnectorStatusOutput is the safe status response for GET /api/v1/connectors/status.
type ConnectorStatusOutput struct {
	Body struct {
		Connectors []contracts.ConnectorStatus `json:"connectors"`
	}
}

func registerConnectorRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID:   "trigger-connector-ingest",
		Method:        http.MethodPost,
		Path:          "/api/v1/connectors/{kind}/ingest",
		DefaultStatus: http.StatusAccepted,
		Summary:       "Trigger read-only OWA or A-Chat context ingestion into /proposals",
	}, func(ctx context.Context, in *TriggerConnectorIngestInput) (*TriggerConnectorIngestOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required")
		}

		kind := contracts.ConnectorKind(strings.ToLower(strings.TrimSpace(in.Kind)))
		if kind != contracts.ConnectorKindOWA && kind != contracts.ConnectorKindAChat {
			return nil, huma.Error400BadRequest("unsupported connector kind")
		}
		if len(in.Body.TargetIDs) == 0 && in.Body.Since == nil {
			return nil, huma.Error400BadRequest("target_ids or since is required")
		}

		maxItems := in.Body.MaxItems
		if maxItems <= 0 {
			if kind == contracts.ConnectorKindOWA {
				maxItems = 20
			} else {
				maxItems = 50
			}
		}

		trigger := contracts.ConnectorIngestTrigger{
			Kind:      kind,
			TargetIDs: in.Body.TargetIDs,
			Since:     in.Body.Since,
			MaxItems:  maxItems,
			TaskID:    strings.TrimSpace(in.Body.TaskID),
			ActorID:   actor.ID,
		}

		jobID := "sync"
		if deps.ConnectorIngestEnqueuer != nil {
			id, err := deps.ConnectorIngestEnqueuer(ctx, trigger)
			if err != nil {
				return nil, huma.Error500InternalServerError("enqueue connector ingest failed")
			}
			if strings.TrimSpace(id) != "" {
				jobID = id
			}
		} else if deps.ConnectorRuntime != nil {
			if _, err := jobs.RunConnectorTriggerIngest(ctx, deps.Repo, deps.Scanner, deps.ConnectorRuntime, trigger); err != nil {
				return nil, huma.Error500InternalServerError("connector ingest failed")
			}
		} else {
			return nil, huma.Error503ServiceUnavailable("connector runtime not configured")
		}

		out := &TriggerConnectorIngestOutput{Status: http.StatusAccepted}
		out.Body.Status = "accepted"
		out.Body.JobID = jobID
		out.Body.Trigger = trigger
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-connectors-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/connectors/status",
		Summary:     "Get safe operational status of OWA and A-Chat connectors",
	}, func(_ context.Context, _ *struct{}) (*ConnectorStatusOutput, error) {
		out := &ConnectorStatusOutput{}
		out.Body.Connectors = []contracts.ConnectorStatus{
			deps.ConnectorRuntime.Status(contracts.ConnectorKindOWA, deps.NotifyDispatcher),
			deps.ConnectorRuntime.Status(contracts.ConnectorKindAChat, deps.NotifyDispatcher),
		}
		return out, nil
	})
}
