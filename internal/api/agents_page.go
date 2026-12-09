package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const staleHeartbeatThreshold = 5 * time.Minute

type agentCardView struct {
	activeAgentLeaseView
	HasTaskProgressBar bool
	TaskProgressDone   int
	TaskProgressTotal  int
	HasConflict        bool
	IsStaleHeartbeat   bool
	CopyWorktreeText   string
	NextAction         *nextActionView
}

type agentsPageView struct {
	Shell            navShellView
	ActorID          string
	ActorName        string
	CSRFToken        string
	Filter           string
	ReturnTo         string
	AllCount         int
	WaitingCount     int
	WorkingCount     int
	StaleCount       int
	ConflictCount    int
	AllURL           string
	WaitingURL       string
	WorkingURL       string
	StaleURL         string
	ConflictsURL     string
	EmptyTitle       string
	EmptyBody        string
	EmptyActionLabel string
	EmptyActionURL   string
	Agents           []agentCardView
}

func normalizeAgentsFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "waiting", "working", "stale", "conflicts":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func buildAgentsFilterURL(filter string) string {
	f := normalizeAgentsFilter(filter)
	if f == "all" {
		return "/agents"
	}
	return "/agents?filter=" + f
}

func safeAgentsReturnPath(raw string) string {
	ret := strings.TrimSpace(raw)
	if ret == "/agents" {
		return "/agents"
	}
	if !strings.HasPrefix(ret, "/agents?") {
		return ""
	}
	parsed, err := url.Parse(ret)
	if err != nil || parsed.Path != "/agents" || parsed.Host != "" || parsed.Scheme != "" {
		return ""
	}
	f := normalizeAgentsFilter(parsed.Query().Get("filter"))
	return buildAgentsFilterURL(f)
}

func parseTaskProgress(raw string) (done, total int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, false
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return 0, 0, false
	}
	d, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	t, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || t <= 0 || d < 0 || d > t {
		return 0, 0, false
	}
	return d, t, true
}

func formatWaitingDuration(ts, now time.Time) string {
	if ts.IsZero() {
		return ""
	}
	d := now.Sub(ts)
	if d < time.Minute {
		return "< 1 мин"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d мин", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d ч", int(d.Hours()))
	}
	return fmt.Sprintf("%d дн", int(d.Hours()/24))
}

func summarizeAgentsNavStateFromLeases(leases []store.AgentLease) (int, string) {
	n := len(leases)
	if n == 0 {
		return 0, ""
	}
	hasWarn := false
	for _, l := range leases {
		if strings.TrimSpace(l.ConflictSummary) != "" {
			return n, "danger"
		}
		if l.State == store.AgentLeaseStateWaitingHuman {
			hasWarn = true
		}
	}
	if hasWarn {
		return n, "warn"
	}
	return n, "working"
}

func buildAgentsEmptyState(totalCount int, filter string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 {
		return "Сейчас нет активных агентов",
			"Когда агент запустит сессию в worktree, его статус, прогресс и действия появятся здесь.",
			"",
			""
	}
	switch filter {
	case "waiting":
		return "Нет агентов, ожидающих ответа",
			"Все активные агенты сейчас продолжают работу без открытых гейтов.",
			"Показать всех агентов",
			"/agents"
	case "working":
		return "Нет агентов в активной работе",
			"Активные агенты сейчас ожидают ответа оператора или не подтвердили связь.",
			"Показать всех агентов",
			"/agents"
	case "stale":
		return "Нет агентов без подтвержденной связи",
			"Все активные агенты недавно обновляли heartbeat.",
			"Показать всех агентов",
			"/agents"
	case "conflicts":
		return "Конфликтов файлов не обнаружено",
			"Все активные worktree работают без пересечений файлов.",
			"Показать всех агентов",
			"/agents"
	default:
		return "Сейчас нет активных агентов", "", "", ""
	}
}

func handleGetAgentsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	ctx := req.Context()
	filter := normalizeAgentsFilter(req.URL.Query().Get("filter"))
	returnTo := buildAgentsFilterURL(filter)

	actorNames := loadActorNames(ctx, deps.Repo)
	openVisiblePages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	rawLeases, _ := deps.Repo.ListAgentLeases(ctx, store.AgentLeaseFilter{ActiveOnly: true, Limit: 50})
	heartbeatByKey := make(map[string]time.Time, len(rawLeases))
	taskIDByKey := make(map[string]string, len(rawLeases))
	openHandoffByTask := make(map[string]bool)
	for _, l := range rawLeases {
		heartbeatByKey[l.WorktreeKey] = l.HeartbeatAt
		tid := strings.TrimSpace(l.TaskID)
		if tid == "" {
			continue
		}
		taskIDByKey[l.WorktreeKey] = tid
		if _, checked := openHandoffByTask[tid]; checked {
			continue
		}
		handoffs, hErr := deps.Repo.ListTaskHandoffs(ctx, store.TaskHandoffFilter{
			TaskID: tid,
			Status: store.TaskHandoffStatusOpen,
			Limit:  1,
		})
		openHandoffByTask[tid] = hErr == nil && len(handoffs) > 0
	}

	baseViews, _ := buildActiveAgentLeaseViewsFromLeases(ctx, deps.Repo, res, actorNames, openVisiblePages, rawLeases, true)
	now := time.Now().UTC()

	allCards := make([]agentCardView, 0, len(baseViews))
	waitingCount := 0
	workingCount := 0
	staleCount := 0
	conflictCount := 0
	for _, v := range baseViews {
		done, total, hasBar := parseTaskProgress(v.TaskProgress)
		hasConflict := strings.TrimSpace(v.ConflictSummary) != ""
		hb := heartbeatByKey[v.WorktreeKey]
		isStale := !hb.IsZero() && now.Sub(hb) > staleHeartbeatThreshold
		if isStale && !v.IsWaiting {
			v.StateLabel = "Связь не подтверждена"
		}
		copyText := strings.TrimSpace(v.Branch)
		if copyText == "" {
			copyText = strings.TrimSpace(v.WorktreeKey)
		}
		nextAction := resolveNextAction(nextActionInput{
			TaskPath:        v.TaskPath,
			WaitingPagePath: v.WaitingPagePath,
			HasOpenHandoff:  openHandoffByTask[taskIDByKey[v.WorktreeKey]],
			HasConflict:     hasConflict,
		})
		card := agentCardView{
			activeAgentLeaseView: v,
			HasTaskProgressBar:   hasBar,
			TaskProgressDone:     done,
			TaskProgressTotal:    total,
			HasConflict:          hasConflict,
			IsStaleHeartbeat:     isStale,
			CopyWorktreeText:     copyText,
			NextAction:           nextAction,
		}
		allCards = append(allCards, card)
		if card.IsStaleHeartbeat {
			staleCount++
		}
		if card.IsWaiting {
			waitingCount++
		} else if !card.IsStaleHeartbeat {
			workingCount++
		}
		if card.HasConflict {
			conflictCount++
		}
	}

	filtered := make([]agentCardView, 0, len(allCards))
	for _, card := range allCards {
		switch filter {
		case "waiting":
			if !card.IsWaiting {
				continue
			}
		case "working":
			if card.IsWaiting || card.IsStaleHeartbeat {
				continue
			}
		case "stale":
			if !card.IsStaleHeartbeat {
				continue
			}
		case "conflicts":
			if !card.HasConflict {
				continue
			}
		}
		filtered = append(filtered, card)
	}

	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildAgentsEmptyState(len(allCards), filter)
	agentsCount, agentsState := summarizeAgentsNavStateFromLeases(rawLeases)
	viewCards := make([]views.AgentCard, 0, len(filtered))
	nextActions := make(map[string]views.AgentNextAction)
	for _, card := range filtered {
		if card.NextAction != nil {
			nextActions[card.WorktreeKey] = views.AgentNextAction{
				Kind:  card.NextAction.Kind,
				Tone:  card.NextAction.Tone,
				Label: card.NextAction.Label,
				Href:  card.NextAction.Href,
			}
		}
		viewCards = append(viewCards, views.AgentCard{
			WorktreeKey:        card.WorktreeKey,
			Branch:             card.Branch,
			ActorName:          card.ActorName,
			AgentBadge:         card.AgentBadge,
			PhaseLabel:         card.PhaseLabel,
			StateLabel:         card.StateLabel,
			IsWaiting:          card.IsWaiting,
			WaitingPagePath:    card.WaitingPagePath,
			TaskPath:           card.TaskPath,
			TaskTitle:          stripMarkdownSnippetNoise(card.TaskTitle),
			TicketKey:          card.TicketKey,
			ActivitySummary:    card.ActivitySummary,
			TaskProgress:       card.TaskProgress,
			StatusNote:         card.StatusNote,
			ConflictSummary:    card.ConflictSummary,
			HeartbeatAt:        card.HeartbeatAt,
			HeartbeatRelative:  card.HeartbeatRelative,
			CanRelease:         card.CanRelease,
			HasTaskProgressBar: card.HasTaskProgressBar,
			TaskProgressDone:   card.TaskProgressDone,
			TaskProgressTotal:  card.TaskProgressTotal,
			HasConflict:        card.HasConflict,
			IsStaleHeartbeat:   card.IsStaleHeartbeat,
			CopyWorktreeText:   card.CopyWorktreeText,
		})
	}
	shell := buildNavShellForAuth(ctx, deps.Repo, res, navShellOpts{
		AgentsCount: &agentsCount,
		AgentsState: &agentsState,
	})
	renderTempl(w, ctx, http.StatusOK, views.AgentsPageWithExtra(views.AgentsPageData{
		Shell:            toViewNavShell(shell),
		ActorID:          res.Actor.ID,
		ActorName:        actorName,
		CSRFToken:        csrfToken,
		Filter:           filter,
		ReturnTo:         returnTo,
		AllCount:         len(allCards),
		WaitingCount:     waitingCount,
		WorkingCount:     workingCount,
		ConflictCount:    conflictCount,
		AllURL:           buildAgentsFilterURL("all"),
		WaitingURL:       buildAgentsFilterURL("waiting"),
		WorkingURL:       buildAgentsFilterURL("working"),
		ConflictsURL:     buildAgentsFilterURL("conflicts"),
		EmptyTitle:       emptyTitle,
		EmptyBody:        emptyBody,
		EmptyActionLabel: emptyActionLabel,
		EmptyActionURL:   emptyActionURL,
		Agents:           viewCards,
	}, views.AgentsPageExtra{
		StaleCount:  staleCount,
		StaleURL:    buildAgentsFilterURL("stale"),
		NextActions: nextActions,
	}, uiAssets.viewPaths()))
}
