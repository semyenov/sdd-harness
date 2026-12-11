package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

type ProposalDecisionPageInput struct {
	ID string `path:"id"`
}

type SpecDecisionPageInput struct {
	Slug string `path:"slug"`
}

func registerDecisionActionRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "open-proposal-decision-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/decision-page",
		Summary:     "Открыть или переиспользовать Go SSR Decision Page (/pages/{id}) для согласования предложения",
	}, func(ctx context.Context, in *ProposalDecisionPageInput) (*ActionPageOutput, error) {
		page, status, msg := openProposalDecisionPage(ctx, deps, actorFromCtx(ctx), in.ID)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActionPageOutput{}
		out.Body.Page = page
		out.Body.PagePath = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, page)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "open-spec-decision-page",
		Method:      http.MethodPost,
		Path:        "/api/v1/specs/{slug}/decision-page",
		Summary:     "Открыть или переиспользовать Go SSR Decision Page (/pages/{id}) для утверждения спецификации",
	}, func(ctx context.Context, in *SpecDecisionPageInput) (*ActionPageOutput, error) {
		page, status, msg := openSpecDecisionPage(ctx, deps, actorFromCtx(ctx), in.Slug)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		out := &ActionPageOutput{}
		out.Body.Page = page
		out.Body.PagePath = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, page)
		return out, nil
	})
}
