package api

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/web"
)

func registerInboxAndThreadHTMLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, req, "/inbox", http.StatusFound)
	})
	r.Post("/ui/repo", func(w http.ResponseWriter, req *http.Request) {
		handlePostUIRepo(w, req, deps)
	})
	r.Get("/inbox", func(w http.ResponseWriter, req *http.Request) {
		handleGetInboxHTML(w, req, deps)
	})
	r.Get("/inbox/preview", func(w http.ResponseWriter, req *http.Request) {
		handleGetInboxPreviewHTML(w, req, deps)
	})
	r.Get("/tasks", func(w http.ResponseWriter, req *http.Request) {
		handleGetTasksHTML(w, req, deps)
	})
	r.Get("/specs", func(w http.ResponseWriter, req *http.Request) {
		handleGetSpecsHTML(w, req, deps)
	})
	r.Post("/specs/maintainers", func(w http.ResponseWriter, req *http.Request) {
		handleUpsertMaintainerHTML(w, req, deps)
	})
	r.Post("/specs/maintainers/delete", func(w http.ResponseWriter, req *http.Request) {
		handleDeleteMaintainerHTML(w, req, deps)
	})
	r.Get("/events", func(w http.ResponseWriter, req *http.Request) {
		handleGetEventsHTML(w, req, deps)
	})
	r.Get("/timeline", func(w http.ResponseWriter, req *http.Request) {
		handleGetTimelineHTML(w, req, deps)
	})
	r.Get("/specs/{slug}", func(w http.ResponseWriter, req *http.Request) {
		handleGetSpecHTML(w, req, deps)
	})
	r.Get("/tasks/{task_id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetTaskThreadHTML(w, req, deps)
	})
	r.Post("/tasks/{task_id}/reply", func(w http.ResponseWriter, req *http.Request) {
		handlePostTaskThreadReplyHTML(w, req, deps)
	})
	r.Post("/tasks/{task_id}/subscription", handleTaskSubscriptionToggle(deps))
}

type inboxItemRenderView struct {
	inboxItemView
	AttentionReason string
	RepoID          string
}

type inboxPageRenderView struct {
	inboxPageView
	ActionItems     []inboxItemRenderView
	BackgroundItems []inboxItemRenderView
	Items           []inboxItemRenderView
}

func resolveInboxAttentionReason(it InboxItem, currentActorID string, actorNames map[string]string) string {
	recipientOther := it.RecipientActorID != "" && currentActorID != "" && it.RecipientActorID != currentActorID
	recipientName := resolveActorName(actorNames, it.RecipientActorID)
	if recipientName == "" {
		recipientName = it.RecipientActorID
	}
	switch it.ItemType {
	case "action_page":
		if it.Status != store.ActionPageStatusOpen {
			return ""
		}
		pageKind := it.PageKind
		if pageKind == "" {
			pageKind = it.Kind
		}
		switch pageKind {
		case store.ActionPageKindProposalApprove:
			return "Ожидает утверждения предложения"
		case store.ActionPageKindSignoff:
			if recipientOther {
				return "Ждет подписи от " + recipientName
			}
			return "Ожидает вашей подписи"
		default:
			// checkpoint, question, spec_approve
			if recipientOther {
				return "Ждет ответа от " + recipientName
			}
			return "Агент ждет вашего решения"
		}
	case "handoff":
		if it.Status != store.TaskHandoffStatusOpen {
			return ""
		}
		if recipientOther {
			return "Задача передана: " + recipientName
		}
		return "Вам передали задачу"
	case "review":
		if !isInboxStatusOpen(it.Status) {
			return ""
		}
		if recipientOther {
			return "Ждет согласования от " + recipientName
		}
		return "Ожидает вашего согласования"
	case "thread":
		if !isInboxStatusOpen(it.Status) {
			return ""
		}
		switch it.Kind {
		case store.TaskMessageKindHandoff:
			if recipientOther {
				return "Задача передана: " + recipientName
			}
			return "Вам передали задачу"
		case store.TaskMessageKindQuestion, store.TaskMessageKindConsult:
			if recipientOther {
				return "Ждет ответа от " + recipientName
			}
			if it.RecipientActorID != "" && it.RecipientActorID == currentActorID {
				return "Ждет вашего ответа"
			}
			return "Нужен ответ команды"
		}
	}
	return ""
}

