package contextpack

import (
	"context"
	"path"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type packOptions struct {
	limit            int
	maxBytes         int
	tierMode         string
	includeTeam      bool
	includeRelations bool
	scoreThreshold   float64
	repoName         string
}

func normalizePackOptions(req Request) packOptions {
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxBytes > MaxAllowedBytes {
		maxBytes = MaxAllowedBytes
	}
	includeTeam := true
	if req.IncludeTeamDecisions != nil {
		includeTeam = *req.IncludeTeamDecisions
	}
	includeRelations := true
	if req.IncludeRelations != nil {
		includeRelations = *req.IncludeRelations
	}
	scoreThreshold := req.ScoreThreshold
	if scoreThreshold <= 0 {
		scoreThreshold = DefaultScoreThreshold
	}
	return packOptions{
		limit:            limit,
		maxBytes:         maxBytes,
		tierMode:         normalizeTier(req.Tier),
		includeTeam:      includeTeam,
		includeRelations: includeRelations,
		scoreThreshold:   scoreThreshold,
		repoName:         strings.TrimSpace(req.RepoName),
	}
}

type resolvedTaskSpec struct {
	taskPinnedMaterials []store.PinnedMaterial
	combinedPinnedURIs  []string
	spec                *store.SpecRecord
	specURI             string
}

func resolveTaskAndSpec(ctx context.Context, repo store.Repository, req *Request, repoName string) (resolvedTaskSpec, error) {
	var res resolvedTaskSpec
	if taskID := strings.TrimSpace(req.TaskID); taskID != "" {
		task, err := repo.GetTask(ctx, taskID)
		if err != nil {
			return res, err
		}
		if strings.TrimSpace(req.SpecSlug) == "" && task.SpecSlug != "" {
			req.SpecSlug = task.SpecSlug
		}
		if strings.TrimSpace(req.Query) == "" {
			req.Query = strings.TrimSpace(task.TicketKey + " " + task.Title)
		}
		if pins, err := repo.TaskPins(ctx, task.ID); err == nil {
			res.taskPinnedMaterials = pins
		}
		res.combinedPinnedURIs = append(res.combinedPinnedURIs, task.PinnedURIs...)
	}
	res.combinedPinnedURIs = append(res.combinedPinnedURIs, req.PinnedURIs...)

	if slug := strings.TrimSpace(req.SpecSlug); slug != "" {
		var sp *store.SpecRecord
		var spErr error
		if repoName != "" {
			sp, spErr = repo.GetSpecByRepoSlug(ctx, repoName, slug)
			if spErr != nil {
				sp, spErr = repo.GetSpecBySlug(ctx, slug)
			}
		} else {
			sp, spErr = repo.GetSpecBySlug(ctx, slug)
		}
		if spErr == nil && sp != nil {
			res.spec = sp
			if sp.SourceMaterialID != "" {
				if sm, err := repo.GetMaterial(ctx, sp.SourceMaterialID); err == nil {
					res.specURI = sm.VikingURI
				}
			}
		}
	}
	return res, nil
}

type materialIndex struct {
	allByURI      map[string]store.MaterialRecord
	allByID       map[string]store.MaterialRecord
	byURI         map[string]store.MaterialRecord
	byID          map[string]store.MaterialRecord
	byDir         map[string][]store.MaterialRecord
	teamDecisions []store.MaterialRecord
}

func buildMaterialIndex(ctx context.Context, repo store.Repository, projectID, repoName string) (*materialIndex, error) {
	activeMats, err := repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	if err != nil {
		return nil, err
	}
	idx := &materialIndex{
		allByURI: make(map[string]store.MaterialRecord, len(activeMats)),
		allByID:  make(map[string]store.MaterialRecord, len(activeMats)),
		byURI:    make(map[string]store.MaterialRecord, len(activeMats)),
		byID:     make(map[string]store.MaterialRecord, len(activeMats)),
		byDir:    make(map[string][]store.MaterialRecord),
	}
	for _, m := range activeMats {
		if prev, ok := idx.allByURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			idx.allByURI[m.VikingURI] = m
		}
		idx.allByID[m.ID] = m
		if !materialMatchesProject(m, projectID) || !materialMatchesRepo(m, repoName) {
			continue
		}
		if prev, ok := idx.byURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			idx.byURI[m.VikingURI] = m
		}
		idx.byID[m.ID] = m
		if m.Zone == contracts.ZoneTeam {
			idx.teamDecisions = append(idx.teamDecisions, m)
		}
	}
	for _, m := range idx.byURI {
		dir := path.Dir(m.VikingURI) + "/"
		idx.byDir[dir] = append(idx.byDir[dir], m)
	}
	for dir := range idx.byDir {
		sortMaterialsDeterministic(idx.byDir[dir])
	}
	sortMaterialsDeterministic(idx.teamDecisions)
	return idx, nil
}
