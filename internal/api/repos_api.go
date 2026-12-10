package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type RepoDependencyInput struct {
	ProviderRepoID string `json:"provider_repo_id" minLength:"1" maxLength:"180"`
	ContractSlug   string `json:"contract_slug" minLength:"1" maxLength:"128"`
	PinnedSHA256   string `json:"pinned_sha256,omitempty" maxLength:"64"`
}

type RegisterRepoInput struct {
	Body struct {
		RepoID             string                `json:"repo_id" minLength:"1" maxLength:"180"`
		DisplayName        string                `json:"display_name,omitempty" maxLength:"160"`
		DefaultBranch      string                `json:"default_branch,omitempty" maxLength:"64"`
		Kind               string                `json:"kind,omitempty" maxLength:"32"`
		Stack              string                `json:"stack,omitempty" maxLength:"32"`
		RemoteURLs         []string              `json:"remote_urls,omitempty"`
		ArchitectureJSON   json.RawMessage       `json:"architecture_json,omitempty"`
		ArchitectureSHA256 string                `json:"architecture_sha256,omitempty" maxLength:"64"`
		Dependencies       []RepoDependencyInput `json:"dependencies,omitempty"`
	}
}

type RegisterRepoOutput struct {
	Body struct {
		Repository   store.RepositoryRecord `json:"repository"`
		Dependencies []store.RepoDependency `json:"dependencies"`
		DriftedCount int                    `json:"drifted_count"`
	}
}

type RepoSummary struct {
	Repository      store.RepositoryRecord `json:"repository"`
	DependencyCount int                    `json:"dependency_count"`
	DriftedCount    int                    `json:"drifted_count"`
}

type ListReposOutput struct {
	Body struct {
		Repositories []RepoSummary `json:"repositories"`
	}
}

type ArchitectureGraphOutput struct {
	Body struct {
		Nodes        []store.RepositoryRecord `json:"nodes"`
		Edges        []store.RepoDependency   `json:"edges"`
		DriftedCount int                      `json:"drifted_count"`
		Mermaid      string                   `json:"mermaid"`
	}
}