func audienceLabel(audience string) string {
	if strings.TrimSpace(audience) == store.AudienceRestricted {
		return "Ограниченный доступ"
	}
	return "Видно команде"
}

func handleGetInboxHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	scope := normalizeInboxScope(req.URL.Query().Get("scope"))
	gate := normalizeGateFilter(req.URL.Query().Get("gate"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	rawFilterTaskID := strings.TrimSpace(req.URL.Query().Get("task_id"))
	filterTaskID := ""
	filterTaskLabel := ""
	invalidTaskFilter := false
	if rawFilterTaskID != "" {
		if parsed, parseErr := uuid.Parse(rawFilterTaskID); parseErr == nil {
			filterTaskID = parsed.String()
			if t, tErr := deps.Repo.GetTask(req.Context(), filterTaskID); tErr == nil && t != nil {
				filterTaskLabel = taskDisplayLabel(t)
			}
			if filterTaskLabel == "" {
				filterTaskLabel = shortSHA(filterTaskID)
			}
		} else {
			invalidTaskFilter = true
		}
	}
	items, err := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, scope, gate, rawFilterTaskID, query, 100)
	if err != nil {
		http.Error(w, "failed to load inbox", http.StatusInternalServerError)
		return
	}
	activeRepo := resolveActiveRepo(req)
	repoResolver := newRepoScopeResolver(req.Context(), deps.Repo)
	if activeRepo != "" {
		filteredItems := make([]InboxItem, 0, len(items))
		for _, it := range items {
			if repoResolver.MatchesInboxItem(it, activeRepo) {
				filteredItems = append(filteredItems, it)
			}
		}
		items = filteredItems
	}

	clearSearchURL := buildInboxURL(scope, gate, filterTaskID, "")
	clearTaskURL := buildInboxURL(scope, gate, "", query)
	currentURL := buildInboxURL(scope, gate, filterTaskID, query)

	actorNames := loadActorNames(req.Context(), deps.Repo)
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	now := time.Now().UTC()
	twoZoneMode := scope == "mine" || scope == "all"
	viewItems := make([]inboxItemRenderView, 0, len(items))
	actionItems := make([]inboxItemRenderView, 0, len(items))
	backgroundItems := make([]inboxItemRenderView, 0, len(items))
	for _, it := range items {
		typeLabel := "Комментарий"
		switch it.ItemType {
		case "review":
			typeLabel = "Согласование"
		case "handoff":
			typeLabel = "Передача задачи"
		case "action_page":
			switch {
			case it.Kind == store.ActionPageKindProposalApprove || it.Kind == store.ActionPageKindSpecApprove:
				typeLabel = "Согласование"
			case it.Kind == store.ActionPageKindSignoff:
				typeLabel = "Подпись черновика"
			case it.RecipientActorID != "":
				typeLabel = "Личное обращение"
			default:
				typeLabel = "Вопрос команде"
			}
		case "thread":
			switch {
			case it.Kind == store.TaskMessageKindStatusNote:
				typeLabel = "Статус"
			case it.Kind == store.TaskMessageKindConsult:
				typeLabel = "Консультация"
			case it.Kind == store.TaskMessageKindDraftAnswer:
				typeLabel = "Черновик ответа"
			case it.RecipientActorID != "" && (it.Kind == store.TaskMessageKindQuestion || it.Kind == store.TaskMessageKindHandoff):
				typeLabel = "Личное обращение"
			case it.Kind == store.TaskMessageKindQuestion || it.Kind == store.TaskMessageKindHandoff:
				typeLabel = "Вопрос команде"
			default:
				typeLabel = "Комментарий"
			}
		}
		statusLabel := ""
		isAnswered := false
		isClosed := false
		canQuickRespond := false
		var quickOptions []actionPageOptionView
		if it.ItemType == "action_page" {
			switch it.Status {
			case store.ActionPageStatusAnswered:
				statusLabel = "Отвечен"
				isAnswered = true
			case store.ActionPageStatusClosed:
				statusLabel = "Закрыт"
				isClosed = true
			default:
				statusLabel = "Открыт"
				isGov := it.PageKind == store.ActionPageKindProposalApprove || it.PageKind == store.ActionPageKindSpecApprove
				canAct := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer &&
					(!isGov || res.Actor.Role == contracts.RoleAdmin) &&
					(it.RecipientActorID == "" || it.RecipientActorID == res.Actor.ID || res.Actor.Role == contracts.RoleAdmin)
				if canAct && it.GateLevel == store.GateLevelL1 && it.PageMode == store.ActionPageModeSingle && len(it.PageOptions) > 0 {
					canQuickRespond = true
					for _, opt := range it.PageOptions {
						quickOptions = append(quickOptions, actionPageOptionView{
							ID:          opt.ID,
							Label:       opt.Label,
							Description: opt.Description,
							Style:       opt.Style,
						})
					}
				}
			}
		} else if it.ItemType == "handoff" {
			switch it.Status {
			case store.TaskHandoffStatusOpen:
				statusLabel = "Ожидает принятия"
			case store.TaskHandoffStatusAccepted:
				statusLabel = "Принята"
				isAnswered = true
			case store.TaskHandoffStatusCompleted:
				statusLabel = "Завершена"
				isAnswered = true
			case store.TaskHandoffStatusDeclined:
				statusLabel = "Отклонена"
				isClosed = true
			}
		}
		itemURLPath := it.URLPath
		if it.ItemType == "action_page" || it.ItemType == "review" {
			itemURLPath = appendDecisionReturnTo(itemURLPath, currentURL)
		}
		refLabel := formatRefVersionLabel(it.RequirementRef, it.VersionRef)
		isActionGate := it.GateLevel == store.GateLevelL3 || it.GateLevel == store.GateLevelL2 || it.GateLevel == store.GateLevelL1
		needsAction := !isAnswered && !isClosed && isInboxStatusOpen(it.Status) && isActionGate
		waitingDuration := ""
		if needsAction {
			waitingDuration = formatWaitingDuration(it.UpdatedAt, now)
		}
		actionLabel := "Открыть"
		switch it.ItemType {
		case "action_page":
			if needsAction {
				actionLabel = "Ответить"
			}
		case "review":
			actionLabel = "Согласовать"
		}
		itemView := inboxItemRenderView{
			inboxItemView: inboxItemView{
				ID:               it.ID,
				TypeLabel:        typeLabel,
				ItemType:         it.ItemType,
				GateLevel:        it.GateLevel,
				GateLabel:        gateLevelLabel(it.GateLevel),
				IsL3:             it.GateLevel == store.GateLevelL3,
				StatusLabel:      statusLabel,
				IsAnswered:       isAnswered,
				IsClosed:         isClosed,
				CanQuickRespond:  canQuickRespond,
				PageSHA256:       it.PageSHA256,
				QuickOptions:     quickOptions,
				ResponseSummary:  it.ResponseSummary,
				TaskLabel:        it.TaskLabel,
				Title:            it.Title,
				Subtitle:         it.Subtitle,
				URLPath:          itemURLPath,
				AuthorActorID:    it.AuthorActorID,
				AuthorName:       resolveActorName(actorNames, it.AuthorActorID),
				AuthorBadge:      formatExecutorBadge(it.AuthorKind, it.AuthorAgent),
				RecipientActorID: it.RecipientActorID,
				RecipientName:    resolveActorName(actorNames, it.RecipientActorID),
				AudienceLabel:    audienceLabel(it.Audience),
				IsRestricted:     it.Audience == store.AudienceRestricted,
				RefLabel:         refLabel,
				LatestVersion:    it.LatestVersion,
				StaleVersion:     it.StaleVersion,
				MessageCount:     it.MessageCount,
				UpdatedAt:        it.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
				NeedsAction:      needsAction,
				WaitingDuration:  waitingDuration,
				ActionLabel:      actionLabel,
			},
			AttentionReason: resolveInboxAttentionReason(it, res.Actor.ID, actorNames),
			RepoID:          repoResolver.InboxItemRepo(it),
		}
		viewItems = append(viewItems, itemView)
		if twoZoneMode {
			if needsAction {
				actionItems = append(actionItems, itemView)
			} else {
				backgroundItems = append(backgroundItems, itemView)
			}
		}
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildInboxEmptyState(scope, filterTaskLabel, invalidTaskFilter, query, clearSearchURL, clearTaskURL)
	var shellOpts []navShellOpts
	if scope == "mine" && gate == "" && rawFilterTaskID == "" && query == "" {
		cnt := len(items)
		shellOpts = append(shellOpts, navShellOpts{InboxCount: &cnt})
	}
	nonL0Gate := gate
	if nonL0Gate == store.GateLevelL0 {
		nonL0Gate = ""
	}
	filterInboxCount := func(list []InboxItem) int {
		if activeRepo == "" {
			return len(list)
		}
		n := 0
		for _, it := range list {
			if repoResolver.MatchesInboxItem(it, activeRepo) {
				n++
			}
		}
		return n
	}
	var mineCount, waitingCount, allCount int
	switch scope {
	case "mine":
		mineCount = len(items)
		if wItems, wErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "waiting", nonL0Gate, rawFilterTaskID, query, 100); wErr == nil {
			waitingCount = filterInboxCount(wItems)
		}
		if aItems, aErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "all", gate, rawFilterTaskID, query, 100); aErr == nil {
			allCount = filterInboxCount(aItems)
		}
	case "waiting":
		waitingCount = len(items)
		if mItems, mErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "mine", nonL0Gate, rawFilterTaskID, query, 100); mErr == nil {
			mineCount = filterInboxCount(mItems)
		}
		if aItems, aErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "all", gate, rawFilterTaskID, query, 100); aErr == nil {
			allCount = filterInboxCount(aItems)
		}
	default:
		allCount = len(items)
		if mItems, mErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "mine", nonL0Gate, rawFilterTaskID, query, 100); mErr == nil {
			mineCount = filterInboxCount(mItems)
		}
		if wItems, wErr := buildUnifiedInbox(req.Context(), deps.Repo, res.Actor, "waiting", nonL0Gate, rawFilterTaskID, query, 100); wErr == nil {
			waitingCount = filterInboxCount(wItems)
		}
	}
	view := inboxPageRenderView{
		inboxPageView: inboxPageView{
			Shell:                buildNavShellForRequest(req.Context(), deps.Repo, res, req, shellOpts...),
			ActorID:              res.Actor.ID,
			ActorName:            actorName,
			CSRFToken:            csrfToken,
			ActiveSelectionLabel: buildInboxSelectionLabel(scope, gate, filterTaskLabel, query),
			Scope:                scope,
			Gate:                 gate,
			Query:                query,
			HasQuery:             query != "",
			FilterTaskID:         filterTaskID,
			FilterTaskLabel:      filterTaskLabel,
			CurrentURL:           currentURL,
			MineURL:              buildInboxURL("mine", nonL0Gate, filterTaskID, query),
			WaitingURL:           buildInboxURL("waiting", nonL0Gate, filterTaskID, query),
			AllURL:               buildInboxURL("all", gate, filterTaskID, query),
			MineCount:            mineCount,
			WaitingCount:         waitingCount,
			AllCount:             allCount,
			GateAllURL:           buildInboxURL(scope, "", filterTaskID, query),
			GateL3URL:            buildInboxURL(scope, store.GateLevelL3, filterTaskID, query),
			GateL2URL:            buildInboxURL(scope, store.GateLevelL2, filterTaskID, query),
			GateL1URL:            buildInboxURL(scope, store.GateLevelL1, filterTaskID, query),
			GateL0URL:            buildInboxURL("all", store.GateLevelL0, filterTaskID, query),
			ClearSearchURL:       clearSearchURL,
			ClearTaskURL:         clearTaskURL,
			EmptyTitle:           emptyTitle,
			EmptyBody:            emptyBody,
			EmptyActionLabel:     emptyActionLabel,
			EmptyActionURL:       emptyActionURL,
			TwoZoneMode:          twoZoneMode,
		},
		ActionItems:     actionItems,
		BackgroundItems: backgroundItems,
		Items:           viewItems,
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return inboxPageTmpl.Execute(buf, view)
	})
}

