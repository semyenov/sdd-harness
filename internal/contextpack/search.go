package contextpack

import (
	"context"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// SearchOptions задает параметры гибридного поиска (FTS + OpenViking semantic с RRF и post-filtering).
type SearchOptions struct {
	Query          string
	ProjectID      string
	RepoName       string
	Zone           contracts.ContextZone
	SourceKind     string
	Mode           string // hybrid | fts | semantic
	TargetURI      string
	ScoreThreshold float64
	Limit          int
}

type normalizedSearchOpts struct {
	query         string
	projectID     string
	repoName      string
	zone          contracts.ContextZone
	sourceKind    string
	mode          string
	findTargets   []string
	filterTargets []string
	zones         []contracts.ContextZone
	threshold     float64
	limit         int
}

type searchMaterialIndex struct {
	byID  map[string]store.MaterialRecord
	byURI map[string]store.MaterialRecord
	byDir map[string][]store.MaterialRecord
}

type mergedSearchHit struct {
	hit    store.SearchHit
	score  float64
	hasFTS bool
	hasSem bool
}

// HybridSearch выполняет гибридный поиск (Postgres FTS + OpenViking Find) со слиянием по RRF,
// обязательным post-filtering по активным confirmed/team материалам Postgres и заполнением AbstractL0.
func HybridSearch(ctx context.Context, repo store.Repository, ov openviking.Publisher, opts SearchOptions) ([]store.SearchHit, bool, error) {
	cfg := normalizeSearchOptions(opts)
	if cfg.query == "" {
		return []store.SearchHit{}, false, nil
	}
	idx, err := buildSearchMaterialIndex(ctx, repo, cfg)
	if err != nil {
		return nil, false, err
	}
	ftsHits, semHits, semUsed, ftsErr := fetchHybridSearchHits(ctx, repo, ov, cfg)
	if ftsErr != nil && !semUsed {
		return nil, false, ftsErr
	}
	out := mergeAndRankSearchHits(ftsHits, semHits, idx, cfg)
	return out, semUsed, nil
}

func normalizeSearchOptions(opts SearchOptions) normalizedSearchOpts {
	limit := opts.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "hybrid"
	}
	threshold := opts.ScoreThreshold
	if threshold <= 0 {
		threshold = DefaultScoreThreshold
	}
	hasProject := strings.TrimSpace(opts.ProjectID) != ""
	var rawTargets []string
	if hasProject {
		if t := strings.Trim(opts.TargetURI, " "); t != "" {
			rawTargets = []string{t}
		}
	} else if t := strings.TrimSpace(opts.TargetURI); t != "" {
		rawTargets = []string{t}
	}
	findTargets := rawTargets
	if hasProject {
		findTargets = ProjectScopedTargetURIs(opts.ProjectID, rawTargets)
	}
	var filterTargets []string
	if len(rawTargets) > 0 {
		filterTargets = findTargets
	}
	zones := []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam}
	if opts.Zone == contracts.ZoneConfirmed || opts.Zone == contracts.ZoneTeam {
		zones = []contracts.ContextZone{opts.Zone}
	}
	return normalizedSearchOpts{
		query:         strings.TrimSpace(opts.Query),
		projectID:     opts.ProjectID,
		repoName:      strings.TrimSpace(opts.RepoName),
		zone:          opts.Zone,
		sourceKind:    opts.SourceKind,
		mode:          mode,
		findTargets:   findTargets,
		filterTargets: filterTargets,
		zones:         zones,
		threshold:     threshold,
		limit:         limit,
	}
}

func buildSearchMaterialIndex(ctx context.Context, repo store.Repository, cfg normalizedSearchOpts) (*searchMaterialIndex, error) {
	activeMats, err := repo.ListActiveMaterials(ctx, cfg.zones)
	if err != nil {
		return nil, err
	}
	idx := &searchMaterialIndex{
		byID:  make(map[string]store.MaterialRecord, len(activeMats)),
		byURI: make(map[string]store.MaterialRecord, len(activeMats)),
		byDir: make(map[string][]store.MaterialRecord),
	}
	for _, m := range activeMats {
		if !materialMatchesProject(m, cfg.projectID) || !materialMatchesRepo(m, cfg.repoName) {
			continue
		}
		idx.byID[m.ID] = m
		if prev, ok := idx.byURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			idx.byURI[m.VikingURI] = m
		}
	}
	for _, m := range idx.byURI {
		dir := path.Dir(m.VikingURI) + "/"
		idx.byDir[dir] = append(idx.byDir[dir], m)
	}
	for dir := range idx.byDir {
		sortMaterialsDeterministic(idx.byDir[dir])
	}
	return idx, nil
}

