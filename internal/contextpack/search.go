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

// HybridSearch выполняет гибридный поиск (Postgres FTS + OpenViking Find) со слиянием по RRF,
// обязательным post-filtering по активным confirmed/team материалам Postgres и заполнением AbstractL0.
func HybridSearch(ctx context.Context, repo store.Repository, ov openviking.Publisher, opts SearchOptions) ([]store.SearchHit, bool, error) {
	query := strings.TrimSpace(opts.Query)
	if query == "" {
		return []store.SearchHit{}, false, nil
	}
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
	var targets []string
	if t := strings.TrimSpace(opts.TargetURI); t != "" {
		targets = []string{t}
	}

	zones := []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam}
	if opts.Zone == contracts.ZoneConfirmed || opts.Zone == contracts.ZoneTeam {
		zones = []contracts.ContextZone{opts.Zone}
	}
	activeMats, err := repo.ListActiveMaterials(ctx, zones)
	if err != nil {
		return nil, false, err
	}
	byID := make(map[string]store.MaterialRecord, len(activeMats))
	byURI := make(map[string]store.MaterialRecord, len(activeMats))
	byDir := make(map[string][]store.MaterialRecord)
	repoName := strings.TrimSpace(opts.RepoName)
	for _, m := range activeMats {
		if !materialMatchesProject(m, opts.ProjectID) || !materialMatchesRepo(m, repoName) {
			continue
		}
		byID[m.ID] = m
		if prev, ok := byURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			byURI[m.VikingURI] = m
		}
	}
	for _, m := range byURI {
		dir := path.Dir(m.VikingURI) + "/"
		byDir[dir] = append(byDir[dir], m)
	}
	for dir := range byDir {
		sortMaterialsDeterministic(byDir[dir])
	}

	var (
		wg      sync.WaitGroup
		ftsHits []store.SearchHit
		ftsErr  error
		semHits []openviking.SemanticHit
		semUsed bool
	)

	if mode == "hybrid" || mode == "fts" {
		wg.Go(func() {
			ftsHits, ftsErr = repo.SearchMaterials(ctx, store.SearchQuery{
				Query:      query,
				Zone:       opts.Zone,
				SourceKind: opts.SourceKind,
				Limit:      limit * 2,
			})
		})
	}
	if (mode == "hybrid" || mode == "semantic") && ov != nil {
		if scoped, ok := ov.(openviking.ScopedSearcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
				defer cancel()
				var targets []string
				if t := strings.TrimSpace(opts.TargetURI); t != "" {
					targets = []string{t}
				}
				if strings.TrimSpace(opts.ProjectID) != "" {
					targets = ProjectScopedTargetURIs(opts.ProjectID, targets)
				}
				if hits, err := scoped.FindScoped(semCtx, query, openviking.FindOptions{
					TargetURIs:     targets,
					Limit:          limit * 2,
					ScoreThreshold: threshold,
				}); err == nil {
					semHits = hits
					semUsed = true
				}
			})
		} else if searcher, ok := ov.(openviking.Searcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
				defer cancel()
				if hits, err := searcher.Find(semCtx, query, limit*2); err == nil {
					semHits = hits
					semUsed = true
				}
			})
		}
	}
	wg.Wait()

	if ftsErr != nil && !semUsed {
		return nil, false, ftsErr
	}

	type merged struct {
		hit    store.SearchHit
		score  float64
		hasFTS bool
		hasSem bool
	}
	byKey := make(map[string]*merged)
	upsert := func(m store.MaterialRecord, snippet string, rank int, isSem bool) {
		if !matchesTargetURIs(m.VikingURI, targets) {
			return
		}
		l0 := strings.TrimSpace(m.AbstractL0)
		if l0 == "" {
			l0, _ = store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
		}
		if strings.TrimSpace(snippet) == "" {
			snippet = l0
		}
		entry, ok := byKey[m.VikingURI]
		if !ok {
			entry = &merged{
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
		entry.score += 1.0 / float64(60+rank+1)
		if isSem {
			entry.hasSem = true
		} else {
			entry.hasFTS = true
			if snippet != "" {
				entry.hit.Snippet = snippet
			}
		}
	}

	for rank, h := range ftsHits {
		if m, ok := byID[h.MaterialID]; ok {
			upsert(m, h.Snippet, rank, false)
		} else if m, ok := byURI[h.VikingURI]; ok {
			upsert(m, h.Snippet, rank, false)
		}
	}
	for rank, h := range semHits {
		if !h.Degraded && h.Score > 0 && h.Score < threshold {
			continue
		}
		uri := strings.TrimSpace(h.URI)
		if m, ok := byURI[uri]; ok {
			upsert(m, "", rank, true)
			continue
		}
		base := path.Base(uri)
		if strings.HasPrefix(base, ".") {
			dirPrefix := strings.TrimSuffix(uri, base)
			if children := byDir[dirPrefix]; len(children) > 0 {
				upsert(children[0], "", rank, true)
			}
		}
	}

	ranked := make([]*merged, 0, len(byKey))
	for _, e := range byKey {
		e.hit.Score = e.score
		if e.hasFTS && e.hasSem {
			e.hit.MatchSource = "hybrid"
		} else if e.hasSem {
			e.hit.MatchSource = "semantic"
		} else {
			e.hit.MatchSource = "fts"
		}
		ranked = append(ranked, e)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].hit.VikingURI < ranked[j].hit.VikingURI
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]store.SearchHit, 0, len(ranked))
	for _, e := range ranked {
		out = append(out, e.hit)
	}
	return out, semUsed, nil
}
