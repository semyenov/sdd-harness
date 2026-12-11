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
)

const (
	timelineScanWindow = 400
	timelinePageLimit  = 120
)

func normalizeTimelineMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "all") {
		return "all"
	}
	return "important"
}

func buildTimelineURL(mode string, beforeID int64) string {
	v := url.Values{}
	if normalizeTimelineMode(mode) == "all" {
		v.Set("mode", "all")
	}
	if beforeID > 0 {
		v.Set("before_id", strconv.FormatInt(beforeID, 10))
	}
	if enc := v.Encode(); enc != "" {
		return "/timeline?" + enc
	}
	return "/timeline"
}

type timelineClassification struct {
	Label       string
	Tone        string // ok | warn | accent | danger | neutral
	TargetPath  string
	TargetLabel string
	IsImportant bool
	IsSystem    bool
}

func classifyTimelineEvent(ev contracts.Event) timelineClassification {
	entityID := strings.TrimSpace(ev.EntityID)
	specID := strings.TrimSpace(ev.SpecID)
	taskID := entityID
	reviewID := ""
	proposalID := ""
	if ev.Payload != nil {
		if rawTask, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(rawTask) != "" {
			taskID = strings.TrimSpace(rawTask)
		}
		if rawReview, ok := ev.Payload["review_id"].(string); ok && strings.TrimSpace(rawReview) != "" {
			reviewID = strings.TrimSpace(rawReview)
		}
		if rawProposal, ok := ev.Payload["proposal_id"].(string); ok && strings.TrimSpace(rawProposal) != "" {
			proposalID = strings.TrimSpace(rawProposal)
		}
	}

	kindStr := strings.ToLower(strings.TrimSpace(string(ev.Kind)))
	summaryLower := strings.ToLower(strings.TrimSpace(ev.Summary))

	// Technical noise / L0 transitions hidden in "important" mode.
	if kindStr == "git.doc_updated" || kindStr == "source.synced" {
		return timelineClassification{
			Label:       "Синхронизация",
			Tone:        "neutral",
			IsImportant: false,
			IsSystem:    true,
		}
	}

	switch ev.Kind {
	case contracts.EventProposalApproved:
		path := "/proposals"
		if proposalID != "" {
			path = "/proposals/" + url.PathEscape(proposalID)
		} else if entityID != "" {
			path = "/proposals/" + url.PathEscape(entityID)
		}
		return timelineClassification{
			Label:       "Предложение утверждено",
			Tone:        "ok",
			TargetPath:  path,
			TargetLabel: "Предложение",
			IsImportant: true,
		}
	case contracts.EventProposalRejected:
		path := "/proposals"
		if proposalID != "" {
			path = "/proposals/" + url.PathEscape(proposalID)
		} else if entityID != "" {
			path = "/proposals/" + url.PathEscape(entityID)
		}
		return timelineClassification{
			Label:       "Предложение отклонено",
			Tone:        "danger",
			TargetPath:  path,
			TargetLabel: "Предложение",
			IsImportant: true,
		}
	case contracts.EventProposalCreated:
		path := "/proposals"
		if proposalID != "" {
			path = "/proposals/" + url.PathEscape(proposalID)
		} else if entityID != "" {
			path = "/proposals/" + url.PathEscape(entityID)
		}
		return timelineClassification{
			Label:       "Новое предложение",
			Tone:        "warn",
			TargetPath:  path,
			TargetLabel: "Предложение",
			IsImportant: true,
		}
	case contracts.EventWorkflowDecisionRecorded:
		tone := "ok"
		if strings.Contains(summaryLower, "reject") || strings.Contains(summaryLower, "отклон") || strings.Contains(summaryLower, "конфликт") {
			tone = "danger"
		}
		path := "/tasks"
		label := "К задачам"
		if reviewID != "" {
			path = "/reviews/" + url.PathEscape(reviewID)
			label = "Ревью"
		} else if taskID != "" {
			path = "/tasks/" + url.PathEscape(taskID)
			label = "Задача"
		}
		return timelineClassification{
			Label:       "Решение",
			Tone:        tone,
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventActionPageCreated:
		path := "/inbox"
		label := "Входящие"
		if entityID != "" {
			path = "/pages/" + url.PathEscape(entityID)
			label = "Чекпоинт"
		}
		return timelineClassification{
			Label:       "Чекпоинт / запрос",
			Tone:        "warn",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventActionPageResponded:
		path := "/inbox"
		label := "Входящие"
		if entityID != "" {
			path = "/pages/" + url.PathEscape(entityID)
			label = "Запрос"
		}
		return timelineClassification{
			Label:       "Ответ по чекпоинту",
			Tone:        "ok",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventActionPageClosed:
		path := "/inbox"
		label := "Входящие"
		if entityID != "" {
			path = "/pages/" + url.PathEscape(entityID)
			label = "Запрос"
		}
		return timelineClassification{
			Label:       "Запрос закрыт",
			Tone:        "ok",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventTaskMessagePosted:
		path := "/tasks"
		label := "К задачам"
		if taskID != "" {
			path = "/tasks/" + url.PathEscape(taskID)
			label = "Тред"
		}
		return timelineClassification{
			Label:       "Вопрос / сообщение",
			Tone:        "accent",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventTaskCreated:
		path := "/tasks"
		label := "К задачам"
		if entityID != "" {
			path = "/tasks/" + url.PathEscape(entityID)
			label = "Задача"
		}
		return timelineClassification{
			Label:       "Создана задача",
			Tone:        "accent",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventTaskUpdated:
		path := "/tasks"
		label := "К задачам"
		if entityID != "" {
			path = "/tasks/" + url.PathEscape(entityID)
			label = "Задача"
		}
		tone := "accent"
		if strings.Contains(summaryLower, "done") || strings.Contains(summaryLower, "смерж") || strings.Contains(summaryLower, "merged") || strings.Contains(summaryLower, "заверш") {
			tone = "ok"
		} else if strings.Contains(summaryLower, "conflict") || strings.Contains(summaryLower, "конфликт") || strings.Contains(summaryLower, "blocked") {
			tone = "danger"
		} else if strings.Contains(summaryLower, "review") || strings.Contains(summaryLower, "ожидан") || strings.Contains(summaryLower, "waiting") {
			tone = "warn"
		}
		isL0Noise := strings.Contains(summaryLower, "l0") || strings.Contains(summaryLower, "heartbeat")
		return timelineClassification{
			Label:       "Веха задачи",
			Tone:        tone,
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: !isL0Noise,
			IsSystem:    isL0Noise,
		}
	case contracts.EventTaskHandoffUpdated:
		path := "/tasks"
		label := "К задачам"
		if taskID != "" {
			path = "/tasks/" + url.PathEscape(taskID)
			label = "Задача"
		}
		return timelineClassification{
			Label:       "Передача задачи",
			Tone:        "warn",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventSpecUpdated:
		path := "/specs"
		label := "Спецификации"
		if specID != "" {
			path = "/specs/" + url.PathEscape(specID)
			label = "Спецификация"
		}
		return timelineClassification{
			Label:       "Обновлена спецификация",
			Tone:        "ok",
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: true,
		}
	case contracts.EventAgentLeaseUpdated:
		path := "/agents"
		label := "Агенты"
		if taskID != "" && taskID != entityID {
			path = "/tasks/" + url.PathEscape(taskID)
			label = "Задача"
		}
		tone := "accent"
		important := false
		if strings.Contains(summaryLower, "conflict") || strings.Contains(summaryLower, "конфликт") {
			tone = "danger"
			important = true
		} else if strings.Contains(summaryLower, "waiting") || strings.Contains(summaryLower, "чекпоинт") {
			tone = "warn"
			important = true
		}
		return timelineClassification{
			Label:       "Активность агента",
			Tone:        tone,
			TargetPath:  path,
			TargetLabel: label,
			IsImportant: important,
			IsSystem:    !important,
		}
	case contracts.EventTaskPinsUpdated:
		path := "/tasks"
		if entityID != "" {
			path = "/tasks/" + url.PathEscape(entityID)
		}
		return timelineClassification{
			Label:       "Закрепления задачи",
			Tone:        "neutral",
			TargetPath:  path,
			TargetLabel: "Задача",
			IsImportant: false,
			IsSystem:    true,
		}
	case contracts.EventContextUpdated:
		path := "/specs"
		if specID != "" {
			path = "/specs/" + url.PathEscape(specID)
		}
		return timelineClassification{
			Label:       "Обновлен контекст",
			Tone:        "neutral",
			TargetPath:  path,
			TargetLabel: "Спецификация",
			IsImportant: false,
			IsSystem:    true,
		}
	case contracts.EventAdmissionRecorded:
		return timelineClassification{
			Label:       "Политика доступа",
			Tone:        "neutral",
			IsImportant: false,
			IsSystem:    true,
		}
	default:
		return timelineClassification{
			Label:       string(ev.Kind),
			Tone:        "neutral",
			IsImportant: false,
			IsSystem:    true,
		}
	}
}

func timelineTimeBucket(now, ts time.Time) (key, label string) {
	nowUTC := now.UTC()
	tsUTC := ts.UTC()
	diff := nowUTC.Sub(tsUTC)
	if diff < 10*time.Minute {
		return "now", "Сейчас"
	}
	if diff < time.Hour {
		return "hour", "Последний час"
	}
	nowY, nowM, nowD := nowUTC.Date()
	tsY, tsM, tsD := tsUTC.Date()
	if nowY == tsY && nowM == tsM && nowD == tsD {
		return "today", "Сегодня"
	}
	yest := nowUTC.AddDate(0, 0, -1)
	yY, yM, yD := yest.Date()
	if yY == tsY && yM == tsM && yD == tsD {
		return "yesterday", "Вчера"
	}
	return "earlier", "Ранее"
}

func formatTimelineShortTime(now, ts time.Time) string {
	nowUTC := now.UTC()
	tsUTC := ts.UTC()
	diff := nowUTC.Sub(tsUTC)
	switch {
	case diff < time.Minute:
		return "только что"
	case diff < time.Hour:
		return fmt.Sprintf("%d мин назад", int(diff.Minutes()))
	case nowUTC.Year() == tsUTC.Year() && nowUTC.YearDay() == tsUTC.YearDay():
		return tsUTC.Format("15:04 UTC")
	default:
		return tsUTC.Format("02.01 15:04 UTC")
	}
}

func buildTimelineGroups(now time.Time, nodes []views.TimelineNode, timestamps []time.Time, collapseSystem bool) []views.TimelineGroup {
	order := []struct {
		key   string
		label string
	}{
		{"now", "Сейчас"},
		{"hour", "Последний час"},
		{"today", "Сегодня"},
		{"yesterday", "Вчера"},
		{"earlier", "Ранее"},
	}
	buckets := make(map[string][]views.TimelineNode, len(order))
	for i, node := range nodes {
		k, _ := timelineTimeBucket(now, timestamps[i])
		list := buckets[k]
		if collapseSystem && node.IsSystem && len(list) > 0 {
			last := &list[len(list)-1]
			if last.IsSystem && last.Kind == node.Kind {
				if last.CollapsedCount < 1 {
					last.CollapsedCount = 1
				}
				last.CollapsedCount++
				buckets[k] = list
				continue
			}
		}
		buckets[k] = append(list, node)
	}
	out := make([]views.TimelineGroup, 0, len(order))
	for _, b := range order {
		if len(buckets[b.key]) == 0 {
			continue
		}
		out = append(out, views.TimelineGroup{
			Key:   b.key,
			Label: b.label,
			Nodes: buckets[b.key],
		})
	}
	return out
}

func handleGetTimelineHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения событий из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	ctx := req.Context()
	mode := normalizeTimelineMode(req.URL.Query().Get("mode"))
	var beforeID int64
	if rawBefore := strings.TrimSpace(req.URL.Query().Get("before_id")); rawBefore != "" {
		if parsed, pErr := strconv.ParseInt(rawBefore, 10, 64); pErr == nil && parsed > 0 {
			beforeID = parsed
		}
	}

	rawEvents, err := deps.Repo.ListEventsBefore(ctx, beforeID, timelineScanWindow+1)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	hasMoreInStore := len(rawEvents) > timelineScanWindow
	if hasMoreInStore {
		rawEvents = rawEvents[:timelineScanWindow]
	}

	activeRepo := resolveActiveRepo(req)
	repoResolver := newRepoScopeResolver(ctx, deps.Repo)
	now := time.Now().UTC()
	nodes := make([]views.TimelineNode, 0, min(len(rawEvents), timelinePageLimit))
	timestamps := make([]time.Time, 0, min(len(rawEvents), timelinePageLimit))
	var importantCount, allCount int
	var lastScannedSeq int64
	reachedLimitEarly := false

	for i, ev := range rawEvents {
		lastScannedSeq = ev.Seq
		if !canActorSeeEvent(ctx, deps.Repo, res.Actor, ev) {
			continue
		}
		if !repoResolver.MatchesStreamEvent(ev, activeRepo) {
			continue
		}
		cls := classifyTimelineEvent(ev)
		if cls.TargetPath != "" {
			cls.TargetPath = resolveEventTargetPathWithStore(ctx, deps.Repo, ev, cls.TargetPath)
		}
		allCount++
		if cls.IsImportant {
			importantCount++
		}
		if mode == "important" && !cls.IsImportant {
			continue
		}
		summary := strings.TrimSpace(ev.Summary)
		if summary == "" {
			summary = "Событие " + string(ev.Kind)
		}
		nodes = append(nodes, views.TimelineNode{
			Seq:            ev.Seq,
			Kind:           string(ev.Kind),
			KindLabel:      cls.Label,
			Tone:           cls.Tone,
			Summary:        summary,
			TargetPath:     cls.TargetPath,
			TargetLabel:    cls.TargetLabel,
			TimeLabel:      formatTimelineShortTime(now, ev.CreatedAt),
			TimeExact:      ev.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC"),
			CollapsedCount: 1,
			IsSystem:       cls.IsSystem,
		})
		timestamps = append(timestamps, ev.CreatedAt)
		if len(nodes) >= timelinePageLimit {
			if i+1 < len(rawEvents) {
				reachedLimitEarly = true
			}
			break
		}
	}

	groups := buildTimelineGroups(now, nodes, timestamps, mode == "all")
	hasOlder := lastScannedSeq > 0 && (reachedLimitEarly || hasMoreInStore)
	olderURL := ""
	if hasOlder {
		olderURL = buildTimelineURL(mode, lastScannedSeq)
	}

	emptyTitle := "Важных событий пока нет."
	emptyBody := "Здесь появятся решения, чекпоинты, предложения, вопросы и ключевые вехи задач."
	if mode == "all" {
		emptyTitle = "Событий пока нет."
		emptyBody = "Как только команда или агенты начнут работу, хронология появится здесь."
	}

	shell := buildNavShellForRequest(ctx, deps.Repo, res, req)
	renderTempl(w, ctx, http.StatusOK, views.TimelinePage(views.TimelinePageData{
		Shell:          toViewNavShell(shell),
		Mode:           mode,
		ImportantURL:   buildTimelineURL("important", 0),
		AllURL:         buildTimelineURL("all", 0),
		ImportantCount: importantCount,
		AllCount:       allCount,
		BeforeID:       beforeID,
		HasOlder:       hasOlder,
		OlderURL:       olderURL,
		LatestURL:      buildTimelineURL(mode, 0),
		Groups:         groups,
		EmptyTitle:     emptyTitle,
		EmptyBody:      emptyBody,
	}, uiAssets.viewPaths()))
}
