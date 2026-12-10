// Пакет contextpack собирает ограниченные по бюджету, дедуплицированные пакеты контекста задачи,
// объединяя закрепленные URI, утвержденные командные решения, Postgres FTS, семантический поиск OpenViking
// (через RRF), граф связей Relations и прогрессивную деградацию уровней L2 -> L1 -> L0.
package contextpack

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
					hits, err := scoped.FindScoped(semCtx, query, openviking.FindOptions{
						TargetURIs:     req.TargetURIs,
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
func OrderUShaped(items []MaterialItem) []MaterialItem {
	n := len(items)
	if n == 0 {
		return nil
	}
	ranked := make([]MaterialItem, n)
	copy(ranked, items)
	if n <= 2 {
		return ranked
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		pi, pj := uShapePriority(ranked[i]), uShapePriority(ranked[j])
		if pi != pj {
			return pi > pj
		}
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return false
	})

	out := make([]MaterialItem, n)
	left, right := 0, n-1
	for i, item := range ranked {
		if i%2 == 0 {
			out[left] = item
			left++
		} else {
			out[right] = item
			right--
		}
	}
	return out
}

func uShapePriority(item MaterialItem) int {
	tierW := 0
	switch strings.ToLower(strings.TrimSpace(item.Tier)) {
	case "l2":
		tierW = 3
	case "l1":
		tierW = 2
	case "l0":
		tierW = 1
	}

	reason := strings.ToLower(strings.TrimSpace(item.Reason))
	if reason == "pinned" {
		return 40 + tierW
	}
	if tierW == 1 {
		// Lower-priority L0 summaries are grouped at the bottom of the ranked list
		// so they land in the middle of the U-shaped output.
		switch reason {
		case "team_decision":
			return 13
		case "hybrid", "fts", "semantic":
			return 12
		case "related":
			return 11
		default:
			return 10
		}
	}

	switch reason {
	case "team_decision":
		return 30 + tierW
	case "hybrid", "fts", "semantic":
		return 20 + tierW
	case "related":
		return 15 + tierW
	default:
		return tierW
	}
}

func normalizeTier(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "l0", "l1", "l2":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "auto"
	}
}

func preferMaterial(cur, prev store.MaterialRecord) bool {
	curCanonical := strings.Contains(cur.ExternalKey, ":openspec/specs/")
	prevCanonical := strings.Contains(prev.ExternalKey, ":openspec/specs/")
	if curCanonical != prevCanonical {
		return curCanonical
	}
	if !cur.UpdatedAt.Equal(prev.UpdatedAt) {
		return cur.UpdatedAt.After(prev.UpdatedAt)
	}
	return cur.VikingURI < prev.VikingURI
}

func sortMaterialsDeterministic(list []store.MaterialRecord) {
	sort.Slice(list, func(i, j int) bool {
		return preferMaterial(list[i], list[j])
	})
}

func matchesTargetURIs(uri string, targets []string) bool {
	if len(targets) == 0 {
		return true
	}
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if uri == t || strings.HasPrefix(uri, strings.TrimRight(t, "/")+"/") {
			return true
		}
	}
	return false
}

