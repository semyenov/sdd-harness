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
	WebURL        string                `json:"web_url,omitempty"`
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

type packAssembler struct {
	ctx             context.Context
	repo            store.Repository
	ov              openviking.Publisher
	req             Request
	opts            packOptions
	idx             *materialIndex
	out             *Response
	seen            map[string]bool
	relationAnchors []string
}

type rrfCandidate struct {
	mat    store.MaterialRecord
	score  float64
	hasFTS bool
	hasSem bool
}

// Assemble объединяет закрепленные URI, активные командные решения, 1-hop связи Relations,
// параллельный Postgres FTS + OpenViking semantic (RRF) с прогрессивной деградацией L2 -> L1 -> L0.
func Assemble(ctx context.Context, repo store.Repository, ov openviking.Publisher, req Request) (*Response, error) {
	opts := normalizePackOptions(req)
	resolved, err := resolveTaskAndSpec(ctx, repo, &req, opts.repoName)
	if err != nil {
		return nil, err
	}
	idx, err := buildMaterialIndex(ctx, repo, req.ProjectID, opts.repoName)
	if err != nil {
		return nil, err
	}

	a := &packAssembler{
		ctx:  ctx,
		repo: repo,
		ov:   ov,
		req:  req,
		opts: opts,
		idx:  idx,
		out: &Response{
			Spec:       resolved.spec,
			Materials:  make([]MaterialItem, 0),
			TierCounts: make(map[string]int),
		},
		seen: make(map[string]bool),
	}
	if resolved.specURI != "" {
		a.seen[resolved.specURI] = true
		a.relationAnchors = append(a.relationAnchors, resolved.specURI)
	}

	a.addPinnedMaterials(resolved.taskPinnedMaterials, resolved.combinedPinnedURIs)
	query := strings.TrimSpace(a.req.Query)
	if query == "" && a.out.Spec != nil {
		query = strings.TrimSpace(a.out.Spec.Slug + " " + a.out.Spec.Title)
	}
	a.addTeamDecisions(query)
	a.expandRelations()
	a.addHybridSearchMaterials(query)
	a.applyArchitectureAndBudget()
	a.attachRelevantADRs(query)

	if len(a.out.Materials) > 2 {
		a.out.Materials = OrderUShaped(a.out.Materials)
	}
	if len(a.out.TierCounts) == 0 {
		a.out.TierCounts = nil
	}
	return a.out, nil
}

func (a *packAssembler) tryAdd(m store.MaterialRecord, reason string, score float64, requestedTier string, isPinned, historicalPin bool) bool {
	if len(a.out.Materials) >= a.opts.limit || a.seen[m.VikingURI] {
		return false
	}
	remaining := a.opts.maxBytes - a.out.TotalBytes
	if remaining <= 0 {
		return false
	}
	body, actualTier, l0, l1, truncated, ok := selectTieredBody(
		a.ctx, m, a.ov, requestedTier, remaining, a.opts.maxBytes, len(a.out.Materials), isPinned, historicalPin,
	)
	if !ok {
		return false
	}
	a.seen[m.VikingURI] = true
	a.out.Materials = append(a.out.Materials, MaterialItem{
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
	})
	a.out.TotalBytes += len(body)
	a.out.TierCounts[actualTier]++
	return true
}

func (a *packAssembler) addPinnedMaterials(taskPinned []store.PinnedMaterial, pinnedURIs []string) {
	for _, pin := range taskPinned {
		m, ok := a.idx.allByID[pin.ID]
		if !ok {
			continue
		}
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
		if a.tryAdd(pinned, "pinned", 100.0, a.opts.tierMode, true, historicalPin) {
			a.relationAnchors = append(a.relationAnchors, pinned.VikingURI)
		}
	}
	for _, u := range pinnedURIs {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if m, ok := a.idx.byURI[u]; ok {
			if a.tryAdd(m, "pinned", 100.0, a.opts.tierMode, true, false) {
				a.relationAnchors = append(a.relationAnchors, m.VikingURI)
			}
			continue
		}
		prefix := strings.TrimRight(u, "/") + "/"
		var matched []store.MaterialRecord
		for _, m := range a.idx.byURI {
			if strings.HasPrefix(m.VikingURI, prefix) {
				matched = append(matched, m)
			}
		}
		sortMaterialsDeterministic(matched)
		for _, m := range matched {
			a.tryAdd(m, "pinned", 100.0, a.opts.tierMode, true, false)
		}
	}
}

func (a *packAssembler) addTeamDecisions(query string) {
	if !a.opts.includeTeam || query != "" {
		return
	}
	teamCap := min(3, a.opts.limit)
	addedTeam := 0
	for _, m := range a.idx.teamDecisions {
		if addedTeam >= teamCap {
			break
		}
		if a.tryAdd(m, "team_decision", 50.0, a.opts.tierMode, false, false) {
			addedTeam++
		}
	}
}

