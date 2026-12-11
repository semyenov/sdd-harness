package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/service"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type CreateProposalInput struct {
	Body struct {
		TaskUUID string                 `json:"task_uuid,omitempty" format:"uuid"`
		SpecID   string                 `json:"spec_id,omitempty"`
		RepoID   string                 `json:"repo_id,omitempty"`
		Kind     contracts.ProposalKind `json:"kind" default:"note"`
		Title    string                 `json:"title" minLength:"1"`
		Body     string                 `json:"body" minLength:"1"`
	}
}

type ProposalOutput struct {
	Body store.ProposalRecord
}

type ListProposalsInput struct {
	Status string `query:"status"`
	Repo   string `query:"repo"`
}

type ListProposalsOutput struct {
	Body struct {
		Proposals []store.ProposalRecord `json:"proposals"`
	}
}

type ApproveProposalInput struct {
	ID   string `path:"id"`
	Body struct {
		ExpectedSHA256 string `json:"expected_sha256" minLength:"8"`
	}
}

type RejectProposalInput struct {
	ID   string `path:"id"`
	Body struct {
		ExpectedSHA256 string `json:"expected_sha256" minLength:"8"`
		Reason         string `json:"reason,omitempty"`
	}
}

func registerProposalRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "create-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals",
		Summary:     "Submit a pending team decision, note, or spec_delta proposal",
	}, func(ctx context.Context, in *CreateProposalInput) (*ProposalOutput, error) {
		var actor store.Actor
		if a := actorFromCtx(ctx); a != nil {
			actor = *a
		}
		exec := executorFromCtx(ctx)
		propAgent := ""
		if exec.Kind == contracts.ExecutorAgent {
			propAgent = exec.AgentKind
		}
		repoName, err := resolveProposalRepoName(ctx, deps.Repo, in.Body.RepoID, in.Body.SpecID, in.Body.TaskUUID)
		if err != nil {
			return nil, err
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		propCtx := store.WithProposalExecutor(ctx, exec.Kind, propAgent, exec.SessionID)
		svc := service.NewProposalService(deps.Repo, deps.Repo, deps.Repo, deps.Scanner)
		pr, err := svc.CreateProposal(propCtx, service.CreateProposalInput{
			Actor:     actor,
			RepoID:    repoName,
			SpecID:    in.Body.SpecID,
			TaskUUID:  in.Body.TaskUUID,
			Kind:      in.Body.Kind,
			Title:     in.Body.Title,
			Body:      in.Body.Body,
			AgentKind: auditAgent,
			SessionID: auditSession,
		})
		if errors.Is(err, service.ErrScannerUnavailable) {
			return nil, huma.Error503ServiceUnavailable("secret scanner unavailable")
		}
		if errors.Is(err, service.ErrForbidden) {
			return nil, huma.Error403Forbidden(err.Error())
		}
		if errors.Is(err, service.ErrSecretDetected) || errors.Is(err, service.ErrInvalidInput) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("referenced task or spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("create proposal failed", err)
		}
		pr.WebURL = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, pr)
		return &ProposalOutput{Body: *pr}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-proposals",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals",
		Summary:     "List team proposals",
	}, func(ctx context.Context, in *ListProposalsInput) (*ListProposalsOutput, error) {
		items, err := deps.Repo.ListProposalsFiltered(ctx, store.ProposalFilter{
			Status:   contracts.ProposalStatus(strings.TrimSpace(in.Status)),
			RepoName: strings.TrimSpace(in.Repo),
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("list proposals failed", err)
		}
		for i := range items {
			items[i].WebURL = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, &items[i])
		}
		out := &ListProposalsOutput{}
		out.Body.Proposals = items
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-proposal",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals/{id}",
		Summary:     "Get a single team proposal by ID",
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*ProposalOutput, error) {
		pr, err := deps.Repo.GetProposal(ctx, strings.TrimSpace(in.ID))
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("proposal not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get proposal failed", err)
		}
		pr.WebURL = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, pr)
		return &ProposalOutput{Body: *pr}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/approve",
		Summary:     "Approve a pending proposal by exact SHA-256 and publish to viking://resources/team/ (admin only)",
	}, func(ctx context.Context, in *ApproveProposalInput) (*ProposalOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		approved, status, msg := approveProposalCore(ctx, deps, actorFromCtx(ctx), in.ID, in.Body.ExpectedSHA256)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		approved.WebURL = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, approved)
		return &ProposalOutput{Body: *approved}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reject-proposal",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/reject",
		Summary:     "Reject a pending proposal by exact SHA-256 without publishing to OpenViking (admin only)",
	}, func(ctx context.Context, in *RejectProposalInput) (*ProposalOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		rejected, status, msg := rejectProposalCore(ctx, deps, actorFromCtx(ctx), in.ID, in.Body.ExpectedSHA256, in.Body.Reason)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		rejected.WebURL = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, rejected)
		return &ProposalOutput{Body: *rejected}, nil
	})
}
