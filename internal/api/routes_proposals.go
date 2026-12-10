package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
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
		a := actorFromCtx(ctx)
		if deps.Scanner == nil {
			return nil, huma.Error503ServiceUnavailable("secret scanner unavailable")
		}
		title, findTitle := deps.Scanner.SanitizeForIngestion(in.Body.Title)
		if len(findTitle) > 0 {
			return nil, huma.Error422UnprocessableEntity("secret detected in proposal title")
		}
		sanitized, findings := deps.Scanner.SanitizeForIngestion(in.Body.Body)
		if len(findings) > 0 {
			return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("secret detected (%s); proposal rejected", findings[0].RuleID))
		}
		kind := in.Body.Kind
		if kind == "" {
			kind = contracts.ProposalNote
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
		pr, err := deps.Repo.CreateProposalForRepo(store.WithProposalExecutor(ctx, exec.Kind, propAgent, exec.SessionID), repoName, in.Body.SpecID, a.ID, kind, title, sanitized, in.Body.TaskUUID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("referenced task or spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("create proposal failed", err)
		}
		auditAgent, auditSession := auditAgentAndSession(ctx)
		_ = deps.Repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    a.ID,
			AgentKind:  auditAgent,
			SessionID:  auditSession,
			Phase:      contracts.PhaseSpec,
			HookEvent:  "proposal.created",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     "proposal_id=" + pr.ID,
		}})
		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalCreated,
			EntityID: pr.ID,
			SpecID:   pr.SpecID,
			Summary:  fmt.Sprintf("Proposal %q submitted by %s", pr.Title, a.Name),
			Payload:  map[string]any{"proposal_id": pr.ID, "sha256": pr.BlobSHA256},
		})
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
		return &ProposalOutput{Body: *rejected}, nil
	})
}