func (a *packAssembler) expandRelations() {
	if !a.opts.includeRelations || a.ov == nil || len(a.relationAnchors) == 0 || len(a.out.Materials) >= a.opts.limit {
		return
	}
	relMgr, ok := a.ov.(openviking.RelationManager)
	if !ok {
		return
	}
	relTier := a.opts.tierMode
	if relTier == "auto" {
		relTier = "l1"
	}
	addedRel := 0
	for _, anchor := range a.relationAnchors {
		if addedRel >= 2 || len(a.out.Materials) >= a.opts.limit {
			break
		}
		relCtx, cancel := context.WithTimeout(a.ctx, tierLookupTimeout)
		rels, err := relMgr.Relations(relCtx, anchor)
		cancel()
		if err != nil {
			continue
		}
		for _, r := range rels {
			if addedRel >= 2 || len(a.out.Materials) >= a.opts.limit {
				break
			}
			if m, ok := a.idx.byURI[strings.TrimSpace(r.URI)]; ok {
				if a.tryAdd(m, "related", 30.0, relTier, false, false) {
					addedRel++
					a.out.RelationsUsed = true
				}
			}
		}
	}
}

func hasNonEmptyTargetURIs(uris []string) bool {
	for _, u := range uris {
		if strings.Trim(u, " ") != "" {
			return true
		}
	}
	return false
}

func (a *packAssembler) effectiveTargetURIs() ([]string, []string) {
	findTargets := a.req.TargetURIs
	if strings.TrimSpace(a.req.ProjectID) != "" {
		findTargets = ProjectScopedTargetURIs(a.req.ProjectID, a.req.TargetURIs)
	}
	if !hasNonEmptyTargetURIs(a.req.TargetURIs) {
		return findTargets, nil
	}
	return findTargets, findTargets
}

func (a *packAssembler) fetchRetrievalHits(query string, targetURIs []string) ([]store.SearchHit, []openviking.SemanticHit, bool) {
	var (
		wg      sync.WaitGroup
		ftsHits []store.SearchHit
		semHits []openviking.SemanticHit
		semOK   bool
	)
	wg.Go(func() {
		if hits, err := a.repo.SearchMaterials(a.ctx, store.SearchQuery{
			Query: query,
			Limit: a.opts.limit * 2,
		}); err == nil {
			ftsHits = hits
		}
	})
	if a.ov != nil {
		if scoped, ok := a.ov.(openviking.ScopedSearcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(a.ctx, semanticTimeout)
				defer cancel()
				hits, err := scoped.FindScoped(semCtx, query, openviking.FindOptions{
					TargetURIs:     targetURIs,
					Limit:          a.opts.limit * 2,
					ScoreThreshold: a.opts.scoreThreshold,
				})
				if err == nil {
					semHits = hits
					semOK = true
				}
			})
		} else if searcher, ok := a.ov.(openviking.Searcher); ok {
			wg.Go(func() {
				semCtx, cancel := context.WithTimeout(a.ctx, semanticTimeout)
				defer cancel()
				hits, err := searcher.Find(semCtx, query, a.opts.limit*2)
				if err == nil {
					semHits = hits
					semOK = true
				}
			})
		}
	}
	wg.Wait()
	return ftsHits, semHits, semOK
}

