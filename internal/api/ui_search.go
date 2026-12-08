package api

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// UISearchInput описывает параметры запроса GET /api/v1/ui/search.
type UISearchInput struct {
	Query string `query:"q" doc:"Поисковый запрос для глобальной палитры Cmd+K"`
	Limit int    `query:"limit" doc:"Максимум элементов в каждой категории (1..10, по умолчанию 5)"`
}

// UISearchItem представляет компактный элемент результата для палитры Cmd+K.
type UISearchItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Meta  string `json:"meta"`
	Href  string `json:"href"`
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
		// Аутентификация строго до чтения любых данных из хранилища.
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}

		query := strings.TrimSpace(in.Query)
		if runes := []rune(query); len(runes) > 120 {
			query = string(runes[:120])
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 5
		}
		if limit > 10 {
			limit = 10
		}

		out := &UISearchOutput{
			CacheControl: "no-store",
			Body: UISearchBody{
				Query:  query,
				Groups: []UISearchGroup{},
			},
		}

		// Вычисляем самый приоритетный открытый элемент входящих (L3 -> L2 -> L1) с учетом ACL.
		inboxItems, err := buildUnifiedInbox(ctx, deps.Repo, actor, "mine", "", "", "", 1)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to load inbox")
		}
		if len(inboxItems) > 0 {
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
			out.Body.NextInboxItem = &UISearchItem{
				ID:    first.ID,
				Title: title,
				Meta:  strings.Join(metaParts, " / "),
				Href:  first.URLPath,
			}
		}

		if query == "" {
			return out, nil
		}

		needle := strings.ToLower(query)
		isAdmin := actor.Role == contracts.RoleAdmin

		// 1. Страницы действий (ACL и фильтрация Query выполняются в слое хранилища до LIMIT).
		pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			Query:         query,
			ViewerActorID: actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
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
			return nil, huma.Error500InternalServerError("failed to list proposal decision pages")
		}
		openProposalPages := make(map[string]string, len(proposalDecisionPages))
		for _, p := range proposalDecisionPages {
			if p.TargetID != "" {
				openProposalPages[p.TargetID] = "/p/" + p.ID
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
				ID:    p.ID,
				Title: title,
				Meta:  strings.Join(metaParts, " / "),
				Href:  "/p/" + p.ID,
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
				ID:    t.ID,
				Title: title,
				Meta:  strings.Join(metaParts, " / "),
				Href:  "/t/" + t.ID,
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
		specs, err := deps.Repo.ListSpecs(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to list specs")
		}
		sort.Slice(specs, func(i, j int) bool {
			return specs[i].Slug < specs[j].Slug
		})
		activeMats, err := deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to list active materials")
		}
		activeMatByID := make(map[string]store.MaterialRecord, len(activeMats))
		for _, am := range activeMats {
			activeMatByID[am.ID] = am
		}
		specItems := make([]UISearchItem, 0, limit)
		for _, s := range specs {
			if len(specItems) >= limit {
				break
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
				ID:    s.Slug,
				Title: title,
				Meta:  s.Slug + " / " + specStatusLabel(s.Status),
				Href:  "/s/" + url.PathEscape(s.Slug),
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
				href = "/proposals?q=" + url.QueryEscape(title)
			}
			metaParts := make([]string, 0, 2)
			if kindLabel != "" {
				metaParts = append(metaParts, kindLabel)
			}
			metaParts = append(metaParts, proposalStatusLabel(pr.Status))
			proposalItems = append(proposalItems, UISearchItem{
				ID:    pr.ID,
				Title: title,
				Meta:  strings.Join(metaParts, " / "),
				Href:  href,
			})
		}
		if len(proposalItems) > 0 {
			out.Body.Groups = append(out.Body.Groups, UISearchGroup{
				Key:   "proposals",
				Label: "Предложения",
				Items: proposalItems,
			})
		}

		return out, nil
	})
}