func registerRepoRoutes(_ chi.Router, api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "register-repository",
		Method:      http.MethodPost,
		Path:        "/api/v1/repos/register",
		Summary:     "Register or update repository C4 manifest and contract dependencies",
	}, func(ctx context.Context, in *RegisterRepoInput) (*RegisterRepoOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || actor.Role == contracts.RoleViewer {
			return nil, huma.Error403Forbidden("viewer role cannot register repositories")
		}
		if err := scanLeaseTextFields(deps, in.Body.RepoID, in.Body.DisplayName, in.Body.DefaultBranch, in.Body.Kind, in.Body.Stack); err != nil {
			return nil, err
		}
		repoID := strings.ToLower(strings.TrimSpace(in.Body.RepoID))
		if repoID == "" {
			return nil, huma.Error422UnprocessableEntity("repo_id is required")
		}

		stored, err := deps.Repo.UpsertRepository(ctx, store.RepositoryRecord{
			RepoID:             repoID,
			DisplayName:        strings.TrimSpace(in.Body.DisplayName),
			DefaultBranch:      strings.TrimSpace(in.Body.DefaultBranch),
			Kind:               strings.TrimSpace(in.Body.Kind),
			Stack:              strings.TrimSpace(in.Body.Stack),
			RemoteURLs:         in.Body.RemoteURLs,
			ArchitectureJSON:   in.Body.ArchitectureJSON,
			ArchitectureSHA256: strings.TrimSpace(in.Body.ArchitectureSHA256),
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("upsert repository failed", err)
		}

		depRecords := make([]store.RepoDependency, 0, len(in.Body.Dependencies))
		driftedCount := 0
		for _, d := range in.Body.Dependencies {
			provID := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
			slug := strings.TrimSpace(d.ContractSlug)
			pinned := strings.TrimSpace(d.PinnedSHA256)
			if provID == "" || slug == "" {
				continue
			}
			// Гарантируем наличие placeholder-записи поставщика, чтобы порядок регистрации репозиториев не ломал FK.
			if _, gErr := deps.Repo.GetRepository(ctx, provID); errors.Is(gErr, store.ErrNotFound) {
				if _, uErr := deps.Repo.UpsertRepository(ctx, store.RepositoryRecord{
					RepoID: provID,
				}); uErr != nil {
					return nil, huma.Error500InternalServerError("ensure provider repository failed", uErr)
				}
			}
			drifted := false
			if pinned != "" {
				if sp, sErr := deps.Repo.GetSpecByRepoSlug(ctx, provID, slug); sErr == nil && sp != nil {
					if sp.ApprovedSHA256 != "" && sp.ApprovedSHA256 != pinned {
						drifted = true
						driftedCount++
					}
				}
			}
			depRecords = append(depRecords, store.RepoDependency{
				ConsumerRepoID: stored.RepoID,
				ProviderRepoID: provID,
				ContractSlug:   slug,
				PinnedSHA256:   pinned,
				Drifted:        drifted,
			})
		}

		if err := deps.Repo.ReplaceRepoDependencies(ctx, stored.RepoID, depRecords); err != nil {
			return nil, huma.Error500InternalServerError("replace repo dependencies failed", err)
		}
		savedDeps, err := deps.Repo.ListRepoDependencies(ctx, stored.RepoID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list repo dependencies failed", err)
		}

		_, _ = deps.Repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventContextUpdated,
			EntityID: stored.RepoID,
			Summary:  fmt.Sprintf("Repository %q registered by %s", stored.RepoID, actor.ID),
			Payload: map[string]any{
				"repo_id":          stored.RepoID,
				"kind":             stored.Kind,
				"stack":            stored.Stack,
				"dependency_count": len(savedDeps),
				"drifted_count":    driftedCount,
			},
		})

		out := &RegisterRepoOutput{}
		out.Body.Repository = *stored
		out.Body.Dependencies = savedDeps
		out.Body.DriftedCount = driftedCount
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-repositories",
		Method:      http.MethodGet,
		Path:        "/api/v1/repos",
		Summary:     "List registered repositories with dependency and contract drift counts",
	}, func(ctx context.Context, _ *struct{}) (*ListReposOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		repos, err := deps.Repo.ListRepositories(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list repositories failed", err)
		}
		summaries := make([]RepoSummary, 0, len(repos))
		for _, r := range repos {
			depList, _ := deps.Repo.ListRepoDependencies(ctx, r.RepoID)
			drifted := 0
			for _, d := range depList {
				if d.Drifted {
					drifted++
				}
			}
			summaries = append(summaries, RepoSummary{
				Repository:      r,
				DependencyCount: len(depList),
				DriftedCount:    drifted,
			})
		}
		out := &ListReposOutput{}
		out.Body.Repositories = summaries
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-architecture-graph",
		Method:      http.MethodGet,
		Path:        "/api/v1/architecture/graph",
		Summary:     "Return unified C1/C2 repository dependency graph and Mermaid diagram",
	}, func(ctx context.Context, _ *struct{}) (*ArchitectureGraphOutput, error) {
		if actorFromCtx(ctx) == nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		repos, err := deps.Repo.ListRepositories(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("list repositories failed", err)
		}
		var edges []store.RepoDependency
		driftedCount := 0
		for _, r := range repos {
			depList, err := deps.Repo.ListRepoDependencies(ctx, r.RepoID)
			if err != nil {
				return nil, huma.Error500InternalServerError("list repo dependencies failed", err)
			}
			for _, d := range depList {
				if d.Drifted {
					driftedCount++
				}
				edges = append(edges, d)
			}
		}
		sort.Slice(edges, func(i, j int) bool {
			if edges[i].ConsumerRepoID != edges[j].ConsumerRepoID {
				return edges[i].ConsumerRepoID < edges[j].ConsumerRepoID
			}
			if edges[i].ProviderRepoID != edges[j].ProviderRepoID {
				return edges[i].ProviderRepoID < edges[j].ProviderRepoID
			}
			return edges[i].ContractSlug < edges[j].ContractSlug
		})
		out := &ArchitectureGraphOutput{}
		out.Body.Nodes = repos
		out.Body.Edges = edges
		out.Body.DriftedCount = driftedCount
		out.Body.Mermaid = buildArchitectureMermaid(repos, edges)
		return out, nil
	})
}

func buildArchitectureMermaid(repos []store.RepositoryRecord, edges []store.RepoDependency) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	nodeID := func(repoID string) string {
		var sb strings.Builder
		for _, r := range repoID {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				sb.WriteRune(r)
			} else {
				sb.WriteRune('_')
			}
		}
		if sb.Len() == 0 {
			return "repo"
		}
		return "r_" + sb.String()
	}
	for _, r := range repos {
		label := r.RepoID
		if r.Stack != "" {
			label = fmt.Sprintf("%s (%s)", r.RepoID, r.Stack)
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", nodeID(r.RepoID), strings.ReplaceAll(label, `"`, `'`))
	}
	for _, e := range edges {
		slug := strings.ReplaceAll(e.ContractSlug, `"`, `'`)
		if e.Drifted {
			fmt.Fprintf(&b, "  %s -. \"DRIFT: %s\" .-> %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		} else {
			fmt.Fprintf(&b, "  %s -->|\"%s\"| %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		}
	}
	return b.String()
}
