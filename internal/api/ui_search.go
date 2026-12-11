package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	uiSearchSemanticTimeout  = 300 * time.Millisecond
	uiSearchSemanticMinRunes = 3
)

// UISearchInput описывает параметры запроса GET /api/v1/ui/search.
type UISearchInput struct {
	Query string `query:"q" doc:"Поисковый запрос для глобальной палитры Cmd+K"`
	Limit int    `query:"limit" doc:"Максимум элементов в каждой категории (1..10, по умолчанию 5)"`
	Mode  string `query:"mode" doc:"Режим поиска: all (по умолчанию), exact или semantic"`
	Repo  string `query:"repo" doc:"Фильтр активного репозитория или проекта (org/repo или project:<ns>)"`
}

// UISearchItem представляет компактный элемент результата для палитры Cmd+K.
type UISearchItem struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Subtitle  string  `json:"subtitle,omitempty"`
	Meta      string  `json:"meta"`
	Href      string  `json:"href"`
	MatchType string  `json:"match_type,omitempty"`
	Score     float64 `json:"score,omitempty"`
	URI       string  `json:"uri,omitempty"`
}

// UISearchGroup объединяет результаты поиска по категории сущностей.
type UISearchGroup struct {
	Key   string         `json:"key"`
	Label string         `json:"label"`
	Items []UISearchItem `json:"items"`
}

// UISearchBody содержит нормализованный запрос, приоритетный элемент входящих и группы результатов.
type UISearchBody struct {
	Query         string          `json:"query"`
	NextInboxItem *UISearchItem   `json:"next_inbox_item,omitempty"`
	Groups        []UISearchGroup `json:"groups"`
	Degraded      bool            `json:"degraded,omitempty"`
	Warnings      []string        `json:"warnings,omitempty"`
}

// UISearchOutput описывает HTTP-ответ GET /api/v1/ui/search с Cache-Control: no-store.
type UISearchOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         UISearchBody
}

func actionPageStatusLabel(status string) string {
	switch status {
	case store.ActionPageStatusAnswered:
		return "Отвечен"
	case store.ActionPageStatusClosed:
		return "Закрыт"
	default:
		return "Открыт"
	}
}

func actionPageUpdatedAt(p store.ActionPage) time.Time {
	updatedAt := p.CreatedAt
	if p.Status == store.ActionPageStatusAnswered && p.Response != nil && !p.Response.RespondedAt.IsZero() {
		updatedAt = p.Response.RespondedAt
	} else if p.Status == store.ActionPageStatusClosed && p.ClosedAt != nil && !p.ClosedAt.IsZero() {
		updatedAt = *p.ClosedAt
	}
	return updatedAt
}

func registerUISearchRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "ui-global-search",
		Method:      http.MethodGet,
		Path:        "/api/v1/ui/search",
		Summary:     "Global ACL-aware search for the SSR Cmd+K command palette",
	}, func(ctx context.Context, in *UISearchInput) (*UISearchOutput, error) {
		return handleUISearch(ctx, deps, in)
	})
}

func normalizeUISearchParams(in *UISearchInput) (query string, limit int, mode string, err error) {
	query = strings.TrimSpace(in.Query)
	if runes := []rune(query); len(runes) > 120 {
		query = string(runes[:120])
	}
	limit = in.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 10 {
		limit = 10
	}
	mode = strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "all"
	}
	if mode != "all" && mode != "exact" && mode != "semantic" {
		return "", 0, "", huma.Error400BadRequest("invalid search mode: expected all, exact, or semantic")
	}
	return query, limit, mode, nil
}

