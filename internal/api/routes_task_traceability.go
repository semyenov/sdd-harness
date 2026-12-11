package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type TaskSpecLinksOutput struct {
	Body service.TaskSpecLinksView
}

type UpsertTaskSpecLinkRequestInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		SpecID          string   `json:"spec_id,omitempty"`
		SpecSlug        string   `json:"spec_slug,omitempty"`
		RepoName        string   `json:"repo_name,omitempty"`
		SpecRevision    int      `json:"spec_revision,omitempty"`
		SpecSHA256      string   `json:"spec_sha256,omitempty"`
		RequirementRefs []string `json:"requirement_refs,omitempty"`
		ScenarioIDs     []string `json:"scenario_ids,omitempty"`
		LinkRole        string   `json:"link_role,omitempty"`
	}
}

type TaskSpecLinkOutput struct {
	Body store.TaskSpecLink
}

type DeleteTaskSpecLinkInput struct {
	ID     string `path:"id" format:"uuid"`
	SpecID string `path:"spec_id"`
}

type DeleteTaskSpecLinkOutput struct {
	Body struct {
		Deleted bool `json:"deleted"`
	}
}

type RecordScenarioEvidenceRequestInput struct {
	ID   string `path:"id" format:"uuid"`
	Body struct {
		SpecID         string `json:"spec_id,omitempty"`
		ScenarioID     string `json:"scenario_id" minLength:"1"`
		RequirementRef string `json:"requirement_ref,omitempty"`
		Status         string `json:"status" minLength:"1"`
		EvidenceHash   string `json:"evidence_hash" minLength:"1"`
		SpecRevision   int    `json:"spec_revision,omitempty"`
		SpecSHA256     string `json:"spec_sha256,omitempty"`
		CommitSHA      string `json:"commit_sha,omitempty"`
		AdmissionID    string `json:"admission_id,omitempty"`
		Note           string `json:"note,omitempty"`
	}
}

type ScenarioEvidenceOutput struct {
	Body store.ScenarioEvidenceRecord
}

type TaskTraceabilityOutput struct {
	Body service.TaskTraceability
}

type GetSpecTraceabilityInput struct {
	Slug string `path:"slug"`
	Repo string `query:"repo"`
}

type SpecTraceabilityOutput struct {
	Body service.SpecTraceability
}

func newTaskTraceabilityService(deps Dependencies) *service.TaskTraceabilityService {
	return service.NewTaskTraceabilityService(deps.Repo, deps.Repo, deps.Scanner)
}

func mapTraceabilityError(err error) error {
	switch {
	case errors.Is(err, service.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, store.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, service.ErrAmbiguousSpec), errors.Is(err, store.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, service.ErrSecretDetected), errors.Is(err, service.ErrInvalidInput):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, service.ErrScannerUnavailable):
		return huma.Error503ServiceUnavailable(err.Error())
	default:
		return huma.Error500InternalServerError("task traceability operation failed", err)
	}
}

func registerTaskTraceabilityRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-task-spec-links",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}/spec-links",
		Summary:     "List verified specification revision links for a task (or legacy gap with title suggestions)",
	}, func(ctx context.Context, in *GetTaskInput) (*TaskSpecLinksOutput, error) {
		view, err := newTaskTraceabilityService(deps).ListTaskSpecLinks(ctx, in.ID)
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		return &TaskSpecLinksOutput{Body: *view}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsert-task-spec-link",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{id}/spec-links",
		Summary:     "Bind or update a task-to-specification revision link (including manual linking of legacy tasks)",
	}, func(ctx context.Context, in *UpsertTaskSpecLinkRequestInput) (*TaskSpecLinkOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		agentKind, sessionID := auditAgentAndSession(ctx)
		link, err := newTaskTraceabilityService(deps).UpsertTaskSpecLink(ctx, *actor, service.UpsertTaskSpecLinkInput{
			TaskID:          in.ID,
			SpecID:          strings.TrimSpace(in.Body.SpecID),
			SpecSlug:        strings.TrimSpace(in.Body.SpecSlug),
			RepoName:        strings.TrimSpace(in.Body.RepoName),
			SpecRevision:    in.Body.SpecRevision,
			SpecSHA256:      strings.TrimSpace(in.Body.SpecSHA256),
			RequirementRefs: in.Body.RequirementRefs,
			ScenarioIDs:     in.Body.ScenarioIDs,
			LinkRole:        strings.TrimSpace(in.Body.LinkRole),
			AgentKind:       agentKind,
			SessionID:       sessionID,
		})
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		return &TaskSpecLinkOutput{Body: *link}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-task-spec-link",
		Method:      http.MethodDelete,
		Path:        "/api/v1/tasks/{id}/spec-links/{spec_id}",
		Summary:     "Remove a task-to-specification link",
	}, func(ctx context.Context, in *DeleteTaskSpecLinkInput) (*DeleteTaskSpecLinkOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		deleted, err := newTaskTraceabilityService(deps).DeleteTaskSpecLink(ctx, *actor, in.ID, in.SpecID)
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		out := &DeleteTaskSpecLinkOutput{}
		out.Body.Deleted = deleted
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "record-task-scenario-evidence",
		Method:      http.MethodPost,
		Path:        "/api/v1/tasks/{id}/scenario-evidence",
		Summary:     "Record revision-pinned verification evidence for an OpenSpec scenario",
	}, func(ctx context.Context, in *RecordScenarioEvidenceRequestInput) (*ScenarioEvidenceOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		agentKind, sessionID := auditAgentAndSession(ctx)
		rec, err := newTaskTraceabilityService(deps).RecordScenarioEvidence(ctx, *actor, service.RecordScenarioEvidenceInput{
			TaskID:         in.ID,
			SpecID:         strings.TrimSpace(in.Body.SpecID),
			ScenarioID:     strings.TrimSpace(in.Body.ScenarioID),
			RequirementRef: strings.TrimSpace(in.Body.RequirementRef),
			Status:         strings.TrimSpace(in.Body.Status),
			EvidenceHash:   strings.TrimSpace(in.Body.EvidenceHash),
			SpecRevision:   in.Body.SpecRevision,
			SpecSHA256:     strings.TrimSpace(in.Body.SpecSHA256),
			CommitSHA:      strings.TrimSpace(in.Body.CommitSHA),
			AdmissionID:    strings.TrimSpace(in.Body.AdmissionID),
			Note:           strings.TrimSpace(in.Body.Note),
			AgentKind:      agentKind,
			SessionID:      sessionID,
		})
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		return &ScenarioEvidenceOutput{Body: *rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-task-traceability",
		Method:      http.MethodGet,
		Path:        "/api/v1/tasks/{id}/traceability",
		Summary:     "Get forward task traceability graph (linked spec revisions, scenarios, historical checks, commits, and legacy gaps)",
	}, func(ctx context.Context, in *GetTaskInput) (*TaskTraceabilityOutput, error) {
		tr, err := newTaskTraceabilityService(deps).GetTaskTraceability(ctx, in.ID)
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		return &TaskTraceabilityOutput{Body: *tr}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-spec-traceability",
		Method:      http.MethodGet,
		Path:        "/api/v1/specs/{slug}/traceability",
		Summary:     "Get reverse specification traceability graph (linked tasks, current-revision scenario status, historical checks, and commits)",
	}, func(ctx context.Context, in *GetSpecTraceabilityInput) (*SpecTraceabilityOutput, error) {
		tr, err := newTaskTraceabilityService(deps).GetSpecTraceability(ctx, in.Repo, in.Slug)
		if err != nil {
			return nil, mapTraceabilityError(err)
		}
		return &SpecTraceabilityOutput{Body: *tr}, nil
	})
}