func buildInboxSelectionLabel(scope, gate, taskLabel, query string) string {
	scopeName := "Для меня"
	switch scope {
	case "waiting":
		scopeName = "Жду ответа"
	case "all":
		scopeName = "Вся почта"
	}
	parts := []string{scopeName}
	if gate != "" {
		parts = append(parts, gate)
	}
	if taskLabel != "" {
		parts = append(parts, taskLabel)
	}
	if query != "" {
		parts = append(parts, `поиск "`+truncateSnippet(query, 32)+`"`)
	}
	return strings.Join(parts, " / ")
}

func buildInboxURL(scope, gate, taskID, query string) string {
	v := url.Values{}
	if scope != "" {
		v.Set("scope", scope)
	}
	if gate != "" {
		v.Set("gate", gate)
	}
	if taskID != "" {
		v.Set("task_id", taskID)
	}
	if strings.TrimSpace(query) != "" {
		v.Set("q", strings.TrimSpace(query))
	}
	if encoded := v.Encode(); encoded != "" {
		return "/inbox?" + encoded
	}
	return "/inbox"
}

func buildInboxEmptyState(scope, taskLabel string, invalidTaskFilter bool, query, clearSearchURL, clearTaskURL string) (title, body, actionLabel, actionURL string) {
	if invalidTaskFilter {
		return "Некорректный фильтр по задаче",
			"Указан неверный идентификатор задачи в параметре task_id.",
			"Сбросить фильтр задачи",
			clearTaskURL
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу «%s» в выбранной области совпадений не найдено.", query),
			"Очистить поиск",
			clearSearchURL
	}
	scopeName := "Для меня"
	switch scope {
	case "waiting":
		scopeName = "Жду ответа"
	case "all":
		scopeName = "Вся почта"
	}
	if taskLabel != "" {
		return fmt.Sprintf("В разделе «%s» по задаче %s записей нет", scopeName, taskLabel),
			"Попробуйте переключить вкладку или снять фильтр по задаче.",
			"Сбросить фильтр задачи",
			clearTaskURL
	}
	switch scope {
	case "waiting":
		return "Вы пока не ждете ответов",
			"Здесь появятся вопросы, которые вы отправили коллегам.",
			"Открыть всю почту",
			"/inbox?scope=all"
	case "all":
		return "Почта пока пуста",
			"Вся доступная вам переписка, вопросы и согласования появятся здесь.",
			"",
			""
	default:
		return "Для вас нет неразобранных обращений",
			"Новые личные вопросы, согласования и открытые командные треды появятся в этой вкладке.",
			"Открыть всю почту",
			"/inbox?scope=all"
	}
}

