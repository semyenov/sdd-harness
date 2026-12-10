// Пакет contextpack собирает ограниченные по бюджету, дедуплицированные пакеты контекста задачи,
// объединяя закрепленные URI, утвержденные командные решения, Postgres FTS, семантический поиск OpenViking
// (через RRF), граф связей Relations и прогрессивную деградацию уровней L2 -> L1 -> L0.
package contextpack

import (
	"context"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	DefaultLimit          = 8
	MaxLimit              = 16
	DefaultMaxBytes       = 120 * 1024
	MaxAllowedBytes       = 400 * 1024
	DefaultScoreThreshold = 0.35
	semanticTimeout       = 1800 * time.Millisecond
	tierLookupTimeout     = 400 * time.Millisecond
)

// Request задает входные параметры для гибридной сборки контекста задачи.
type Request struct {
	TaskID               string   `json:"task_id,omitempty"`
	ProjectID            string   `json:"project_id,omitempty"`
	RepoName             string   `json:"repo_name,omitempty"`
	Query                string   `json:"query,omitempty"`
	SpecSlug             string   `json:"spec_slug,omitempty"`
	PinnedURIs           []string `json:"pinned_uris,omitempty"`
	IncludeTeamDecisions *bool    `json:"include_team_decisions,omitempty"`
	IncludeRelations     *bool    `json:"include_relations,omitempty"`
	Tier                 string   `json:"tier,omitempty"` // auto | l0 | l1 | l2
	TargetURIs           []string `json:"target_uris,omitempty"`
	ScoreThreshold       float64  `json:"score_threshold,omitempty"`
	Limit                int      `json:"limit,omitempty"`
	MaxBytes             int      `json:"max_bytes,omitempty"`
}

// MaterialItem представляет один дедуплицированный документ внутри ContextPack.
type MaterialItem struct {
	MaterialID    string                `json:"material_id"`
	Title         string                `json:"title"`
	Zone          contracts.ContextZone `json:"zone"`
	VikingURI     string                `json:"viking_uri"`
	BlobSHA256    string                `json:"blob_sha256"`
	SourceVersion string                `json:"source_version"`
	Reason        string                `json:"reason"` // pinned | team_decision | related | hybrid | fts | semantic
	TrustLevel    string                `json:"trust_level,omitempty"`
	Tier          string                `json:"tier,omitempty"`
	Score         float64               `json:"score,omitempty"`
	Abstract      string                `json:"abstract,omitempty"`
	Overview      string                `json:"overview,omitempty"`
	Truncated     bool                  `json:"truncated,omitempty"`
	BodyText      string                `json:"body_text"`
}

// Response возвращается эндпоинтом POST /api/v1/context/pack и MCP-инструментом sdd_get_context_pack.
type Response struct {
	Spec                 *store.SpecRecord `json:"spec,omitempty"`
	ArchitectureOverview string            `json:"architecture_overview,omitempty"`
	Materials            []MaterialItem    `json:"materials"`
	TotalBytes           int               `json:"total_bytes"`
	SemanticUsed         bool              `json:"semantic_used"`
	RelationsUsed        bool              `json:"relations_used,omitempty"`
	TierCounts           map[string]int    `json:"tier_counts,omitempty"`
}