func resolveNextInboxSearchItem(ctx context.Context, deps Dependencies, actor *store.Actor, scopeResolver *repoScopeResolver, activeScope string) (*UISearchItem, error) {
	inboxLimit := 1
	if scopeResolver != nil {
		inboxLimit = 100
	}
	inboxItems, err := buildUnifiedInbox(ctx, deps.Repo, actor, "mine", "", "", "", inboxLimit)
	if err != nil {
		return nil, huma.Error500InternalServerError("failed to load inbox")
	}
	if scopeResolver != nil {
		filtered := make([]InboxItem, 0, 1)
		for _, it := range inboxItems {
			if scopeResolver.MatchesInboxItem(it, activeScope) {
				filtered = append(filtered, it)
				break
			}
		}
		inboxItems = filtered
	}
	if len(inboxItems) == 0 {
		return nil, nil
	}
	first := inboxItems[0]
	title := strings.TrimSpace(first.Title)
	if title == "" {
		title = first.ID
	}
	metaParts := make([]string, 0, 2)
	if gl := gateLevelLabel(first.GateLevel); gl != "" {
		metaParts = append(metaParts, gl)
	}
	if tl := strings.TrimSpace(first.TaskLabel); tl != "" {
		metaParts = append(metaParts, tl)
	}
	if len(metaParts) == 0 && strings.TrimSpace(first.URLPath) != "" {
		metaParts = append(metaParts, first.URLPath)
	}
	return &UISearchItem{
		ID:    first.ID,
		Title: title,
		Meta:  strings.Join(metaParts, " / "),
		Href:  first.URLPath,
	}, nil
}

