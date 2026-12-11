package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	eventsScanWindow = 400
	eventsPageLimit  = 120
)

func normalizeEventCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mail", "tasks", "specs", "system":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func buildEventsURL(category, query string, beforeID int64) string {
	v := url.Values{}
	if category != "" && category != "all" {
		v.Set("category", category)
	}
	if q := strings.TrimSpace(query); q != "" {
		v.Set("q", q)
	}
	if beforeID > 0 {
		v.Set("before_id", strconv.FormatInt(beforeID, 10))
	}
	if enc := v.Encode(); enc != "" {
		return "/events?" + enc
	}
	return "/events"
}

func eventPayloadCanonicalPath(ev contracts.Event) string {
	if ev.Payload == nil {
		return ""
	}
	for _, key := range []string{"web_url", "url_path", "page_path", "thread_path"} {
		if raw, ok := ev.Payload[key].(string); ok {
			if clean, err := contracts.ValidateCanonicalRelativePath(strings.TrimSpace(raw)); err == nil {
				return clean
			}
		}
	}
	return ""
}

func resolveEventTargetPathWithStore(ctx context.Context, repo store.Repository, ev contracts.Event, fallbackPath string) string {
	if p := eventPayloadCanonicalPath(ev); p != "" {
		return p
	}
	if repo == nil {
		return fallbackPath
	}
	entityID := strings.TrimSpace(ev.EntityID)
	specID := strings.TrimSpace(ev.SpecID)
	taskID := entityID
	if ev.Payload != nil {
		if rawTask, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(rawTask) != "" {
			taskID = strings.TrimSpace(rawTask)
		}
	}
	switch ev.Kind {
	case contracts.EventActionPageCreated, contracts.EventActionPageResponded, contracts.EventActionPageClosed:
		if entityID != "" {
			return resolveActionPageIDCanonicalURLWithFallback(ctx, repo, entityID)
		}
	case contracts.EventWorkflowDecisionRecorded:
		if ev.Payload != nil {
			if rawRev, ok := ev.Payload["review_id"].(string); ok && strings.TrimSpace(rawRev) != "" {
				revID := strings.TrimSpace(rawRev)
				var task *contracts.Task
				if rawTask, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(rawTask) != "" {
					if t, err := repo.GetTask(ctx, strings.TrimSpace(rawTask)); err == nil && t != nil {
						task = t
					}
				}
				return resolveReviewCanonicalURLWithFallback(ctx, repo, task, revID)
			}
			if rawTask, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(rawTask) != "" {
				return resolveTaskIDCanonicalURLWithFallback(ctx, repo, strings.TrimSpace(rawTask))
			}
		}
		if strings.HasPrefix(fallbackPath, "/reviews/") {
			return fallbackPath
		}
		if taskID != "" {
			return resolveTaskIDCanonicalURLWithFallback(ctx, repo, taskID)
		}
	case contracts.EventTaskMessagePosted, contracts.EventTaskHandoffUpdated:
		if taskID != "" {
			return resolveTaskIDCanonicalURLWithFallback(ctx, repo, taskID)
		}
	case contracts.EventTaskCreated, contracts.EventTaskUpdated, contracts.EventTaskPinsUpdated:
		if entityID != "" {
			return resolveTaskIDCanonicalURLWithFallback(ctx, repo, entityID)
		}
	case contracts.EventProposalCreated, contracts.EventProposalApproved, contracts.EventProposalRejected:
		propID := entityID
		if ev.Payload != nil {
			if rawProp, ok := ev.Payload["proposal_id"].(string); ok && strings.TrimSpace(rawProp) != "" {
				propID = strings.TrimSpace(rawProp)
			}
		}
		if propID != "" {
			if pr, err := repo.GetProposal(ctx, propID); err == nil && pr != nil {
				return resolveProposalCanonicalURLWithFallback(ctx, repo, pr)
			}
		}
	case contracts.EventSpecUpdated, contracts.EventContextUpdated:
		if specID != "" {
			if sp, err := repo.GetSpecBySlug(ctx, specID); err == nil && sp != nil {
				return resolveSpecCanonicalURLWithFallback(ctx, repo, sp)
			}
		}
	}
	return fallbackPath
}