type inboxPreviewOption struct {
	ID           string
	Label        string
	Description  string
	Style        string
	TriageAction string
}

type inboxPreviewMessage struct {
	Author    string
	Kind      string
	Body      string
	CreatedAt string
}

type inboxPreviewView struct {
	ItemType     string
	ID           string
	Title        string
	Subtitle     string
	GateLevel    string
	GateLabel    string
	StatusLabel  string
	FullURL      string
	ReturnTo     string
	CSRFToken    string
	BodyHTML     template.HTML
	CanRespond   bool
	RespondURL   string
	PageSHA256   string
	Options      []inboxPreviewOption
	CanReply     bool
	ReplyURL     string
	Messages     []inboxPreviewMessage
	ResponseText string
}

func triageActionForOption(idx int, optID, style string) string {
	lowerID := strings.ToLower(strings.TrimSpace(optID))
	lowerStyle := strings.ToLower(strings.TrimSpace(style))
	switch {
	case lowerID == "approve" || lowerID == "accept" || lowerID == "confirm" || lowerID == "yes" || lowerStyle == "primary":
		return "approve"
	case lowerID == "revise" || lowerID == "reject" || lowerID == "decline" || lowerID == "changes" || lowerID == "no" || lowerStyle == "danger":
		return "revise"
	case idx == 0:
		return "approve"
	case idx == 1:
		return "revise"
	default:
		return ""
	}
}