func handleUISearch(ctx context.Context, deps Dependencies, in *UISearchInput) (*UISearchOutput, error) {
	// Аутентификация строго до чтения любых данных из хранилища.
	actor := actorFromCtx(ctx)
	if actor == nil || !actor.Active {
		return nil, huma.Error401Unauthorized("unauthorized")
	}

	query, limit, mode, err := normalizeUISearchParams(in)
	if err != nil {
		return nil, err
	}

	out := &UISearchOutput{
		CacheControl: "no-store",
		Body: UISearchBody{
			Query:  query,
			Groups: []UISearchGroup{},
		},
	}

	activeScope := activeRepoFromCtx(ctx)
	if strings.TrimSpace(in.Repo) != "" {
		activeScope = normalizeRepoFilter(in.Repo)
	}
	var scopeResolver *repoScopeResolver
	if activeScope != "" {
		scopeResolver = newRepoScopeResolver(ctx, deps.Repo)
	}

	// Вычисляем самый приоритетный открытый элемент входящих (L3 -> L2 -> L1) с учетом ACL и активного scope.
	nextItem, err := resolveNextInboxSearchItem(ctx, deps, actor, scopeResolver, activeScope)
	if err != nil {
		return nil, err
	}
	out.Body.NextInboxItem = nextItem

	if query == "" {
		return out, nil
	}

	wantExact := mode == "all" || mode == "exact"
	wantSemantic := (mode == "all" || mode == "semantic") && len([]rune(query)) >= uiSearchSemanticMinRunes

	// Запускаем семантический поиск OpenViking параллельно с точным поиском PostgreSQL в пределах бюджета 300ms.
	var (
		semanticWG      sync.WaitGroup
		semanticHits    []openviking.SemanticHit
		semanticDegrade bool
		semanticWarning string
	)
	if wantSemantic {
		if deps.OV == nil {
			if mode == "semantic" {
				semanticDegrade = true
				semanticWarning = "semantic search unavailable"
			}
		} else {
			scoped, isScoped := deps.OV.(openviking.ScopedSearcher)
			searcher, isSearcher := deps.OV.(openviking.Searcher)
			if !isScoped && !isSearcher {
				if mode == "semantic" {
					semanticDegrade = true
					semanticWarning = "semantic search unavailable"
				}
			} else {
				semanticWG.Go(func() {
					ovCtx, cancel := context.WithTimeout(ctx, uiSearchSemanticTimeout)
					defer cancel()
					var hits []openviking.SemanticHit
					var ovErr error
					if isScoped {
						hits, ovErr = scoped.FindScoped(ovCtx, query, openviking.FindOptions{
							TargetURIs: []string{"viking://resources"},
							Limit:      limit * 2,
						})
					} else {
						hits, ovErr = searcher.Find(ovCtx, query, limit*2)
					}
					if ovErr != nil {
						semanticDegrade = true
						if errors.Is(ovErr, context.DeadlineExceeded) || errors.Is(ovCtx.Err(), context.DeadlineExceeded) {
							semanticWarning = "semantic search timed out"
						} else {
							semanticWarning = "semantic search unavailable"
						}
						return
					}
					semanticHits = hits
				})
			}
		}
	}

	needle := strings.ToLower(query)
	isAdmin := actor.Role == contracts.RoleAdmin

	var (
		specs         []store.SpecRecord
		activeMats    []store.MaterialRecord
		activeMatByID map[string]store.MaterialRecord
	)

	if wantExact {
		// 1. Страницы действий (ACL и фильтрация Query выполняются в слое хранилища до LIMIT).
		pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			Query:         query,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list action pages")
		}
		// Отдельно загружаем открытые ACL-видимые страницы согласования предложений, чтобы не терять ссылки при фильтрации Query.
		proposalDecisionPages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			Status:        store.ActionPageStatusOpen,
			Kind:          store.ActionPageKindProposalApprove,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list proposal decision pages")
		}
		openProposalPages := make(map[string]string, len(proposalDecisionPages))
		for _, p := range proposalDecisionPages {
			if p.TargetID != "" {
				openProposalPages[p.TargetID] = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p)
			}
		}
		sort.Slice(pages, func(i, j int) bool {
			openI := pages[i].Status == store.ActionPageStatusOpen
			openJ := pages[j].Status == store.ActionPageStatusOpen
			if openI != openJ {
				return openI
			}
			uI := actionPageUpdatedAt(pages[i])
			uJ := actionPageUpdatedAt(pages[j])
			if !uI.Equal(uJ) {
				return uI.After(uJ)
			}
			return pages[i].ID > pages[j].ID
		})
		pageItems := make([]UISearchItem, 0, limit)
		for _, p := range pages {
			if len(pageItems) >= limit {
				break
			}
			if scopeResolver != nil && !scopeResolver.MatchesActionPage(p, activeScope) {
				continue
			}
			if !matchesLiteralQuery(needle, p.Title, p.ID, p.RequirementRef, p.VersionRef, p.TaskID, p.Kind) {
				continue
			}
			title := strings.TrimSpace(p.Title)
			if title == "" {
				title = p.ID
			}
			metaParts := make([]string, 0, 2)
			metaParts = append(metaParts, actionPageStatusLabel(p.Status))
			if g := strings.TrimSpace(p.GateLevel); g != "" {
				metaParts = append(metaParts, g)
			}
			pageItems = append(pageItems, UISearchItem{
				ID:        p.ID,
				Title:     title,
				Meta:      strings.Join(metaParts, " / "),
				Href:      resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p),
				MatchType: "exact",
			})
		}
		if len(pageItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "pages",
				Label: "Страницы действий",
				Items: pageItems,
			})
		}

		// 2. Задачи (фильтрация Query в слое хранилища до LIMIT).
		tasks, err := deps.Repo.ListTasks(ctx, store.TaskFilter{Query: query, Limit: 200})
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list tasks")
		}
		sort.Slice(tasks, func(i, j int) bool {
			if !tasks[i].UpdatedAt.Equal(tasks[j].UpdatedAt) {
				return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt)
			}
			return tasks[i].ID > tasks[j].ID
		})
		taskItems := make([]UISearchItem, 0, limit)
		for _, t := range tasks {
			if len(taskItems) >= limit {
				break
			}
			if scopeResolver != nil && !scopeResolver.MatchesTask(t.ID, activeScope) {
				continue
			}
			if !matchesLiteralQuery(needle, t.TicketKey, t.Title, t.Description, t.ID, t.ChangeSlug) {
				continue
			}
			title := strings.TrimSpace(t.Title)
			if title == "" {
				title = t.ID
			}
			metaParts := make([]string, 0, 2)
			if tk := strings.TrimSpace(t.TicketKey); tk != "" {
				metaParts = append(metaParts, tk)
			}
			metaParts = append(metaParts, taskStatusLabel(t.Status))
			taskItems = append(taskItems, UISearchItem{
				ID:        t.ID,
				Title:     title,
				Meta:      strings.Join(metaParts, " / "),
				Href:      resolveTaskCanonicalURLWithFallback(ctx, deps.Repo, &t),
				MatchType: "exact",
			})
		}
		if len(taskItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "tasks",
				Label: "Задачи",
				Items: taskItems,
			})
		}

		// 3. Спецификации (с исключением отозванных и неактивных материалов).
		specs, err = deps.Repo.ListAllSpecs(ctx)
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list specs")
		}
		sort.Slice(specs, func(i, j int) bool {
			return specs[i].Slug < specs[j].Slug
		})
		activeMats, err = deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list active materials")
		}
		activeMatByID = make(map[string]store.MaterialRecord, len(activeMats))
		for _, am := range activeMats {
			activeMatByID[am.ID] = am
		}
		specItems := make([]UISearchItem, 0, limit)
		for _, s := range specs {
			if len(specItems) >= limit {
				break
			}
			if scopeResolver != nil && !scopeResolver.MatchesSpec(s, activeScope) {
				continue
			}
			title := strings.TrimSpace(s.Title)
			if title == "" {
				title = s.Slug
			}
			bodyText := s.BodyText
			cachedL0 := strings.TrimSpace(s.AbstractL0)
			if strings.TrimSpace(s.SourceMaterialID) != "" {
				if mat, ok := activeMatByID[s.SourceMaterialID]; ok {
					if strings.TrimSpace(bodyText) == "" {
						bodyText = mat.BodyText
					}
					if cachedL0 == "" {
						cachedL0 = strings.TrimSpace(mat.AbstractL0)
					}
				} else {
					bodyText = ""
					cachedL0 = ""
				}
			}
			excerpt, _, _ := extractSpecSummary(bodyText, title)
			if excerpt == "" && cachedL0 != "" {
				excerpt = cachedL0
			}
			if !matchesLiteralQuery(needle, s.Slug, title, excerpt, bodyText) {
				continue
			}
			specItems = append(specItems, UISearchItem{
				ID:        s.Slug,
				Title:     title,
				Meta:      s.Slug + " / " + specStatusLabel(s.Status),
				Href:      resolveSpecCanonicalURLWithFallback(ctx, deps.Repo, &s),
				MatchType: "exact",
			})
		}
		if len(specItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "specs",
				Label: "Спецификации",
				Items: specItems,
			})
		}

		// 4. Предложения.
		proposals, err := deps.Repo.ListProposals(ctx, "")
		if err != nil {
			semanticWG.Wait()
			return nil, huma.Error500InternalServerError("failed to list proposals")
		}
		sort.Slice(proposals, func(i, j int) bool {
			if !proposals[i].CreatedAt.Equal(proposals[j].CreatedAt) {
				return proposals[i].CreatedAt.After(proposals[j].CreatedAt)
			}
			return proposals[i].ID > proposals[j].ID
		})
		proposalItems := make([]UISearchItem, 0, limit)
		for _, pr := range proposals {
			if len(proposalItems) >= limit {
				break
			}
			if scopeResolver != nil && !scopeResolver.MatchesProposal(pr, activeScope) {
				continue
			}
			kindLabel := proposalKindLabel(pr.Kind)
			if !matchesLiteralQuery(needle, pr.Title, pr.BodyText, string(pr.Kind), kindLabel, pr.BlobSHA256, pr.ID) {
				continue
			}
			title := strings.TrimSpace(pr.Title)
			if title == "" {
				title = pr.ID
			}
			href := openProposalPages[pr.ID]
			if href == "" {
				href = resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, &pr)
			}
			metaParts := make([]string, 0, 2)
			if kindLabel != "" {
				metaParts = append(metaParts, kindLabel)
			}
			metaParts = append(metaParts, proposalStatusLabel(pr.Status))
			proposalItems = append(proposalItems, UISearchItem{
				ID:        pr.ID,
				Title:     title,
				Meta:      strings.Join(metaParts, " / "),
				Href:      href,
				MatchType: "exact",
			})
		}
		if len(proposalItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "proposals",
				Label: "Предложения",
				Items: proposalItems,
			})
		}
	}

	// Дожидаемся завершения семантического поиска OpenViking и объединяем результаты с дедупликацией.
	semanticWG.Wait()
	if semanticDegrade {
		out.Body.Degraded = true
		if semanticWarning != "" {
			out.Body.Warnings = append(out.Body.Warnings, semanticWarning)
		}
	}
	if len(semanticHits) > 0 {
		if scopeResolver != nil {
			filteredHits := make([]openviking.SemanticHit, 0, len(semanticHits))
			for _, hit := range semanticHits {
				if scopeResolver.MatchesURI(hit.URI, activeScope) {
					filteredHits = append(filteredHits, hit)
				}
			}
			semanticHits = filteredHits
		}
		if len(semanticHits) == 0 {
			return out, nil
		}
		if activeMats == nil {
			if mats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam}); err == nil {
				activeMats = mats
			}
		}
		if specs == nil {
			if sp, err := deps.Repo.ListAllSpecs(ctx); err == nil {
				specs = sp
			}
		}
		semanticItems := buildSemanticSearchItems(ctx, deps.Repo, semanticHits, specs, activeMats, out.Body.Groups, limit)
		if len(semanticItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "semantic",
				Label: "Семантический контекст",
				Items: semanticItems,
			})
		}
	}

	return out, nil
}