func classifyEventView(ev contracts.Event) (category, label, dotClass, targetPath, targetLabel string) {
	entityID := strings.TrimSpace(ev.EntityID)
	specID := strings.TrimSpace(ev.SpecID)
	taskID := entityID
	if ev.Payload != nil {
		if rawTask, ok := ev.Payload["task_id"].(string); ok && strings.TrimSpace(rawTask) != "" {
			taskID = strings.TrimSpace(rawTask)
		}
	}

	switch ev.Kind {
	case contracts.EventActionPageResponded:
		if entityID != "" {
			targetPath = "/pages/" + url.PathEscape(entityID)
			targetLabel = "Открыть запрос"
		} else {
			targetPath = "/inbox?scope=all"
			targetLabel = "Открыть почту"
		}
		return "mail", "Ответ по запросу", "ctx-dot-ok", targetPath, targetLabel
	case contracts.EventTaskMessagePosted:
		if taskID != "" {
			targetPath = "/tasks/" + url.PathEscape(taskID)
			targetLabel = "Открыть тред"
		} else {
			targetPath = "/inbox"
			targetLabel = "Открыть входящие"
		}
		return "mail", "Сообщение в треде", "ctx-dot-accent", targetPath, targetLabel
	case contracts.EventWorkflowDecisionRecorded:
		if taskID != "" {
			targetPath = "/tasks/" + url.PathEscape(taskID)
			targetLabel = "Тред задачи"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "mail", "Формальное решение", "ctx-dot-ok", targetPath, targetLabel
	case contracts.EventTaskCreated:
		if entityID != "" {
			targetPath = "/tasks/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Создана задача", "ctx-dot-accent", targetPath, targetLabel
	case contracts.EventTaskUpdated:
		if entityID != "" {
			targetPath = "/tasks/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Обновлена задача", "ctx-dot-accent", targetPath, targetLabel
	case contracts.EventTaskPinsUpdated:
		if entityID != "" {
			targetPath = "/tasks/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Обновлены закрепления задачи", "", targetPath, targetLabel
	case contracts.EventSpecUpdated:
		if specID != "" {
			targetPath = "/specs/" + url.PathEscape(specID)
			targetLabel = "Открыть спецификацию"
		} else {
			targetPath = "/specs"
			targetLabel = "К спецификациям"
		}
		return "specs", "Обновлена спецификация", "ctx-dot-ok", targetPath, targetLabel
	case contracts.EventProposalCreated:
		return "specs", "Новое предложение", "ctx-dot-warn", "/proposals", "К предложениям"
	case contracts.EventProposalRejected:
		return "specs", "Предложение отклонено", "ctx-dot-danger", "/proposals", "К предложениям"
	case contracts.EventAgentLeaseUpdated:
		return "system", "Активность агента", "ctx-dot-accent", "/inbox", "К активным агентам"
	case contracts.EventContextUpdated:
		return "system", "Обновлен контекст", "", "/specs", "К спецификациям"
	case contracts.EventAdmissionRecorded:
		return "system", "Запись политики доступа", "", "", ""
	default:
		return "system", string(ev.Kind), "", "", ""
	}
}

func handleGetEventsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения событий из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}

	ctx := req.Context()
	category := normalizeEventCategory(req.URL.Query().Get("category"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	queryLower := strings.ToLower(query)

	var beforeID int64
	if rawBefore := strings.TrimSpace(req.URL.Query().Get("before_id")); rawBefore != "" {
		if parsed, pErr := strconv.ParseInt(rawBefore, 10, 64); pErr == nil && parsed > 0 {
			beforeID = parsed
		}
	}

	rawEvents, err := deps.Repo.ListEventsBefore(ctx, beforeID, eventsScanWindow+1)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	hasMoreInStore := len(rawEvents) > eventsScanWindow
	if hasMoreInStore {
		rawEvents = rawEvents[:eventsScanWindow]
	}

	activeRepo := resolveActiveRepo(req)
	repoResolver := newRepoScopeResolver(ctx, deps.Repo)
	items := make([]views.EventFeedItem, 0, min(len(rawEvents), eventsPageLimit))
	var allCount, mailCount, tasksCount, specsCount, systemCount int
	scanned := 0
	var lastScannedSeq int64
	reachedLimitEarly := false

	// rawEvents уже упорядочены от новых к старым (seq DESC); фильтруем каждое через canActorSeeEvent.
	for i, ev := range rawEvents {
		scanned = i + 1
		lastScannedSeq = ev.Seq
		if !canActorSeeEvent(ctx, deps.Repo, res.Actor, ev) {
			continue
		}
		if !repoResolver.MatchesStreamEvent(ev, activeRepo) {
			continue
		}
		evCat, label, dotCls, targetPath, targetLabel := classifyEventView(ev)
		if targetPath != "" {
			targetPath = resolveEventTargetPathWithStore(ctx, deps.Repo, ev, targetPath)
		}
		summary := strings.TrimSpace(ev.Summary)
		if summary == "" {
			summary = "Событие " + string(ev.Kind)
		}
		if queryLower != "" {
			haystack := strings.ToLower(strings.Join([]string{
				string(ev.Kind),
				label,
				summary,
				ev.EntityID,
				ev.SpecID,
			}, " "))
			if !strings.Contains(haystack, queryLower) {
				continue
			}
		}
		allCount++
		switch evCat {
		case "mail":
			mailCount++
		case "tasks":
			tasksCount++
		case "specs":
			specsCount++
		default:
			systemCount++
		}
		if category != "all" && evCat != category {
			continue
		}
		items = append(items, views.EventFeedItem{
			Seq:         ev.Seq,
			Kind:        string(ev.Kind),
			KindLabel:   label,
			Category:    evCat,
			DotClass:    dotCls,
			Summary:     summary,
			EntityID:    ev.EntityID,
			SpecID:      ev.SpecID,
			Revision:    ev.Revision,
			TargetPath:  targetPath,
			TargetLabel: targetLabel,
			CreatedAt:   ev.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC"),
		})
		if len(items) >= eventsPageLimit {
			if i+1 < len(rawEvents) {
				reachedLimitEarly = true
			}
			break
		}
	}

	hasOlder := lastScannedSeq > 0 && (reachedLimitEarly || hasMoreInStore)
	olderURL := ""
	if hasOlder {
		olderURL = buildEventsURL(category, query, lastScannedSeq)
	}
	latestURL := buildEventsURL(category, query, 0)

	var windowSummary string
	if beforeID > 0 {
		windowSummary = fmt.Sprintf("Поиск по недавним событиям (до #%d): просмотрено %d, показано %d", beforeID, scanned, len(items))
	} else {
		windowSummary = fmt.Sprintf("Поиск по недавним событиям (окно до %d): просмотрено %d, показано %d", eventsScanWindow, scanned, len(items))
	}

	emptyTitle := "Событий по выбранному фильтру пока нет."
	emptyBody := ""
	if len(items) == 0 {
		switch {
		case query != "" && hasOlder:
			emptyTitle = "В просмотренном окне совпадений не найдено."
			emptyBody = fmt.Sprintf("По запросу %q среди %d просмотренных событий записей нет. Нажмите \"Ранее\", чтобы проверить более старые события, или сбросьте поиск.", query, scanned)
		case query != "":
			emptyTitle = "Совпадений не найдено."
			emptyBody = fmt.Sprintf("По запросу %q среди всех доступных событий (%d просмотрено) записей нет.", query, scanned)
		case hasOlder:
			emptyTitle = "В этом окне подходящих событий нет."
			emptyBody = fmt.Sprintf("Просмотрено %d событий. Нажмите \"Ранее\", чтобы загрузить более старые записи.", scanned)
		case beforeID > 0:
			emptyTitle = "Более ранних событий нет."
			emptyBody = "Достигнуто начало доступного журнала событий."
		}
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	shell := buildNavShellForRequest(ctx, deps.Repo, res, req)
	renderTempl(w, ctx, http.StatusOK, views.EventsPage(views.EventsPageData{
		Shell:          toViewNavShell(shell),
		ActorID:        res.Actor.ID,
		ActorName:      actorName,
		Category:       category,
		Query:          query,
		HasQuery:       query != "",
		BeforeID:       beforeID,
		ScannedCount:   scanned,
		ShownCount:     len(items),
		WindowLimit:    eventsScanWindow,
		WindowSummary:  windowSummary,
		EmptyTitle:     emptyTitle,
		EmptyBody:      emptyBody,
		HasOlder:       hasOlder,
		OlderURL:       olderURL,
		LatestURL:      latestURL,
		AllURL:         buildEventsURL("all", query, 0),
		MailURL:        buildEventsURL("mail", query, 0),
		TasksURL:       buildEventsURL("tasks", query, 0),
		SpecsURL:       buildEventsURL("specs", query, 0),
		SystemURL:      buildEventsURL("system", query, 0),
		AllCount:       allCount,
		MailCount:      mailCount,
		TasksCount:     tasksCount,
		SpecsCount:     specsCount,
		SystemCount:    systemCount,
		ClearSearchURL: buildEventsURL(category, "", 0),
		Items:          items,
	}, uiAssets.viewPaths()))
}
