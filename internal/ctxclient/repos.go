package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// RepoDependencyPayload описывает контрактную зависимость при регистрации репозитория.
type RepoDependencyPayload struct {
	ProviderRepoID string `json:"provider_repo_id"`
	ContractSlug   string `json:"contract_slug"`
	PinnedSHA256   string `json:"pinned_sha256,omitempty"`
}

// RepoSpecPayload описывает спецификацию из openspec/specs/<slug>/spec.md при регистрации репозитория.
type RepoSpecPayload struct {
	Slug     string `json:"slug"`
	Title    string `json:"title,omitempty"`
	Markdown string `json:"markdown"`
}

// RegisterRepoRequest отправляется в POST /api/v1/repos/register.
type RegisterRepoRequest struct {
	RepoID             string                  `json:"repo_id"`
	DisplayName        string                  `json:"display_name,omitempty"`
	DefaultBranch      string                  `json:"default_branch,omitempty"`
	Kind               string                  `json:"kind,omitempty"`
	Stack              string                  `json:"stack,omitempty"`
	RemoteURLs         []string                `json:"remote_urls,omitempty"`
	ArchitectureJSON   json.RawMessage         `json:"architecture_json,omitempty"`
	ArchitectureSHA256 string                  `json:"architecture_sha256,omitempty"`
	Dependencies       []RepoDependencyPayload `json:"dependencies,omitempty"`
	Specs              []RepoSpecPayload       `json:"specs,omitempty"`
}

// RegisterRepoResponse возвращается из POST /api/v1/repos/register.
type RegisterRepoResponse struct {
	Repository   store.RepositoryRecord `json:"repository"`
	Dependencies []store.RepoDependency `json:"dependencies"`
	DriftedCount int                    `json:"drifted_count"`
}

// RepoSummary описывает элемент списка GET /api/v1/repos.
type RepoSummary struct {
	Repository      store.RepositoryRecord `json:"repository"`
	DependencyCount int                    `json:"dependency_count"`
	DriftedCount    int                    `json:"drifted_count"`
}

// ArchitectureGraphResponse возвращается из GET /api/v1/architecture/graph.
type ArchitectureGraphResponse struct {
	Nodes        []store.RepositoryRecord `json:"nodes"`
	Edges        []store.RepoDependency   `json:"edges"`
	DriftedCount int                      `json:"drifted_count"`
	Mermaid      string                   `json:"mermaid"`
}

// SyncRepoManifest загружает openspec/architecture.yaml из repoDir и регистрирует его в ctx-serve.
func SyncRepoManifest(ctx context.Context, cl *Client, repoDir string) (*RegisterRepoResponse, error) {
	if cl == nil {
		return nil, errors.New("control-plane client is nil")
	}
	m, err := openspec.LoadArchitecture(repoDir)
	if err != nil {
		return nil, err
	}
	sha, err := openspec.CanonicalArchitectureSHA256(m)
	if err != nil {
		return nil, err
	}
	archRaw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	allDeps := m.AllDependencies()
	deps := make([]RepoDependencyPayload, 0, len(allDeps))
	for _, d := range allDeps {
		deps = append(deps, RepoDependencyPayload{
			ProviderRepoID: d.ProviderRepoID,
			ContractSlug:   d.ContractSlug,
			PinnedSHA256:   d.PinnedSHA256,
		})
	}
	req := RegisterRepoRequest{
		RepoID:             m.RepoID,
		DisplayName:        m.DisplayName,
		DefaultBranch:      m.DefaultBranch,
		Kind:               m.Kind,
		Stack:              m.Stack,
		RemoteURLs:         m.RemoteURLs,
		ArchitectureJSON:   archRaw,
		ArchitectureSHA256: sha,
		Dependencies:       deps,
		Specs:              collectRepoSpecs(repoDir),
	}
	raw, err := cl.DoJSON(ctx, "POST", "/api/v1/repos/register", req)
	if err != nil {
		return nil, err
	}
	var out RegisterRepoResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func collectRepoSpecs(repoDir string) []RepoSpecPayload {
	specsDir := filepath.Join(repoDir, "openspec", "specs")
	entries, err := os.ReadDir(specsDir)
	if err != nil {
		return nil
	}
	var specs []RepoSpecPayload
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		slug := strings.TrimSpace(e.Name())
		if slug == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(specsDir, e.Name(), "spec.md"))
		if err != nil {
			continue
		}
		md := string(raw)
		if strings.TrimSpace(md) == "" {
			continue
		}
		specs = append(specs, RepoSpecPayload{
			Slug:     slug,
			Title:    extractSpecHeading(md, slug),
			Markdown: md,
		})
	}
	return specs
}

func extractSpecHeading(md, fallback string) string {
	for line := range strings.SplitSeq(md, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "# "); ok {
			if title := strings.TrimSpace(after); title != "" {
				return title
			}
		}
	}
	return fallback
}

// ListRepositories возвращает список зарегистрированных репозиториев из GET /api/v1/repos.
func (c *Client) ListRepositories(ctx context.Context) ([]RepoSummary, error) {
	raw, err := c.DoJSON(ctx, "GET", "/api/v1/repos", nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Repositories []RepoSummary `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	return env.Repositories, nil
}

// GetArchitectureGraph возвращает C1/C2-граф и Mermaid-диаграмму из GET /api/v1/architecture/graph.
func (c *Client) GetArchitectureGraph(ctx context.Context) (*ArchitectureGraphResponse, error) {
	raw, err := c.DoJSON(ctx, "GET", "/api/v1/architecture/graph", nil)
	if err != nil {
		return nil, err
	}
	var out ArchitectureGraphResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