func buildSemanticSearchItems(
	ctx context.Context,
	repo store.Repository,
	hits []openviking.SemanticHit,
	specs []store.SpecRecord,
	activeMats []store.MaterialRecord,
	exactGroups []UISearchGroup,
	limit int,
) []UISearchItem {
	seenHrefs := make(map[string]struct{})
	seenURIs := make(map[string]struct{})
	for _, g := range exactGroups {
		for _, it := range g.Items {
			if it.Href != "" {
				seenHrefs[it.Href] = struct{}{}
			}
		}
	}

	specBySlug := make(map[string]store.SpecRecord, len(specs))
	for _, s := range specs {
		specBySlug[s.Slug] = s
	}
	matByURI := make(map[string]store.MaterialRecord, len(activeMats))
	for _, m := range activeMats {
		if u := strings.TrimSpace(m.VikingURI); u != "" {
			matByURI[u] = m
		}
	}

	items := make([]UISearchItem, 0, limit)
	for _, hit := range hits {
		if len(items) >= limit {
			break
		}
		uri := strings.TrimSpace(hit.URI)
		// Фильтрация области видимости: допускаем только ресурсы в viking://resources/.
		if !strings.HasPrefix(uri, "viking://resources/") {
			continue
		}
		if _, dup := seenURIs[uri]; dup {
			continue
		}

		title, href, id := resolveSemanticTarget(ctx, repo, uri, specBySlug, matByURI)
		if href == "" {
			continue
		}
		if _, dup := seenHrefs[href]; dup {
			continue
		}

		snippet := strings.TrimSpace(hit.Abstract)
		if snippet == "" {
			snippet = strings.TrimSpace(hit.Overview)
		}
		if mat, ok := matByURI[uri]; ok && snippet == "" {
			snippet = strings.TrimSpace(mat.AbstractL0)
		}
		snippet = truncateSearchSnippet(snippet, 140)

		meta := "Семантика"
		if hit.Score > 0 {
			pct := min(int(hit.Score*100+0.5), 100)
			if pct > 0 {
				meta = fmt.Sprintf("Семантика / %d%%", pct)
			}
		}

		seenURIs[uri] = struct{}{}
		seenHrefs[href] = struct{}{}
		items = append(items, UISearchItem{
			ID:        id,
			Title:     title,
			Subtitle:  snippet,
			Meta:      meta,
			Href:      href,
			MatchType: "semantic",
			Score:     hit.Score,
			URI:       uri,
		})
	}
	return items
}