func (a *packAssembler) addHybridSearchMaterials(query string) {
	if query == "" || len(a.out.Materials) >= a.opts.limit {
		return
	}
	findTargets, filterTargets := a.effectiveTargetURIs()
	ftsHits, semHits, semOK := a.fetchRetrievalHits(query, findTargets)
	if semOK {
		a.out.SemanticUsed = true
	}

	candidates := make(map[string]*rrfCandidate)
	addCandidate := func(m store.MaterialRecord, rank int, isSem bool) {
		if !matchesTargetURIs(m.VikingURI, filterTargets) {
			return
		}
		c, exists := candidates[m.VikingURI]
		if !exists {
			c = &rrfCandidate{mat: m}
			candidates[m.VikingURI] = c
		}
		if (isSem && c.hasSem) || (!isSem && c.hasFTS) {
			return
		}
		c.score += 1.0 / float64(60+rank+1)
		if isSem {
			c.hasSem = true
		} else {
			c.hasFTS = true
		}
	}

	for rank, h := range ftsHits {
		if m, ok := a.idx.byID[h.MaterialID]; ok {
			addCandidate(m, rank, false)
		} else if m, ok := a.idx.byURI[h.VikingURI]; ok {
			addCandidate(m, rank, false)
		}
	}
	for rank, h := range semHits {
		if m, ok := resolveSemanticHitMaterial(h, a.opts.scoreThreshold, a.idx.byURI, a.idx.byDir); ok {
			addCandidate(m, rank, true)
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
	rankedCandidates := FilterAndRankCandidates(packCandidates, a.req.Phase, a.req.PathScopes, time.Now().UTC())
	for _, rc := range rankedCandidates {
		c, ok := candidates[rc.URI]
		if !ok {
			continue
		}
		reason := classifyRetrievalReason(c.hasFTS, c.hasSem)
		a.tryAdd(c.mat, reason, rc.FinalScore, a.opts.tierMode, false, false)
	}
}

func (a *packAssembler) applyArchitectureAndBudget() {
	archOverview := buildC4L1ArchitectureOverview(a.ctx, a.repo, a.req.ProjectID, a.opts.repoName)
	useLayeredBudget := strings.TrimSpace(a.req.ProjectID) != "" || strings.TrimSpace(a.req.Phase) != ""
	if useLayeredBudget {
		var l0, l1, l2, l3 []MaterialItem
		for _, it := range a.out.Materials {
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
		layered := ApplyLayeredBudget(a.opts.maxBytes, archOverview, l0, l1, l2, l3)
		a.out.ArchitectureOverview = layered.ArchitectureOverview
		rebuilt := make([]MaterialItem, 0, len(layered.L0)+len(layered.L1)+len(layered.L2)+len(layered.L3))
		rebuilt = append(rebuilt, layered.L0...)
		rebuilt = append(rebuilt, layered.L1...)
		rebuilt = append(rebuilt, layered.L2...)
		rebuilt = append(rebuilt, layered.L3...)
		if len(rebuilt) > a.opts.limit {
			rebuilt = rebuilt[:a.opts.limit]
		}
		a.out.Materials = rebuilt
		a.out.TotalBytes = len(a.out.ArchitectureOverview)
		a.out.TierCounts = make(map[string]int)
		for _, it := range a.out.Materials {
			a.out.TotalBytes += len(it.BodyText)
			if it.Tier != "" {
				a.out.TierCounts[it.Tier]++
			}
		}
		return
	}
	if archOverview == "" {
		return
	}
	remaining := a.opts.maxBytes - a.out.TotalBytes
	if remaining >= 64 {
		if len(archOverview) > remaining {
			archOverview = truncateUTF8(archOverview, remaining)
		}
		a.out.ArchitectureOverview = archOverview
		a.out.TotalBytes += len(archOverview)
	}
}

func (a *packAssembler) attachRelevantADRs(query string) {
	adrStore, ok := a.repo.(store.ADRStore)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(a.req.ProjectID)
	ticketKey := strings.TrimSpace(a.req.TicketKey)
	if (ticketKey == "" || projectID == "") && strings.TrimSpace(a.req.TaskID) != "" {
		if taskRec, tErr := a.repo.GetTask(a.ctx, strings.TrimSpace(a.req.TaskID)); tErr == nil && taskRec != nil {
			if ticketKey == "" {
				ticketKey = strings.TrimSpace(taskRec.TicketKey)
			}
			if projectID == "" {
				projectID = strings.TrimSpace(taskRec.ProjectKey)
			}
		}
	}
	if projectID == "" && a.opts.repoName == "" && ticketKey == "" && strings.TrimSpace(a.req.C4Ref) == "" && len(a.req.C4Refs) == 0 {
		return
	}
	adrs := selectRelevantADRs(a.ctx, adrStore, projectID, a.opts.repoName, ticketKey, a.req.C4Ref, a.req.C4Refs, a.out.Spec, query, 5)
	bounded, addedBytes := boundADRsToBudget(adrs, a.opts.maxBytes-a.out.TotalBytes)
	if len(bounded) > 0 {
		a.out.ADRs = bounded
		a.out.TotalBytes += addedBytes
	}
}

func boundADRsToBudget(adrs []contracts.ADR, remaining int) ([]contracts.ADR, int) {
	if len(adrs) == 0 || remaining <= 0 {
		return nil, 0
	}
	bounded := make([]contracts.ADR, 0, len(adrs))
	addedBytes := 0
	for _, adr := range adrs {
		if remaining <= 0 {
			break
		}
		titleLen := len(adr.Title)
		if titleLen > remaining {
			continue
		}
		bodyBudget := remaining - titleLen
		if len(adr.BodyMD) > bodyBudget {
			if bodyBudget < minLayeredTruncateBytes {
				continue
			}
			adr.BodyMD = truncateUTF8(adr.BodyMD, bodyBudget)
		}
		adrBytes := titleLen + len(adr.BodyMD)
		bounded = append(bounded, adr)
		addedBytes += adrBytes
		remaining -= adrBytes
	}
	return bounded, addedBytes
}

func classifyRetrievalReason(hasFTS, hasSem bool) string {
	switch {
	case hasFTS && hasSem:
		return "hybrid"
	case hasSem:
		return "semantic"
	default:
		return "fts"
	}
}

func resolveSemanticHitMaterial(
	h openviking.SemanticHit,
	scoreThreshold float64,
	byURI map[string]store.MaterialRecord,
	byDir map[string][]store.MaterialRecord,
) (store.MaterialRecord, bool) {
	uri := strings.TrimSpace(h.URI)
	if uri == "" {
		return store.MaterialRecord{}, false
	}
	if !h.Degraded && h.Score > 0 && h.Score < scoreThreshold {
		return store.MaterialRecord{}, false
	}
	if m, ok := byURI[uri]; ok {
		return m, true
	}
	base := path.Base(uri)
	if strings.HasPrefix(base, ".") {
		if children := byDir[strings.TrimSuffix(uri, base)]; len(children) > 0 {
			return children[0], true
		}
		if children := byDir[path.Dir(uri)+"/"]; len(children) > 0 {
			return children[0], true
		}
	}
	return store.MaterialRecord{}, false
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
