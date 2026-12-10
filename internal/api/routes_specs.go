package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type ListSpecsOutput struct {
	Body struct {
		Specs []store.SpecRecord `json:"specs"`
	}
}

type GetSpecInput struct {
	Slug string `path:"slug"`
}

type SpecOutput struct {
	Body store.SpecRecord
}

type ApproveSpecInput struct {
	Slug string `path:"slug"`
	Body struct {
		ExpectedSHA256   string `json:"expected_sha256" minLength:"8"`
		ExpectedRevision int64  `json:"expected_revision" minimum:"1"`
	}
}

func registerSpecRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "list-specs",
		Method:      http.MethodGet,
		Path:        "/api/v1/specs",
		Summary:     "List registered OpenSpec specifications",
	}, func(ctx context.Context, _ *struct{}) (*ListSpecsOutput, error) {
		specs, err := deps.Repo.ListSpecs(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list specs failed", err)
		}
		out := &ListSpecsOutput{}
		out.Body.Specs = specs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-spec",
		Method:      http.MethodGet,
		Path:        "/api/v1/specs/{slug}",
		Summary:     "Get a specification and its current Markdown body",
	}, func(ctx context.Context, in *GetSpecInput) (*SpecOutput, error) {
		sp, err := deps.Repo.GetSpecBySlug(ctx, in.Slug)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("spec not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("get spec failed", err)
		}
		return &SpecOutput{Body: *sp}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "approve-spec",
		Method:      http.MethodPost,
		Path:        "/api/v1/specs/{slug}/approve",
		Summary:     "Approve a specification at an exact SHA-256 and revision (admin only)",
	}, func(ctx context.Context, in *ApproveSpecInput) (*SpecOutput, error) {
		if err := requireHumanExecutor(ctx); err != nil {
			return nil, err
		}
		sp, status, msg := approveSpecCore(ctx, deps, actorFromCtx(ctx), in.Slug, in.Body.ExpectedSHA256, in.Body.ExpectedRevision)
		if status != http.StatusOK {
			return nil, huma.NewError(status, msg)
		}
		return &SpecOutput{Body: *sp}, nil
	})
}
