package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type SearchInput struct {
	Q              string  `query:"q" required:"true"`
	RepoName       string  `query:"repo_name"`
	Repo           string  `query:"repo"`
	Zone           string  `query:"zone"`
	Source         string  `query:"source"`
	Mode           string  `query:"mode" default:"hybrid"`
	TargetURI      string  `query:"target_uri"`
	ScoreThreshold float64 `query:"score_threshold"`
	Limit          int     `query:"limit" default:"20"`
}

type SearchOutput struct {
	Body struct {
		Hits []store.SearchHit `json:"hits"`
	}
}

type MaterialReadInput struct {
	ID  string `path:"id"`
	SHA string `query:"sha256" required:"true" minLength:"64" maxLength:"64"`
}
type MaterialReadOutput struct {
	Body struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}
}

func registerSearchRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{OperationID: "read-search-material", Method: http.MethodGet, Path: "/api/v1/materials/{id}", Summary: "Read the selected active material revision"}, func(ctx context.Context, in *MaterialReadInput) (*MaterialReadOutput, error) {
		m, err := deps.Repo.GetMaterial(ctx, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("material unavailable")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("material read failed")
		}
		if m.Exposure != contracts.ExposureActive || (m.Zone != contracts.ZoneTeam && m.Zone != contracts.ZoneConfirmed) {
			return nil, huma.Error404NotFound("material unavailable")
		}
		if m.BlobSHA256 != in.SHA {
			return nil, huma.Error409Conflict("material revision changed")
		}
		out := &MaterialReadOutput{}
		out.Body.Title = m.Title
		out.Body.Text = m.BodyText
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search-context",
		Method:      http.MethodGet,
		Path:        "/api/v1/search",
		Summary:     "Search active confirmed and team materials",
	}, func(ctx context.Context, in *SearchInput) (*SearchOutput, error) {
		repoName := strings.TrimSpace(in.RepoName)
		if repoName == "" {
			repoName = strings.TrimSpace(in.Repo)
		}
		hits, _, err := contextpack.HybridSearch(ctx, deps.Repo, deps.OV, contextpack.SearchOptions{
			Query:          in.Q,
			RepoName:       repoName,
			Zone:           contracts.ContextZone(in.Zone),
			SourceKind:     in.Source,
			Mode:           in.Mode,
			TargetURI:      in.TargetURI,
			ScoreThreshold: in.ScoreThreshold,
			Limit:          in.Limit,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("search failed", err)
		}
		out := &SearchOutput{}
		out.Body.Hits = hits
		return out, nil
	})
}

type ContextPackInput struct {
	Body contextpack.Request
}

type ContextPackOutput struct {
	Body contextpack.Response
}

func registerContextPackRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "assemble-context-pack",
		Method:      http.MethodPost,
		Path:        "/api/v1/context/pack",
		Summary:     "Assemble a deduplicated, budgeted task context pack (pinned + team decisions + FTS + OpenViking semantic)",
	}, func(ctx context.Context, in *ContextPackInput) (*ContextPackOutput, error) {
		pack, err := contextpack.Assemble(ctx, deps.Repo, deps.OV, in.Body)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("task not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("assemble context pack failed", err)
		}
		return &ContextPackOutput{Body: *pack}, nil
	})
}