func selectTieredBody(
	ctx context.Context,
	m store.MaterialRecord,
	ov openviking.Publisher,
	requestedTier string,
	remaining int,
	maxBytes int,
	existingCount int,
	isPinned bool,
	historicalPin bool,
) (body, actualTier, l0, l1 string, truncated, ok bool) {
	// Для закрепленной старой ревизии сохраняем точный текст этой ревизии без подмены live-L0/L1.
	if historicalPin {
		b := m.BodyText
		if len(b) > remaining {
			if remaining < 128 {
				return "", "", "", "", false, false
			}
			return truncateUTF8(b, remaining), "l2", "", "", true, true
		}
		return b, "l2", "", "", false, true
	}

	l0 = strings.TrimSpace(m.AbstractL0)
	l1 = strings.TrimSpace(m.OverviewL1)
	if l0 == "" || l1 == "" {
		detL0, detL1 := store.ExtractDeterministicTiers(m.Title, m.BodyText, m.TOC)
		if l0 == "" {
			l0 = detL0
		}
		if l1 == "" {
			l1 = detL1
		}
	}
	// Best-effort догрузка L0/L1 из OpenViking только если кэш пуст.
	if ov != nil && (m.AbstractL0 == "" || m.OverviewL1 == "") {
		if reader, okReader := ov.(openviking.TieredReader); okReader {
			if m.AbstractL0 == "" {
				tCtx, cancel := context.WithTimeout(ctx, tierLookupTimeout)
				if ovL0, err := reader.Abstract(tCtx, m.VikingURI); err == nil && strings.TrimSpace(ovL0) != "" {
					l0 = strings.TrimSpace(ovL0)
				}
				cancel()
			}
			if m.OverviewL1 == "" && (requestedTier == "l1" || requestedTier == "auto") {
				tCtx, cancel := context.WithTimeout(ctx, tierLookupTimeout)
				if ovL1, err := reader.Overview(tCtx, m.VikingURI); err == nil && strings.TrimSpace(ovL1) != "" {
					l1 = strings.TrimSpace(ovL1)
				}
				cancel()
			}
		}
	}

	l2 := m.BodyText
	switch requestedTier {
	case "l0":
		if l0 == "" {
			l0 = truncateUTF8(l2, min(remaining, 240))
		}
		if len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l0, remaining), "l0", l0, l1, true, true
	case "l1":
		if l1 != "" && len(l1) <= remaining {
			return l1, "l1", l0, l1, false, true
		}
		if l0 != "" && len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l1, remaining), "l1", l0, l1, true, true
	case "l2":
		if len(l2) <= remaining {
			return l2, "l2", l0, l1, false, true
		}
		if remaining < 128 {
			return "", "", l0, l1, false, false
		}
		return truncateUTF8(l2, remaining), "l2", l0, l1, true, true
	default: // auto: L2 -> L1 -> L0
		// Не-pinned документ не должен единолично сжирать >40% общего бюджета (кроме первого элемента),
		// если доступен компактный L1/L0.
		softCap := remaining
		if !isPinned && existingCount > 0 && maxBytes > 2048 {
			if cap40 := (maxBytes * 2) / 5; cap40 < softCap {
				softCap = cap40
			}
		}
		if len(l2) <= softCap {
			return l2, "l2", l0, l1, false, true
		}
		if l1 != "" && len(l1) <= remaining {
			return l1, "l1", l0, l1, false, true
		}
		if l0 != "" && len(l0) <= remaining {
			return l0, "l0", l0, l1, false, true
		}
		if isPinned && remaining >= 128 {
			return truncateUTF8(l2, remaining), "l2", l0, l1, true, true
		}
		if remaining >= 128 && l0 != "" {
			return truncateUTF8(l0, remaining), "l0", l0, l1, true, true
		}
		return "", "", l0, l1, false, false
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "\n\n... (truncated to context budget)\n"
	limit := maxBytes - len(suffix)
	withSuffix := true
	if limit <= 0 {
		limit = maxBytes
		withSuffix = false
	}
	if limit > len(s) {
		limit = len(s)
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	if withSuffix {
		return s[:limit] + suffix
	}
	return s[:limit]
}

type archC1L1DTO struct {
	System          string   `json:"system"`
	ExternalActors  []string `json:"external_actors"`
	ExternalSystems []string `json:"external_systems"`
}

type archManifestL1DTO struct {
	RepoID      string               `json:"repo_id"`
	DisplayName string               `json:"display_name"`
	Kind        string               `json:"kind"`
	Stack       string               `json:"stack"`
	C1          archC1L1DTO          `json:"c1"`
	Containers  []archContainerL1DTO `json:"containers"`
	Components  []archComponentL1DTO `json:"components"`
	Exposes     []archExposeL1DTO    `json:"exposes"`
	DependsOn   []archPinL1DTO       `json:"depends_on"`
}

