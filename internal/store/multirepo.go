package store

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

// RepositoryRecord представляет зарегистрированный репозиторий и его снимок C4-архитектуры.
type RepositoryRecord struct {
	RepoID             string          `json:"repo_id"`
	ProjectID          string          `json:"project_id,omitempty"`
	RepoSlug           string          `json:"repo_slug,omitempty"`
	DisplayName        string          `json:"display_name,omitempty"`
	DefaultBranch      string          `json:"default_branch"`
	Kind               string          `json:"kind"`
	Stack              string          `json:"stack"`
	RemoteURLs         []string        `json:"remote_urls,omitempty"`
	ArchitectureJSON   json.RawMessage `json:"architecture_json,omitempty"`
	ArchitectureSHA256 string          `json:"architecture_sha256,omitempty"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// RepoDependency описывает зависимость потребителя от публичного контракта поставщика.
type RepoDependency struct {
	ConsumerRepoID string    `json:"consumer_repo_id"`
	ProviderRepoID string    `json:"provider_repo_id"`
	ContractSlug   string    `json:"contract_slug"`
	PinnedSHA256   string    `json:"pinned_sha256,omitempty"`
	Drifted        bool      `json:"drifted"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TaskRepositoryLink связывает командную задачу с затронутым репозиторием и его ролью.
type TaskRepositoryLink struct {
	TaskID    string    `json:"task_id"`
	RepoID    string    `json:"repo_id"`
	Role      string    `json:"role"` // primary | affected | provider | consumer
	CreatedAt time.Time `json:"created_at"`
}

// RepositoryRegistryStore управляет реестром репозиториев, графом контрактных зависимостей
// и привязкой командных задач к нескольким репозиториям.
type RepositoryRegistryStore interface {
	UpsertRepository(ctx context.Context, rec RepositoryRecord) (*RepositoryRecord, error)
	GetRepository(ctx context.Context, repoID string) (*RepositoryRecord, error)
	GetRepositoryByProjectSlug(ctx context.Context, projectID, repoSlug string) (*RepositoryRecord, error)
	ResolveRepositoryByRemote(ctx context.Context, remoteURL string) (*RepositoryRecord, error)
	ListRepositories(ctx context.Context) ([]RepositoryRecord, error)
	ListRepositoriesByProject(ctx context.Context, projectID string) ([]RepositoryRecord, error)

	ReplaceRepoDependencies(ctx context.Context, consumerRepoID string, deps []RepoDependency) error
	ListRepoDependencies(ctx context.Context, consumerRepoID string) ([]RepoDependency, error)
	ListAllRepoDependencies(ctx context.Context) ([]RepoDependency, error)
	ListRepoDependents(ctx context.Context, providerRepoID string) ([]RepoDependency, error)
	MarkContractDrift(ctx context.Context, providerRepoID, contractSlug, approvedSHA256 string) ([]RepoDependency, error)

	SetTaskRepositories(ctx context.Context, taskID string, links []TaskRepositoryLink) error
	ListTaskRepositories(ctx context.Context, taskID string) ([]TaskRepositoryLink, error)
}

func specKey(repoName, slug string) string {
	return strings.TrimSpace(repoName) + "\x00" + strings.TrimSpace(slug)
}

func maintainerKey(repoName, capability string) string {
	return strings.TrimSpace(repoName) + "\x00" + strings.TrimSpace(capability)
}

func normalizeSpecKind(kind string) string {
	k := strings.TrimSpace(strings.ToLower(kind))
	if k == "contract" {
		return "contract"
	}
	return "internal"
}

func normalizeTaskRepoRole(role string) string {
	switch strings.TrimSpace(strings.ToLower(role)) {
	case "primary", "affected", "provider", "consumer":
		return strings.TrimSpace(strings.ToLower(role))
	default:
		return "affected"
	}
}

// NormalizeRepoRemote нормализует SSH/HTTPS/SCP git remote URL в канонический идентификатор "org/repo".
func NormalizeRepoRemote(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var pathPart string
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			pathPart = u.Path
		}
	} else if idx := strings.Index(s, ":"); idx > 0 && !strings.Contains(s[:idx], "/") {
		pathPart = s[idx+1:]
	} else {
		pathPart = s
	}
	pathPart = strings.TrimSpace(pathPart)
	pathPart = strings.TrimPrefix(pathPart, "/")
	pathPart = strings.TrimSuffix(pathPart, "/")
	pathPart = strings.TrimSuffix(pathPart, ".git")
	pathPart = strings.TrimSuffix(pathPart, "/")
	return strings.ToLower(pathPart)
}

func normalizeRemoteURLs(repoID string, urls []string) []string {
	seen := make(map[string]struct{}, len(urls)+1)
	out := make([]string, 0, len(urls)+1)
	add := func(v string) {
		n := NormalizeRepoRemote(v)
		if n == "" {
			return
		}
		if _, ok := seen[n]; ok {
			return
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	for _, u := range urls {
		add(u)
	}
	if len(out) == 0 && repoID != "" {
		add(repoID)
	}
	return out
}

func resolveRepositoryProjectAndSlug(rec RepositoryRecord) (string, string, error) {
	projectID := strings.ToLower(strings.TrimSpace(rec.ProjectID))
	if projectID == "" && len(rec.ArchitectureJSON) > 0 {
		var meta struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(rec.ArchitectureJSON, &meta); err == nil {
			projectID = strings.ToLower(strings.TrimSpace(meta.ProjectID))
		}
	}
	if projectID == "" {
		if idx := strings.Index(rec.RepoID, "/"); idx > 0 {
			projectID = strings.ToLower(strings.TrimSpace(rec.RepoID[:idx]))
		}
	}
	if projectID == "" {
		projectID = "default"
	}
	if err := contracts.ValidateProjectSegment(projectID); err != nil {
		return "", "", err
	}

	repoSlug := strings.ToLower(strings.TrimSpace(rec.RepoSlug))
	if repoSlug == "" {
		repoSlug = contracts.DeriveRepoSlug(rec.RepoID)
	}
	if err := contracts.ValidateRepoSlug(repoSlug); err != nil {
		return "", "", err
	}
	return projectID, repoSlug, nil
}

func deriveSpecProjectID(repoID string, registeredProjectID string) string {
	if p := strings.ToLower(strings.TrimSpace(registeredProjectID)); p != "" {
		return p
	}
	trimmed := strings.TrimSpace(repoID)
	if idx := strings.Index(trimmed, "/"); idx > 0 {
		if ns := strings.ToLower(strings.TrimSpace(trimmed[:idx])); ns != "" {
			return ns
		}
	}
	return "default"
}