func resolveSemanticTarget(
	ctx context.Context,
	repo store.Repository,
	uri string,
	specBySlug map[string]store.SpecRecord,
	matByURI map[string]store.MaterialRecord,
) (title, href, id string) {
	rel := strings.TrimPrefix(uri, "viking://resources/")
	parts := strings.Split(rel, "/")
	if len(parts) >= 2 && parts[0] == "specs" && strings.TrimSpace(parts[1]) != "" {
		slug := strings.TrimSpace(parts[1])
		id = slug
		if sp, ok := specBySlug[slug]; ok {
			href = resolveSpecCanonicalURLWithFallback(ctx, repo, &sp)
			if strings.TrimSpace(sp.Title) != "" {
				title = strings.TrimSpace(sp.Title)
			}
		} else {
			href = "/specs/" + url.PathEscape(slug)
		}
		if title == "" {
			if mat, ok := matByURI[uri]; ok && strings.TrimSpace(mat.Title) != "" {
				title = strings.TrimSpace(mat.Title)
			} else {
				title = slug
			}
		}
		return title, href, id
	}

	if mat, ok := matByURI[uri]; ok {
		title = strings.TrimSpace(mat.Title)
		id = mat.ID
	}
	if title == "" {
		base := path.Base(rel)
		base = strings.TrimSuffix(base, path.Ext(base))
		if base == "" || base == "." || base == "/" {
			base = rel
		}
		title = base
	}
	if id == "" {
		id = uri
	}
	if len(parts) >= 1 && (parts[0] == "decisions" || parts[0] == "notes" || parts[0] == "proposals") {
		href = "/proposals?q=" + url.QueryEscape(title)
	} else {
		href = "/specs?q=" + url.QueryEscape(title)
	}
	return title, href, id
}

func truncateSearchSnippet(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "..."
}