type archContainerL1DTO struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Stack       string            `json:"stack"`
	Description string            `json:"description"`
	Exposes     []archExposeL1DTO `json:"exposes"`
	DependsOn   []archPinL1DTO    `json:"depends_on"`
}

type archExposeL1DTO struct {
	Slug string `json:"slug"`
	Kind string `json:"kind"`
}

type archPinL1DTO struct {
	ProviderRepoID string `json:"provider_repo_id"`
	ContractSlug   string `json:"contract_slug"`
}

type archComponentL1DTO struct {
	ID             string   `json:"id"`
	Description    string   `json:"description"`
	Packages       []string `json:"packages"`
	AllowedImports []string `json:"allowed_imports"`
	StdlibOnly     bool     `json:"stdlib_only"`
}

// materialRepoName возвращает имя репозитория, которому принадлежит материал,
// или "" для общих/нескоупированных материалов.
func materialRepoName(m store.MaterialRecord) string {
	if m.Provenance != nil {
		for _, key := range []string{"repo_name", "repo_id"} {
			if raw, ok := m.Provenance[key]; ok {
				if s, ok := raw.(string); ok {
					if trimmed := strings.TrimSpace(s); trimmed != "" {
						return trimmed
					}
				}
			}
		}
	}
	const repoPrefix = "viking://resources/repos/"
	if after, ok := strings.CutPrefix(m.VikingURI, repoPrefix); ok {
		rest := after
		if idx := strings.IndexByte(rest, '/'); idx > 0 {
			return strings.TrimSpace(rest[:idx])
		}
		if trimmed := strings.TrimSpace(rest); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// materialMatchesRepo проверяет, допустим ли материал в скоупе указанного repoName.
// При пустом repoName допускаются все материалы; при заданном repoName допускаются
// материалы этого репозитория и общие материалы без привязки к чужому репозиторию.
func materialMatchesRepo(m store.MaterialRecord, repoName string) bool {
	want := strings.TrimSpace(repoName)
	if want == "" {
		return true
	}
	owner := materialRepoName(m)
	if owner == "" {
		return true
	}
	return strings.EqualFold(owner, want)
}

func buildC4L1ArchitectureOverview(ctx context.Context, repo store.Repository, repoName string) string {
	if repo == nil {
		return ""
	}
	repos, err := repo.ListRepositories(ctx)
	if err != nil || len(repos) == 0 {
		return ""
	}
	sortedRepos := append([]store.RepositoryRecord(nil), repos...)
	sort.Slice(sortedRepos, func(i, j int) bool {
		return strings.ToLower(strings.TrimSpace(sortedRepos[i].RepoID)) < strings.ToLower(strings.TrimSpace(sortedRepos[j].RepoID))
	})

	scopedRepo := strings.TrimSpace(repoName)
	neighborRepos := make(map[string]bool)
	if scopedRepo != "" {
		for _, rec := range sortedRepos {
			rid := strings.TrimSpace(rec.RepoID)
			if rid == "" {
				continue
			}
			deps, _ := repo.ListRepoDependencies(ctx, rid)
			if strings.EqualFold(rid, scopedRepo) {
				for _, d := range deps {
					if p := strings.ToLower(strings.TrimSpace(d.ProviderRepoID)); p != "" {
						neighborRepos[p] = true
					}
				}
			} else {
				for _, d := range deps {
					if strings.EqualFold(strings.TrimSpace(d.ProviderRepoID), scopedRepo) {
						neighborRepos[strings.ToLower(rid)] = true
						break
					}
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString("C4 L1 Architecture:")
	wroteAny := false
	for _, rec := range sortedRepos {
		repoID := strings.TrimSpace(rec.RepoID)
		if repoID == "" {
			continue
		}
		isTarget := scopedRepo == "" || strings.EqualFold(repoID, scopedRepo)
		isNeighbor := scopedRepo != "" && !isTarget && neighborRepos[strings.ToLower(repoID)]
		if scopedRepo != "" && !isTarget && !isNeighbor {
			continue
		}
		wroteAny = true
		meta := formatArchKindStack(rec.Kind, rec.Stack)
		if meta != "" {
			fmt.Fprintf(&b, "\nRepo: %s (%s)", repoID, meta)
		} else {
			fmt.Fprintf(&b, "\nRepo: %s", repoID)
		}
		if isNeighbor {
			continue
		}

		var manifest archManifestL1DTO
		hasManifest := len(rec.ArchitectureJSON) > 0 && json.Unmarshal(rec.ArchitectureJSON, &manifest) == nil

		storeDeps, _ := repo.ListRepoDependencies(ctx, repoID)
		driftMap := make(map[string]bool, len(storeDeps))
		for _, d := range storeDeps {
			key := strings.ToLower(strings.TrimSpace(d.ProviderRepoID)) + "\x00" + strings.TrimSpace(d.ContractSlug)
			if d.Drifted {
				driftMap[key] = true
			}
		}

		if hasManifest {
			if c1Line := formatArchC1Context(manifest.C1); c1Line != "" {
				fmt.Fprintf(&b, "\n%s", c1Line)
			}
			if repoExposes := formatArchExposes(manifest.Exposes); len(repoExposes) > 0 {
				fmt.Fprintf(&b, "\nExposes: [%s]", strings.Join(repoExposes, ", "))
			}
			if len(manifest.Containers) > 0 {
				containers := append([]archContainerL1DTO(nil), manifest.Containers...)
				sort.Slice(containers, func(i, j int) bool {
					return strings.TrimSpace(containers[i].ID) < strings.TrimSpace(containers[j].ID)
				})
				b.WriteString("\nC2 Containers:")
				for _, c2 := range containers {
					id := strings.TrimSpace(c2.ID)
					if id == "" {
						continue
					}
					cMeta := formatArchKindStack(c2.Kind, c2.Stack)
					if cMeta != "" {
						fmt.Fprintf(&b, "\n- %s (%s)", id, cMeta)
					} else {
						fmt.Fprintf(&b, "\n- %s", id)
					}
					if exposes := formatArchExposes(c2.Exposes); len(exposes) > 0 {
						fmt.Fprintf(&b, " exposes=[%s]", strings.Join(exposes, ", "))
					}
					if pins := formatArchPins(c2.DependsOn, driftMap); len(pins) > 0 {
						fmt.Fprintf(&b, " depends_on=[%s]", strings.Join(pins, ", "))
					}
					if desc := strings.TrimSpace(c2.Description); desc != "" {
						fmt.Fprintf(&b, " -- %s", desc)
					}
				}
			}
		}

		if depLabels := formatStoreRepoDeps(storeDeps, manifest.DependsOn, driftMap); len(depLabels) > 0 {
			fmt.Fprintf(&b, "\nDependsOn: [%s]", strings.Join(depLabels, ", "))
		}

		if hasManifest && len(manifest.Components) > 0 {
			components := append([]archComponentL1DTO(nil), manifest.Components...)
			sort.Slice(components, func(i, j int) bool {
				return strings.TrimSpace(components[i].ID) < strings.TrimSpace(components[j].ID)
			})
			b.WriteString("\nC3 Components:")
			for _, c3 := range components {
				id := strings.TrimSpace(c3.ID)
				if id == "" {
					continue
				}
				pkgs := sortedUniqueArchStrings(c3.Packages)
				allowed := sortedUniqueArchStrings(c3.AllowedImports)
				fmt.Fprintf(&b, "\n- %s: pkgs=[%s] allowed=[%s]", id, strings.Join(pkgs, ", "), strings.Join(allowed, ", "))
				if c3.StdlibOnly {
					b.WriteString(" stdlib_only")
				}
				if desc := strings.TrimSpace(c3.Description); desc != "" {
					fmt.Fprintf(&b, " -- %s", desc)
				}
			}
		}
	}
	if !wroteAny {
		return ""
	}
	return b.String()
}

func formatArchC1Context(c1 archC1L1DTO) string {
	var parts []string
	if sys := strings.TrimSpace(c1.System); sys != "" {
		parts = append(parts, "system="+sys)
	}
	if actors := sortedUniqueArchStrings(c1.ExternalActors); len(actors) > 0 {
		parts = append(parts, fmt.Sprintf("actors=[%s]", strings.Join(actors, ", ")))
	}
	if ext := sortedUniqueArchStrings(c1.ExternalSystems); len(ext) > 0 {
		parts = append(parts, fmt.Sprintf("external_systems=[%s]", strings.Join(ext, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return "C1 Context: " + strings.Join(parts, " ")
}

func formatArchKindStack(kind, stack string) string {
	k := strings.TrimSpace(kind)
	s := strings.TrimSpace(stack)
	switch {
	case k != "" && s != "":
		return k + "/" + s
	case k != "":
		return k
	case s != "":
		return s
	default:
		return ""
	}
}

func sortedUniqueArchStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func formatArchExposes(exposes []archExposeL1DTO) []string {
	if len(exposes) == 0 {
		return nil
	}
	cp := append([]archExposeL1DTO(nil), exposes...)
	sort.Slice(cp, func(i, j int) bool {
		si, sj := strings.TrimSpace(cp[i].Slug), strings.TrimSpace(cp[j].Slug)
		if si != sj {
			return si < sj
		}
		return strings.TrimSpace(cp[i].Kind) < strings.TrimSpace(cp[j].Kind)
	})
	seen := make(map[string]struct{}, len(cp))
	out := make([]string, 0, len(cp))
	for _, ex := range cp {
		slug := strings.TrimSpace(ex.Slug)
		if slug == "" {
			continue
		}
		kind := strings.TrimSpace(ex.Kind)
		label := slug
		if kind != "" {
			label = fmt.Sprintf("%s (%s)", slug, kind)
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return out
}

func formatArchPins(pins []archPinL1DTO, driftMap map[string]bool) []string {
	if len(pins) == 0 {
		return nil
	}
	cp := append([]archPinL1DTO(nil), pins...)
	sort.Slice(cp, func(i, j int) bool {
		pi := strings.ToLower(strings.TrimSpace(cp[i].ProviderRepoID))
		pj := strings.ToLower(strings.TrimSpace(cp[j].ProviderRepoID))
		if pi != pj {
			return pi < pj
		}
		return strings.TrimSpace(cp[i].ContractSlug) < strings.TrimSpace(cp[j].ContractSlug)
	})
	seen := make(map[string]struct{}, len(cp))
	out := make([]string, 0, len(cp))
	for _, p := range cp {
		prov := strings.ToLower(strings.TrimSpace(p.ProviderRepoID))
		slug := strings.TrimSpace(p.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		key := prov + "\x00" + slug
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		label := prov + ":" + slug
		if driftMap[key] {
			label += " [DRIFT]"
		}
		out = append(out, label)
	}
	return out
}

func formatStoreRepoDeps(storeDeps []store.RepoDependency, manifestDeps []archPinL1DTO, driftMap map[string]bool) []string {
	type depItem struct {
		prov    string
		slug    string
		drifted bool
	}
	byKey := make(map[string]depItem, len(storeDeps)+len(manifestDeps))
	for _, d := range manifestDeps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		key := prov + "\x00" + slug
		byKey[key] = depItem{prov: prov, slug: slug, drifted: driftMap[key]}
	}
	for _, d := range storeDeps {
		prov := strings.ToLower(strings.TrimSpace(d.ProviderRepoID))
		slug := strings.TrimSpace(d.ContractSlug)
		if prov == "" || slug == "" {
			continue
		}
		key := prov + "\x00" + slug
		byKey[key] = depItem{prov: prov, slug: slug, drifted: d.Drifted || driftMap[key]}
	}
	if len(byKey) == 0 {
		return nil
	}
	items := make([]depItem, 0, len(byKey))
	for _, it := range byKey {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].prov != items[j].prov {
			return items[i].prov < items[j].prov
		}
		return items[i].slug < items[j].slug
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		label := it.prov + ":" + it.slug
		if it.drifted {
			label += " [DRIFT]"
		}
		out = append(out, label)
	}
	return out
}