// Assemble объединяет закрепленные URI, активные командные решения, 1-hop связи Relations,
// параллельный Postgres FTS + OpenViking semantic (RRF) с прогрессивной деградацией L2 -> L1 -> L0.
func Assemble(ctx context.Context, repo store.Repository, ov openviking.Publisher, req Request) (*Response, error) {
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
	tierMode := normalizeTier(req.Tier)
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

	out := &Response{
		Materials:  make([]MaterialItem, 0),
		TierCounts: make(map[string]int),
	}

	repoName := strings.TrimSpace(req.RepoName)
	var taskPinnedMaterials []store.PinnedMaterial
	var combinedPinnedURIs []string
	if taskID := strings.TrimSpace(req.TaskID); taskID != "" {
		task, err := repo.GetTask(ctx, taskID)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.SpecSlug) == "" && task.SpecSlug != "" {
			req.SpecSlug = task.SpecSlug
		}
		if strings.TrimSpace(req.Query) == "" {
			req.Query = strings.TrimSpace(task.TicketKey + " " + task.Title)
		}
		if pins, err := repo.TaskPins(ctx, task.ID); err == nil {
			taskPinnedMaterials = pins
		}
		combinedPinnedURIs = append(combinedPinnedURIs, task.PinnedURIs...)
	}
	combinedPinnedURIs = append(combinedPinnedURIs, req.PinnedURIs...)

	var specURI string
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
			out.Spec = sp
			if sp.SourceMaterialID != "" {
				if sm, err := repo.GetMaterial(ctx, sp.SourceMaterialID); err == nil {
					specURI = sm.VikingURI
				}
			}
		}
	}

	// Предзагружаем активные материалы зон confirmed и team (источник истины для post-filtering).
	activeMats, err := repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	if err != nil {
		return nil, err
	}
	allByURI := make(map[string]store.MaterialRecord, len(activeMats))
	allByID := make(map[string]store.MaterialRecord, len(activeMats))
	byURI := make(map[string]store.MaterialRecord, len(activeMats))
	byID := make(map[string]store.MaterialRecord, len(activeMats))
	byDir := make(map[string][]store.MaterialRecord)
	var teamDecisions []store.MaterialRecord
	for _, m := range activeMats {
		if prev, ok := allByURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			allByURI[m.VikingURI] = m
		}
		allByID[m.ID] = m
		if !materialMatchesRepo(m, repoName) {
			continue
		}
		if prev, ok := byURI[m.VikingURI]; !ok || preferMaterial(m, prev) {
			byURI[m.VikingURI] = m
		}
		byID[m.ID] = m
		if m.Zone == contracts.ZoneTeam {
			teamDecisions = append(teamDecisions, m)
		}
	}
	for _, m := range byURI {
		dir := path.Dir(m.VikingURI) + "/"
		byDir[dir] = append(byDir[dir], m)
	}
	for dir := range byDir {
		sortMaterialsDeterministic(byDir[dir])
	}
	sortMaterialsDeterministic(teamDecisions)

	seen := make(map[string]bool)
	if specURI != "" {
		seen[specURI] = true
	}

	tryAdd := func(m store.MaterialRecord, reason string, score float64, requestedTier string, isPinned, historicalPin bool) bool {
		if len(out.Materials) >= limit {
			return false
		}
		if seen[m.VikingURI] {
			return false
		}
		remaining := maxBytes - out.TotalBytes
		if remaining <= 0 {
			return false
		}

		body, actualTier, l0, l1, truncated, ok := selectTieredBody(ctx, m, ov, requestedTier, remaining, maxBytes, len(out.Materials), isPinned, historicalPin)
		if !ok {
			return false
		}
		seen[m.VikingURI] = true
		item := MaterialItem{
			MaterialID:    m.ID,
			Title:         m.Title,
			Zone:          m.Zone,
			VikingURI:     m.VikingURI,
			BlobSHA256:    m.BlobSHA256,
			SourceVersion: m.SourceVersion,
			Reason:        reason,
			Tier:          actualTier,
			Score:         score,
			Abstract:      l0,
			Overview:      l1,
			Truncated:     truncated,
			BodyText:      body,
		}
		out.Materials = append(out.Materials, item)
		out.TotalBytes += len(body)
		out.TierCounts[actualTier]++
		return true
	}

	var relationAnchors []string
	if specURI != "" {
		relationAnchors = append(relationAnchors, specURI)
	}

	// 1. Закрепленные материалы задачи (с защитой точной закрепленной ревизии) и закрепленные URI.
	for _, pin := range taskPinnedMaterials {
		if m, ok := allByID[pin.ID]; ok {
			pinned := m
			historicalPin := pin.SHA != "" && pin.SHA != m.BlobSHA256
			if pin.Body != "" {
				pinned.BodyText = pin.Body
			}
			if pin.SHA != "" {
				pinned.BlobSHA256 = pin.SHA
			}
			if pin.Version != "" {
				pinned.SourceVersion = pin.Version
			}
			if pin.Title != "" {
				pinned.Title = pin.Title
			}
			if tryAdd(pinned, "pinned", 100.0, tierMode, true, historicalPin) {
				relationAnchors = append(relationAnchors, pinned.VikingURI)
			}
		}
	}
	for _, u := range combinedPinnedURIs {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if m, ok := allByURI[u]; ok {
			if tryAdd(m, "pinned", 100.0, tierMode, true, false) {
				relationAnchors = append(relationAnchors, m.VikingURI)
			}
			continue
		}
		prefix := strings.TrimRight(u, "/") + "/"
		var matched []store.MaterialRecord
		for _, m := range allByURI {
			if strings.HasPrefix(m.VikingURI, prefix) {
				matched = append(matched, m)
			}
		}
		sortMaterialsDeterministic(matched)
		for _, m := range matched {
			tryAdd(m, "pinned", 100.0, tierMode, true, false)
		}
	}

	// 2. Утвержденные командные решения (до 3 слотов).
	if includeTeam {
		teamCap := min(3, limit)
		addedTeam := 0
		for _, m := range teamDecisions {
			if addedTeam >= teamCap {
				break
			}
			if tryAdd(m, "team_decision", 50.0, tierMode, false, false) {
				addedTeam++
			}
		}
	}

	// 3. 1-hop расширение графа Relations от якорной спеки и закрепленных URI (до 2 слотов в L1/L0).
	if includeRelations && ov != nil && len(relationAnchors) > 0 && len(out.Materials) < limit {
		if relMgr, ok := ov.(openviking.RelationManager); ok {
			relTier := tierMode
			if relTier == "auto" {
				relTier = "l1"
			}
			addedRel := 0
			for _, anchor := range relationAnchors {
				if addedRel >= 2 || len(out.Materials) >= limit {
					break
				}
				relCtx, cancel := context.WithTimeout(ctx, tierLookupTimeout)
				rels, err := relMgr.Relations(relCtx, anchor)
				cancel()
				if err != nil {
					continue
				}
				for _, r := range rels {
					if addedRel >= 2 || len(out.Materials) >= limit {
						break
					}
					target := strings.TrimSpace(r.URI)
					if m, ok := byURI[target]; ok {
						if tryAdd(m, "related", 30.0, relTier, false, false) {
							addedRel++
							out.RelationsUsed = true
						}
					}
				}
			}
		}
	}

	query := strings.TrimSpace(req.Query)
	if query == "" && out.Spec != nil {
		query = strings.TrimSpace(out.Spec.Slug + " " + out.Spec.Title)
	}

	// 4. Параллельный Postgres FTS + OpenViking semantic (bge-m3) со слиянием по RRF.
	if query != "" && len(out.Materials) < limit {
		var (
			wg      sync.WaitGroup
			ftsHits []store.SearchHit
			semHits []openviking.SemanticHit
			semOK   bool
		)
		wg.Go(func() {
			if hits, err := repo.SearchMaterials(ctx, store.SearchQuery{
				Query: query,
				Limit: limit * 2,
			}); err == nil {
				ftsHits = hits
			}
		})

		if ov != nil {
			if scoped, ok := ov.(openviking.ScopedSearcher); ok {
				wg.Go(func() {
					semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
					defer cancel()
					targetURIs := req.TargetURIs
					if strings.TrimSpace(req.ProjectID) != "" {
						targetURIs = ProjectScopedTargetURIs(req.ProjectID, targetURIs)
					}
					hits, err := scoped.FindScoped(semCtx, query, openviking.FindOptions{
						TargetURIs:     targetURIs,
						Limit:          limit * 2,
						ScoreThreshold: scoreThreshold,
					})
					if err == nil {
						semHits = hits
						semOK = true
					}
				})
			} else if searcher, ok := ov.(openviking.Searcher); ok {
				wg.Go(func() {
					semCtx, cancel := context.WithTimeout(ctx, semanticTimeout)
					defer cancel()
					hits, err := searcher.Find(semCtx, query, limit*2)
					if err == nil {
						semHits = hits
						semOK = true
					}
				})
			}
		}
		wg.Wait()

		if semOK {
			out.SemanticUsed = true
		}

		type rrfCandidate struct {
			mat    store.MaterialRecord
			score  float64
			hasFTS bool
			hasSem bool
		}
		candidates := make(map[string]*rrfCandidate)
		addCandidate := func(m store.MaterialRecord, rank int, isSem bool) {
			if !matchesTargetURIs(m.VikingURI, req.TargetURIs) {
				return
			}
			c, exists := candidates[m.VikingURI]
			if !exists {
				c = &rrfCandidate{mat: m}
				candidates[m.VikingURI] = c
			}
			c.score += 1.0 / float64(60+rank+1)
			if isSem {
				c.hasSem = true
			} else {
				c.hasFTS = true
			}
		}

		for rank, h := range ftsHits {
			if m, ok := byID[h.MaterialID]; ok {
				addCandidate(m, rank, false)
			} else if m, ok := byURI[h.VikingURI]; ok {
				addCandidate(m, rank, false)
			}
		}

		for rank, h := range semHits {
			uri := strings.TrimSpace(h.URI)
			if uri == "" {
				continue
			}
			if h.Score > 0 && h.Score < scoreThreshold {
				continue
			}
			if m, ok := byURI[uri]; ok {
				addCandidate(m, rank, true)
				continue
			}
			// Детерминированное разрешение директории (.abstract.md / .overview.md) через отсортированный byDir.
			base := path.Base(uri)
			if strings.HasPrefix(base, ".") {
				dirPrefix := strings.TrimSuffix(uri, base)
				if children := byDir[dirPrefix]; len(children) > 0 {
					addCandidate(children[0], rank, true)
				}
			}
		}

		ranked := make([]*rrfCandidate, 0, len(candidates))
		for _, c := range candidates {
			ranked = append(ranked, c)
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].score != ranked[j].score {
				return ranked[i].score > ranked[j].score
			}
			return ranked[i].mat.VikingURI < ranked[j].mat.VikingURI
		})
		for _, c := range ranked {
			reason := "fts"
			if !c.hasFTS && c.hasSem {
				reason = "semantic"
			}
			tryAdd(c.mat, reason, c.score, tierMode, false, false)
		}
	}

	// 5. Компактный C4 L1 обзор архитектуры из реестра репозиториев store с учетом бюджета MaxBytes.
	if archOverview := buildC4L1ArchitectureOverview(ctx, repo, repoName); archOverview != "" {
		remaining := maxBytes - out.TotalBytes
		if remaining >= 64 {
			if len(archOverview) > remaining {
				archOverview = truncateUTF8(archOverview, remaining)
			}
			out.ArchitectureOverview = archOverview
			out.TotalBytes += len(archOverview)
		}
	}

	if len(out.Materials) > 2 {
		out.Materials = OrderUShaped(out.Materials)
	}

	if len(out.TierCounts) == 0 {
		out.TierCounts = nil
	}
	return out, nil
}

// OrderUShaped reorders context pack materials into a U-shaped relevance curve
// to mitigate the "Lost in the Middle" effect: top-ranked artifacts (e.g. pinned
// specs, team decisions, top-1/top-2 hits) are placed at the start and very end,
// while lower-priority items (such as L0 summaries) are placed in the middle.
