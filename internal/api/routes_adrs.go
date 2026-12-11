package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type listADRsInput struct {
	ProjectID string `query:"project_id" doc:"Project identifier (required for project-scoped isolation)"`
	Scope     string `query:"scope" doc:"Filter by ADR scope: service or platform"`
	RepoName  string `query:"repo_name" doc:"Filter by repository name"`
	Status    string `query:"status" doc:"Filter by ADR status"`
	TicketKey string `query:"ticket_key" doc:"Filter by task/ticket key"`
	C4Ref     string `query:"c4_ref" doc:"Filter by affected C4 element ref"`
	Q         string `query:"q" doc:"Full-text substring filter"`
	Limit     int    `query:"limit" doc:"Maximum number of results"`
}

type listADRsOutput struct {
	Body struct {
		Items []contracts.ADR `json:"items"`
	}
}

type getADRInput struct {
	ID string `path:"id"`
}

type adrOutput struct {
	Body contracts.ADR
}

type createADRInput struct {
	Body contracts.ADRUpsertInput
}

type createADRLinkInput struct {
	ID   string `path:"id"`
	Body struct {
		ToADRID string                `json:"to_adr_id"`
		Kind    contracts.ADRLinkKind `json:"kind"`
	}
}

type adrLinkOutput struct {
	Body contracts.ADRLink
}

type deleteADRLinkInput struct {
	ID      string `path:"id"`
	ToADRID string `query:"to_adr_id"`
	Kind    string `query:"kind"`
}

type deleteADRLinkOutput struct {
	Body struct {
		Deleted bool `json:"deleted"`
	}
}

func registerADRRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-adrs",
		Method:      http.MethodGet,
		Path:        "/api/v1/adrs",
		Summary:     "List Architecture Decision Records",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *listADRsInput) (*listADRsOutput, error) {
		filter := contracts.ADRFilter{
			ProjectID: strings.TrimSpace(input.ProjectID),
			Scope:     contracts.ADRScope(strings.TrimSpace(input.Scope)),
			RepoName:  strings.TrimSpace(input.RepoName),
			Status:    contracts.ADRStatus(strings.TrimSpace(input.Status)),
			TicketKey: strings.TrimSpace(input.TicketKey),
			C4Ref:     strings.TrimSpace(input.C4Ref),
			Query:     strings.TrimSpace(input.Q),
			Limit:     input.Limit,
		}
		if filter.Scope != "" && !contracts.ValidADRScope(filter.Scope) {
			return nil, huma.Error400BadRequest("invalid scope")
		}
		if filter.Status != "" && !contracts.ValidADRStatus(filter.Status) {
			return nil, huma.Error400BadRequest("invalid status")
		}
		items, err := deps.Repo.ListADRs(ctx, filter)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to list ADRs", err)
		}
		for i := range items {
			items[i].WebURL = resolveADRCanonicalURLWithFallback(ctx, deps.Repo, &items[i])
		}
		out := &listADRsOutput{}
		out.Body.Items = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-or-upsert-adr",
		Method:      http.MethodPost,
		Path:        "/api/v1/adrs",
		Summary:     "Create or idempotently upsert an ADR",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *createADRInput) (*adrOutput, error) {
		if err := input.Body.Validate(); err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		rec, _, err := deps.Repo.UpsertADR(ctx, input.Body)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to upsert ADR", err)
		}
		rec.WebURL = resolveADRCanonicalURLWithFallback(ctx, deps.Repo, rec)
		return &adrOutput{Body: *rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-adr",
		Method:      http.MethodGet,
		Path:        "/api/v1/adrs/{id}",
		Summary:     "Get a single ADR with its links",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *getADRInput) (*adrOutput, error) {
		rec, err := deps.Repo.GetADR(ctx, strings.TrimSpace(input.ID))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("ADR not found")
			}
			return nil, huma.Error500InternalServerError("failed to get ADR", err)
		}
		rec.WebURL = resolveADRCanonicalURLWithFallback(ctx, deps.Repo, rec)
		return &adrOutput{Body: *rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-adr",
		Method:      http.MethodPost,
		Path:        "/api/v1/adrs/{id}/approve",
		Summary:     "Approve the current SHA-256 of an ADR",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *getADRInput) (*adrOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role != contracts.RoleAdmin {
			return nil, huma.Error403Forbidden("admin role required to approve ADRs")
		}
		rec, err := deps.Repo.ApproveADR(ctx, strings.TrimSpace(input.ID))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("ADR not found")
			}
			return nil, huma.Error500InternalServerError("failed to approve ADR", err)
		}
		rec.WebURL = resolveADRCanonicalURLWithFallback(ctx, deps.Repo, rec)
		return &adrOutput{Body: *rec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-adr-link",
		Method:      http.MethodPost,
		Path:        "/api/v1/adrs/{id}/links",
		Summary:     "Create a directed link between two ADRs",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *createADRLinkInput) (*adrLinkOutput, error) {
		if !contracts.ValidADRLinkKind(input.Body.Kind) {
			return nil, huma.Error400BadRequest("invalid link kind")
		}
		link, err := deps.Repo.CreateADRLink(ctx, strings.TrimSpace(input.ID), strings.TrimSpace(input.Body.ToADRID), input.Body.Kind)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, huma.Error404NotFound("ADR not found")
			}
			return nil, huma.Error400BadRequest(err.Error())
		}
		return &adrLinkOutput{Body: *link}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-adr-link",
		Method:      http.MethodDelete,
		Path:        "/api/v1/adrs/{id}/links",
		Summary:     "Delete a directed link between two ADRs",
		Tags:        []string{"adrs"},
	}, func(ctx context.Context, input *deleteADRLinkInput) (*deleteADRLinkOutput, error) {
		kind := contracts.ADRLinkKind(strings.TrimSpace(input.Kind))
		if !contracts.ValidADRLinkKind(kind) {
			return nil, huma.Error400BadRequest("invalid link kind")
		}
		deleted, err := deps.Repo.DeleteADRLink(ctx, strings.TrimSpace(input.ID), strings.TrimSpace(input.ToADRID), kind)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to delete ADR link", err)
		}
		out := &deleteADRLinkOutput{}
		out.Body.Deleted = deleted
		return out, nil
	})

	registerTaskContinuityRoutes(api, deps)
}
