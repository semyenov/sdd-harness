package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func validateRegisteredRepo(ctx context.Context, repo store.Repository, repoID string) error {
	id := strings.TrimSpace(repoID)
	if id == "" {
		return nil
	}
	if _, err := repo.GetRepository(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return huma.Error422UnprocessableEntity(fmt.Sprintf("unknown repository: %s", id))
		}
		return huma.Error500InternalServerError("lookup repository failed", err)
	}
	return nil
}

func lookupSpecRepoName(ctx context.Context, repo store.Repository, specID string) (string, error) {
	id := strings.TrimSpace(specID)
	if id == "" {
		return "", nil
	}
	specs, err := repo.ListAllSpecs(ctx)
	if err != nil {
		return "", huma.Error500InternalServerError("lookup spec failed", err)
	}
	for _, sp := range specs {
		if sp.ID == id {
			return strings.TrimSpace(sp.RepoName), nil
		}
	}
	return "", nil
}

func primaryRepoFromTaskLinks(links []store.TaskRepositoryLink) string {
	if len(links) == 0 {
		return ""
	}
	for _, l := range links {
		if l.Role == "primary" && strings.TrimSpace(l.RepoID) != "" {
			return strings.TrimSpace(l.RepoID)
		}
	}
	ids := make([]string, 0, len(links))
	for _, l := range links {
		if id := strings.TrimSpace(l.RepoID); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	return ids[0]
}

func taskLinksContainRepo(links []store.TaskRepositoryLink, repoID string) bool {
	target := strings.TrimSpace(repoID)
	for _, l := range links {
		if strings.TrimSpace(l.RepoID) == target {
			return true
		}
	}
	return false
}

func resolveTaskRepositoriesOnCreate(ctx context.Context, repo store.Repository, explicitRepoID string, explicitRepoIDs []string, specID string) ([]store.TaskRepositoryLink, error) {
	primary := strings.TrimSpace(explicitRepoID)
	seen := make(map[string]struct{}, len(explicitRepoIDs)+1)
	ordered := make([]string, 0, len(explicitRepoIDs)+1)
	if primary != "" {
		seen[primary] = struct{}{}
		ordered = append(ordered, primary)
	}
	for _, raw := range explicitRepoIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ordered = append(ordered, id)
	}

	for _, id := range ordered {
		if err := validateRegisteredRepo(ctx, repo, id); err != nil {
			return nil, err
		}
	}

	specRepo, err := lookupSpecRepoName(ctx, repo, specID)
	if err != nil {
		return nil, err
	}
	if specRepo != "" {
		if len(ordered) == 0 {
			if _, err := repo.GetRepository(ctx, specRepo); err == nil {
				ordered = append(ordered, specRepo)
				seen[specRepo] = struct{}{}
			}
		} else if _, ok := seen[specRepo]; !ok {
			return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("repository conflict: spec belongs to %s, which is not in task repositories", specRepo))
		}
	}

	if len(ordered) == 0 {
		return nil, nil
	}
	links := make([]store.TaskRepositoryLink, 0, len(ordered))
	for i, id := range ordered {
		role := "affected"
		if i == 0 {
			role = "primary"
		}
		links = append(links, store.TaskRepositoryLink{
			RepoID: id,
			Role:   role,
		})
	}
	return links, nil
}

func resolveProposalRepoName(ctx context.Context, repo store.Repository, explicitRepoID, specID, taskUUID string) (string, error) {
	explicit := strings.TrimSpace(explicitRepoID)
	if explicit != "" {
		if err := validateRegisteredRepo(ctx, repo, explicit); err != nil {
			return "", err
		}
	}
	specRepo, err := lookupSpecRepoName(ctx, repo, specID)
	if err != nil {
		return "", err
	}
	var taskLinks []store.TaskRepositoryLink
	if tid := strings.TrimSpace(taskUUID); tid != "" {
		links, err := repo.ListTaskRepositories(ctx, tid)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", huma.Error500InternalServerError("lookup task repositories failed", err)
		}
		taskLinks = links
	}

	if explicit != "" && specRepo != "" && explicit != specRepo {
		return "", huma.Error422UnprocessableEntity(fmt.Sprintf("repository conflict: repo_id %s does not match spec repository %s", explicit, specRepo))
	}
	if explicit != "" && len(taskLinks) > 0 && !taskLinksContainRepo(taskLinks, explicit) {
		return "", huma.Error422UnprocessableEntity(fmt.Sprintf("repository conflict: repo_id %s is not linked to task %s", explicit, strings.TrimSpace(taskUUID)))
	}
	if specRepo != "" && len(taskLinks) > 0 && !taskLinksContainRepo(taskLinks, specRepo) {
		return "", huma.Error422UnprocessableEntity(fmt.Sprintf("repository conflict: spec repository %s is not linked to task %s", specRepo, strings.TrimSpace(taskUUID)))
	}

	if explicit != "" {
		return explicit, nil
	}
	if specRepo != "" {
		return specRepo, nil
	}
	return primaryRepoFromTaskLinks(taskLinks), nil
}

func resolveActionPageRepoName(ctx context.Context, repo store.Repository, explicitRepoID, taskID string) (string, error) {
	explicit := strings.TrimSpace(explicitRepoID)
	if explicit != "" {
		if err := validateRegisteredRepo(ctx, repo, explicit); err != nil {
			return "", err
		}
	}
	var taskLinks []store.TaskRepositoryLink
	if tid := strings.TrimSpace(taskID); tid != "" {
		links, err := repo.ListTaskRepositories(ctx, tid)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", huma.Error500InternalServerError("lookup task repositories failed", err)
		}
		taskLinks = links
	}
	if explicit != "" && len(taskLinks) > 0 && !taskLinksContainRepo(taskLinks, explicit) {
		return "", huma.Error422UnprocessableEntity(fmt.Sprintf("repository conflict: repo_id %s is not linked to task %s", explicit, strings.TrimSpace(taskID)))
	}
	if explicit != "" {
		return explicit, nil
	}
	return primaryRepoFromTaskLinks(taskLinks), nil
}