var inboxPreviewTmpl = template.Must(template.New("inbox_preview").Parse(`<div data-preview-content data-preview-type="{{.ItemType}}" data-preview-id="{{.ID}}" class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center gap-2 text-[12px] text-muted">
    {{if .GateLabel}}<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border border-border bg-surface text-text">{{.GateLabel}}</span>{{end}}
    {{if .StatusLabel}}<span class="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium border border-border bg-card text-text-strong">{{.StatusLabel}}</span>{{end}}
    {{if .Subtitle}}<span>{{.Subtitle}}</span>{{end}}
  </div>
  {{if .BodyHTML}}
  <div class="ctx-doc-body text-[13.5px] leading-relaxed text-text overflow-x-auto">{{.BodyHTML}}</div>
  {{end}}
  {{if .Messages}}
  <div class="flex flex-col gap-2.5">
    {{range .Messages}}
    <div class="rounded-lg border border-border bg-surface/40 px-3 py-2 text-[13px]">
      <div class="flex items-center justify-between gap-2 text-[11.5px] text-muted mb-1">
        <strong class="font-medium text-text-strong">{{.Author}}</strong>
        <span>{{.CreatedAt}}</span>
      </div>
      <div class="whitespace-pre-wrap text-text">{{.Body}}</div>
    </div>
    {{end}}
  </div>
  {{end}}
  {{if .ResponseText}}
  <div class="rounded-lg border border-border bg-surface/50 px-3 py-2 text-[12.5px] text-muted">{{.ResponseText}}</div>
  {{end}}
  {{if .CanRespond}}
  <form class="flex flex-col gap-3 pt-3 border-t border-border" method="POST" action="{{.RespondURL}}" hx-post="{{.RespondURL}}" hx-target="#inbox-region" hx-select="#inbox-region" hx-swap="outerHTML">
    <input type="hidden" name="_csrf" value="{{.CSRFToken}}">
    <input type="hidden" name="page_sha256" value="{{.PageSHA256}}">
    <input type="hidden" name="return_to" value="{{.ReturnTo}}">
    <label class="flex flex-col gap-1 text-[12px] font-medium text-muted">
      <span>Комментарий (опционально)</span>
      <textarea name="comment" rows="2" class="w-full rounded-md border border-border bg-card px-2.5 py-1.5 text-[13px] text-text-strong" placeholder="Добавьте пояснение к решению..."></textarea>
    </label>
    <div class="flex flex-wrap items-center gap-2">
      {{range .Options}}
      <button type="submit" name="option_id" value="{{.ID}}"{{if .TriageAction}} data-triage-action="{{.TriageAction}}"{{end}} class="inline-flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-md text-[12.5px] font-medium cursor-pointer transition-colors {{if eq .Style "primary"}}bg-accent hover:bg-accent-hover text-accent-text border border-transparent{{else if eq .Style "danger"}}bg-danger-bg hover:bg-danger/20 text-danger border border-danger-border{{else}}border border-border bg-card hover:bg-surface hover:border-border-strong text-text-strong{{end}}">{{.Label}}</button>
      {{end}}
    </div>
  </form>
  {{end}}
  {{if .CanReply}}
  <form class="flex flex-col gap-2.5 pt-3 border-t border-border" method="POST" action="{{.ReplyURL}}">
    <input type="hidden" name="_csrf" value="{{.CSRFToken}}">
    <label class="flex flex-col gap-1 text-[12px] font-medium text-muted">
      <span>Быстрый ответ в тред</span>
      <textarea name="body" rows="2" required data-triage-action="revise" class="w-full rounded-md border border-border bg-card px-2.5 py-1.5 text-[13px] text-text-strong" placeholder="Напишите ответ..."></textarea>
    </label>
    <div class="flex items-center justify-end gap-2">
      <button type="submit" data-triage-action="approve" class="inline-flex items-center justify-center px-3 py-1.5 rounded-md text-[12.5px] font-medium bg-accent hover:bg-accent-hover text-accent-text border border-transparent cursor-pointer">Отправить</button>
    </div>
  </form>
  {{end}}
</div>`))

func handleGetInboxPreviewHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	itemType := strings.TrimSpace(req.URL.Query().Get("item_type"))
	rawID := strings.TrimSpace(req.URL.Query().Get("id"))
	parsedID, err := uuid.Parse(rawID)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	id := parsedID.String()

	returnTo := safeInboxReturnPath(req.URL.Query().Get("return_to"))
	if returnTo == "" {
		returnTo = "/inbox"
	}
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}

	var view inboxPreviewView
	view.ItemType = itemType
	view.ID = id
	view.ReturnTo = returnTo
	view.CSRFToken = csrfToken

	switch itemType {
	case "action_page":
		page, err := deps.Repo.GetActionPage(req.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			http.Error(w, "failed to load preview", http.StatusInternalServerError)
			return
		}
		if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		bodyHTML, _, err := web.RenderEditorialDocument(page.BodyMarkdown, make(map[string]bool), page.Title)
		if err != nil {
			http.Error(w, "failed to render preview", http.StatusInternalServerError)
			return
		}
		gateLevel := page.GateLevel
		if gateLevel == "" {
			gateLevel = store.GateLevelL2
		}
		view.Title = page.Title
		view.GateLevel = gateLevel
		view.GateLabel = gateLevelLabel(gateLevel)
		view.BodyHTML = bodyHTML
		view.FullURL = appendDecisionReturnTo("/pages/"+id, returnTo)
		switch page.Status {
		case store.ActionPageStatusAnswered:
			view.StatusLabel = "Отвечен"
		case store.ActionPageStatusClosed:
			view.StatusLabel = "Закрыт"
		default:
			view.StatusLabel = "Открыт"
			isGov := page.Kind == store.ActionPageKindProposalApprove || page.Kind == store.ActionPageKindSpecApprove
			canAct := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer &&
				(!isGov || res.Actor.Role == contracts.RoleAdmin) &&
				(page.RecipientActorID == "" || page.RecipientActorID == res.Actor.ID || res.Actor.Role == contracts.RoleAdmin)
			if canAct && len(page.Options) > 0 {
				view.CanRespond = true
				view.RespondURL = "/pages/" + id + "/respond"
				view.PageSHA256 = page.ContentSHA256
				for i, opt := range page.Options {
					view.Options = append(view.Options, inboxPreviewOption{
						ID:           opt.ID,
						Label:        opt.Label,
						Description:  opt.Description,
						Style:        opt.Style,
						TriageAction: triageActionForOption(i, opt.ID, opt.Style),
					})
				}
			}
		}

	case "review":
		task, err := deps.Repo.GetTask(req.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			http.Error(w, "failed to load preview", http.StatusInternalServerError)
			return
		}
		view.Title = task.Title
		if task.TicketKey != "" {
			view.Subtitle = task.TicketKey
		}
		view.StatusLabel = "Согласование"
		view.FullURL = appendDecisionReturnTo("/reviews/"+id, returnTo)
		if strings.TrimSpace(task.Description) != "" {
			bodyHTML, _, rErr := web.RenderEditorialDocument(task.Description, make(map[string]bool), task.Title)
			if rErr == nil {
				view.BodyHTML = bodyHTML
			}
		}

	case "handoff", "thread":
		taskID := id
		task, err := deps.Repo.GetTask(req.Context(), taskID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				http.Error(w, "failed to load preview", http.StatusInternalServerError)
				return
			}
			msg, mErr := deps.Repo.GetTaskMessage(req.Context(), id)
			if mErr != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, msg.Audience, msg.AuthorActorID, msg.RecipientActorID, msg.TaskID) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			taskID = msg.TaskID
			task, err = deps.Repo.GetTask(req.Context(), taskID)
			if err != nil {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
		}
		view.Title = task.Title
		if task.TicketKey != "" {
			view.Subtitle = task.TicketKey
		}
		view.StatusLabel = string(task.Status)
		view.FullURL = "/tasks/" + taskID
		actorNames := loadActorNames(req.Context(), deps.Repo)
		if msgs, mErr := deps.Repo.ListTaskMessages(req.Context(), store.TaskMessageFilter{TaskID: taskID, Limit: 10}); mErr == nil {
			for _, m := range msgs {
				if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, m.Audience, m.AuthorActorID, m.RecipientActorID, m.TaskID) {
					continue
				}
				author := resolveActorName(actorNames, m.AuthorActorID)
				if author == "" {
					author = m.AuthorActorID
				}
				view.Messages = append(view.Messages, inboxPreviewMessage{
					Author:    author,
					Kind:      m.Kind,
					Body:      m.BodyMarkdown,
					CreatedAt: m.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
				})
			}
		}
		if res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer {
			view.CanReply = true
			view.ReplyURL = "/tasks/" + taskID + "/reply"
		}

	default:
		http.Error(w, "unsupported item_type", http.StatusBadRequest)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return inboxPreviewTmpl.Execute(buf, view)
	})
}