func fetchHybridSearchHits(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	cfg normalizedSearchOpts,
) ([]store.SearchHit, []openviking.SemanticHit, bool, error) {
	var (
		wg      sync.WaitGroup
		ftsHits []store.SearchHit
		ftsErr  error
		semHits []openviking.SemanticHit
		semUsed bool
	)

	if cfg.mode == "hybrid" || cfg.mode == "fts" {
		wg.Go(func() {
			ftsHits, ftsErr = repo.SearchMaterials(ctx, store.SearchQuery{
				Query:      cfg.query,
				Zone:       cfg.zone,
				SourceKind: cfg.sourceKind,
				Limit:      cfg.limit * 2,
			})
		})
	}
	if (cfg.mode == "hybrid" || cfg.mode == "semantic") && ov != nil {
		if scoped, ok := ov.(openviking.ScopedSearcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
				defer cancel()
				if hits, err := scoped.FindScoped(semCtx, cfg.query, openviking.FindOptions{
					TargetURIs:     cfg.findTargets,
					Limit:          cfg.limit * 2,
					ScoreThreshold: cfg.threshold,
				}); err == nil {
					semHits = hits
					semUsed = true
				}
			})
		} else if searcher, ok := ov.(openviking.Searcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
				defer cancel()
				if hits, err := searcher.Find(semCtx, cfg.query, cfg.limit*2); err == nil {
					semHits = hits
					semUsed = true
				}
			})
		}
	}
	wg.Wait()
	return ftsHits, semHits, semUsed, ftsErr
}

func mergeAndRankSearchHits(
	ftsHits []store.SearchHit,
	semHits []openviking.SemanticHit,
	idx *searchMaterialIndex,
	cfg normalizedSearchOpts,
) []store.SearchHit {
	byKey := make(map[string]*mergedSearchHit)
	upsert := func(m store.MaterialRecord, snippet string, rank int, isSem bool) {
		if !matchesTargetURIs(m.VikingURI, cfg.filterTargets) {
			return
		}
		entry, ok := byKey[m.VikingURI]
		if !ok {
			l0 := strings.TrimSpace(m.AbstractL0)
			if l0 == "" {
				l0, _ = store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
			}
			if strings.TrimSpace(snippet) == "" {
				snippet = l0
			}
			entry = &mergedSearchHit{
				hit: store.SearchHit{
					MaterialID:    m.ID,
					ExternalKey:   m.ExternalKey,
					Zone:          m.Zone,
					VikingURI:     m.VikingURI,
					Title:         m.Title,
					Snippet:       snippet,
					AbstractL0:    l0,
					BlobSHA256:    m.BlobSHA256,
					SourceVersion: m.SourceVersion,
				},
			}
			byKey[m.VikingURI] = entry
		}
		if (isSem && entry.hasSem) || (!isSem && entry.hasFTS) {
			return
		}
		entry.score += 1.0 / float64(60+rank+1)
		if isSem {
			entry.hasSem = true
		} else {
			entry.hasFTS = true
			if strings.TrimSpace(snippet) != "" {
				entry.hit.Snippet = snippet
			}
		}
	}

	for rank, h := range ftsHits {
		if m, ok := idx.byID[h.MaterialID]; ok {
			upsert(m, h.Snippet, rank, false)
		} else if m, ok := idx.byURI[h.VikingURI]; ok {
			upsert(m, h.Snippet, rank, false)
		}
	}
	for rank, h := range semHits {
		if m, ok := resolveSemanticHitMaterial(h, cfg.threshold, idx.byURI, idx.byDir); ok {
			upsert(m, "", rank, true)
		}
	}

	ranked := make([]*mergedSearchHit, 0, len(byKey))
	for _, e := range byKey {
		e.hit.Score = e.score
		e.hit.MatchSource = classifyRetrievalReason(e.hasFTS, e.hasSem)
		ranked = append(ranked, e)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].hit.VikingURI < ranked[j].hit.VikingURI
	})
	if len(ranked) > cfg.limit {
		ranked = ranked[:cfg.limit]
	}
	out := make([]store.SearchHit, 0, len(ranked))
	for _, e := range ranked {
		out = append(out, e.hit)
	}
	return out
}
