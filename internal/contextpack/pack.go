// Пакет contextpack собирает ограниченные по бюджету, дедуплицированные пакеты контекста задачи,
// объединяя закрепленные URI, утвержденные командные решения, Postgres FTS, семантический поиск OpenViking
// (через RRF), граф связей Relations и прогрессивную деградацию уровней L2 -> L1 -> L0.
package contextpack

import (
	"context"
	"path"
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
	TicketKey            string   `json:"ticket_key,omitempty"`
	C4Ref                string   `json:"c4_ref,omitempty"`
	C4Refs               []string `json:"c4_refs,omitempty"`
	Query                string   `json:"query,omitempty"`
	SpecSlug             string   `json:"spec_slug,omitempty"`
	Phase                string   `json:"phase,omitempty"`
	PathScopes           []string `json:"path_scopes,omitempty"`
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
	ADRs                 []contracts.ADR   `json:"adrs,omitempty"`
	Materials            []MaterialItem    `json:"materials"`
	TotalBytes           int               `json:"total_bytes"`
	SemanticUsed         bool              `json:"semantic_used"`
	RelationsUsed        bool              `json:"relations_used,omitempty"`
	TierCounts           map[string]int    `json:"tier_counts,omitempty"`
}

// Assemble объединяет закрепленные URI, активные командные решения, 1-hop связи Relations,
// параллельный Postgres FTS + OpenViking semantic (RRF) с прогрессивной деградацией L2 -> L1 -> L0.
func Assemble(ctx context.Context, repo store.Repository, ov openviking.Publisher, req Request) (*Response, error) {
	opts := normalizePackOptions(req)
	limit := opts.limit
	maxBytes := opts.maxBytes
	tierMode := opts.tierMode
	includeTeam := opts.includeTeam
	includeRelations := opts.includeRelations
	scoreThreshold := opts.scoreThreshold
	repoName := opts.repoName

	out := &Response{
		Materials:  make([]MaterialItem, 0),
		TierCounts: make(map[string]int),
	}

	resolved, err := resolveTaskAndSpec(ctx, repo, &req, repoName)
	if err != nil {
		return nil, err
	}
	taskPinnedMaterials := resolved.taskPinnedMaterials
	combinedPinnedURIs := resolved.combinedPinnedURIs
	out.Spec = resolved.spec
	specURI := resolved.specURI

	// Предзагружаем активные материалы зон confirmed и team (источник истины для post-filtering).
	idx, err := buildMaterialIndex(ctx, repo, req.ProjectID, repoName)
	if err != nil {
		return nil, err
	}
	allByID := idx.allByID
	byURI := idx.byURI
	byID := idx.byID
	byDir := idx.byDir
	teamDecisions := idx.teamDecisions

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
			TrustLevel:    classifyTrustLevel(m, reason),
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
		if m, ok := byURI[u]; ok {
			if tryAdd(m, "pinned", 100.0, tierMode, true, false) {
				relationAnchors = append(relationAnchors, m.VikingURI)
			}
			continue
		}
		prefix := strings.TrimRight(u, "/") + "/"
		var matched []store.MaterialRecord
		for _, m := range byURI {
			if strings.HasPrefix(m.VikingURI, prefix) {
				matched = append(matched, m)
			}
		}
		sortMaterialsDeterministic(matched)
		for _, m := range matched {
			tryAdd(m, "pinned", 100.0, tierMode, true, false)
		}
	}

	query := strings.TrimSpace(req.Query)
	if query == "" && out.Spec != nil {
		query = strings.TrimSpace(out.Spec.Slug + " " + out.Spec.Title)
	}

	// 2. Утвержденные командные решения (до 3 слотов) только при отсутствии поискового запроса,
	// чтобы при непустом query не подмешивать нерелевантные решения до гибридного поиска.
	if includeTeam && query == "" {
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
			if !h.Degraded && h.Score > 0 && h.Score < scoreThreshold {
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

		packCandidates := make([]PackCandidate, 0, len(candidates))
		for _, c := range candidates {
			packCandidates = append(packCandidates, PackCandidate{
				URI:       c.mat.VikingURI,
				Title:     c.mat.Title,
				Kind:      inferCandidateKind(c.mat),
				Path:      extractCandidatePath(c.mat),
				BaseScore: c.score,
				UpdatedAt: c.mat.UpdatedAt,
			})
		}
		rankedCandidates := FilterAndRankCandidates(packCandidates, req.Phase, req.PathScopes, time.Now().UTC())
		for _, rc := range rankedCandidates {
			c, ok := candidates[rc.URI]
			if !ok {
				continue
			}
			reason := "fts"
			if !c.hasFTS && c.hasSem {
				reason = "semantic"
			}
			tryAdd(c.mat, reason, rc.FinalScore, tierMode, false, false)
		}
	}

	// 5. Компактный C4 L1 обзор архитектуры и опциональный 4-слойный бюджет (L0-L3).
	archOverview := buildC4L1ArchitectureOverview(ctx, repo, req.ProjectID, repoName)
	useLayeredBudget := strings.TrimSpace(req.ProjectID) != "" || strings.TrimSpace(req.Phase) != ""
	if useLayeredBudget {
		var l0, l1, l2, l3 []MaterialItem
		for _, it := range out.Materials {
			switch {
			case strings.EqualFold(it.Tier, "l0"):
				l0 = append(l0, it)
			case it.Reason == "related" || strings.EqualFold(it.Tier, "l1"):
				l1 = append(l1, it)
			case it.Reason == "pinned" || it.Reason == "team_decision" || it.TrustLevel == "canonical":
				l2 = append(l2, it)
			default:
				l3 = append(l3, it)
			}
		}
		layered := ApplyLayeredBudget(maxBytes, archOverview, l0, l1, l2, l3)
		out.ArchitectureOverview = layered.ArchitectureOverview
		rebuilt := make([]MaterialItem, 0, len(layered.L0)+len(layered.L1)+len(layered.L2)+len(layered.L3))
		rebuilt = append(rebuilt, layered.L0...)
		rebuilt = append(rebuilt, layered.L1...)
		rebuilt = append(rebuilt, layered.L2...)
		rebuilt = append(rebuilt, layered.L3...)
		if len(rebuilt) > limit {
			rebuilt = rebuilt[:limit]
		}
		out.Materials = rebuilt
		out.TotalBytes = len(out.ArchitectureOverview)
		out.TierCounts = make(map[string]int)
		for _, it := range out.Materials {
			out.TotalBytes += len(it.BodyText)
			if it.Tier != "" {
				out.TierCounts[it.Tier]++
			}
		}
	} else if archOverview != "" {
		remaining := maxBytes - out.TotalBytes
		if remaining >= 64 {
			if len(archOverview) > remaining {
				archOverview = truncateUTF8(archOverview, remaining)
			}
			out.ArchitectureOverview = archOverview
			out.TotalBytes += len(archOverview)
		}
	}

	// 6. Релевантные ADR из ADRStore с приоритетом TicketKey и C4Ref (structured + bare fallback).
	if adrStore, ok := repo.(store.ADRStore); ok {
		projectID := strings.TrimSpace(req.ProjectID)
		ticketKey := strings.TrimSpace(req.TicketKey)
		if (ticketKey == "" || projectID == "") && strings.TrimSpace(req.TaskID) != "" {
			if taskRec, tErr := repo.GetTask(ctx, strings.TrimSpace(req.TaskID)); tErr == nil && taskRec != nil {
				if ticketKey == "" {
					ticketKey = strings.TrimSpace(taskRec.TicketKey)
				}
				if projectID == "" {
					projectID = strings.TrimSpace(taskRec.ProjectKey)
				}
			}
		}
		if projectID != "" || repoName != "" || ticketKey != "" || strings.TrimSpace(req.C4Ref) != "" || len(req.C4Refs) > 0 {
			out.ADRs = selectRelevantADRs(ctx, adrStore, projectID, repoName, ticketKey, req.C4Ref, req.C4Refs, out.Spec, query, 5)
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

func inferCandidateKind(m store.MaterialRecord) string {
	uriLower := strings.ToLower(strings.TrimSpace(m.VikingURI))
	keyLower := strings.ToLower(strings.TrimSpace(m.ExternalKey))
	switch {
	case strings.Contains(keyLower, ":openspec/specs/") || strings.Contains(uriLower, "/specs/"):
		return "spec"
	case m.Zone == contracts.ZoneTeam || strings.Contains(uriLower, "/adr/") || strings.Contains(uriLower, "/team/"):
		return "decision"
	case strings.HasSuffix(uriLower, "_test.go") || strings.Contains(uriLower, "/tests/"):
		return "test"
	default:
		return "doc"
	}
}

func extractCandidatePath(m store.MaterialRecord) string {
	if m.Provenance != nil {
		if raw, ok := m.Provenance["path"]; ok {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return m.VikingURI
}

func selectRelevantADRs(
	ctx context.Context,
	adrStore store.ADRStore,
	projectID, repoName, ticketKey, c4Ref string,
	c4Refs []string,
	spec *store.SpecRecord,
	query string,
	maxADRs int,
) []contracts.ADR {
	if maxADRs <= 0 {
		maxADRs = 5
	}
	var result []contracts.ADR
	seen := make(map[string]struct{}, maxADRs)
	appendUnique := func(items []contracts.ADR) {
		for _, item := range items {
			if len(result) >= maxADRs {
				return
			}
			if _, dup := seen[item.ID]; dup {
				continue
			}
			seen[item.ID] = struct{}{}
			result = append(result, item)
		}
	}

	// 1. Exact TicketKey match (project-isolated when projectID is set).
	if ticketKey != "" {
		if items, err := adrStore.ListADRs(ctx, contracts.ADRFilter{
			ProjectID: projectID,
			TicketKey: ticketKey,
			Limit:     maxADRs,
		}); err == nil {
			appendUnique(items)
		}
	}

	// 2. Targeted C4Ref candidates (explicit + spec/repo derived, structured + bare fallback).
	candidates := buildADRC4Candidates(c4Ref, c4Refs, repoName, spec)
	for _, ref := range candidates {
		if len(result) >= maxADRs {
			break
		}
		if items, err := adrStore.ListADRs(ctx, contracts.ADRFilter{
			ProjectID: projectID,
			C4Ref:     ref,
			Limit:     maxADRs - len(result),
		}); err == nil {
			appendUnique(items)
		}
	}

	// 3. Query-filtered ADRs within project/repo scope.
	if len(result) < maxADRs && (projectID != "" || repoName != "") {
		filter := contracts.ADRFilter{
			ProjectID: projectID,
			RepoName:  repoName,
			Query:     query,
			Limit:     maxADRs - len(result),
		}
		if items, err := adrStore.ListADRs(ctx, filter); err == nil {
			appendUnique(items)
		}
		// 4. Fallback to unscoped project/repo ADRs only if nothing matched yet.
		if len(result) == 0 && query != "" {
			filter.Query = ""
			filter.Limit = maxADRs
			if items, err := adrStore.ListADRs(ctx, filter); err == nil {
				appendUnique(items)
			}
		}
	}

	return result
}

func buildADRC4Candidates(c4Ref string, c4Refs []string, repoName string, spec *store.SpecRecord) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		key := strings.ToLower(v)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	addWithBare := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		add(raw)
		if prefix, rest, ok := strings.Cut(raw, ":"); ok {
			switch strings.ToLower(strings.TrimSpace(prefix)) {
			case "c2", "c3", "spec":
				if idx := strings.LastIndex(rest, ":"); idx >= 0 && idx+1 < len(rest) {
					add(rest[idx+1:])
				} else {
					add(rest)
				}
			case "repo":
				add(rest)
			}
		}
	}
	addWithBare(c4Ref)
	for _, r := range c4Refs {
		addWithBare(r)
	}
	if spec != nil && strings.TrimSpace(spec.Slug) != "" {
		slug := strings.TrimSpace(spec.Slug)
		specRepo := strings.TrimSpace(spec.RepoName)
		if specRepo == "" {
			specRepo = strings.TrimSpace(repoName)
		}
		if specRepo != "" {
			add("spec:" + specRepo + ":" + slug)
		}
		add(slug)
	}
	if strings.TrimSpace(repoName) != "" {
		add("repo:" + strings.TrimSpace(repoName))
	}
	return out
}

// OrderUShaped reorders context pack materials into a U-shaped relevance curve
// to mitigate the "Lost in the Middle" effect: top-ranked artifacts (e.g. pinned
// specs, team decisions, top-1/top-2 hits) are placed at the start and very end,
// while lower-priority items (such as L0 summaries) are placed in the middle.
