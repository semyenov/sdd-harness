package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	eventsScanWindow = 400
	eventsPageLimit  = 120
)

type eventFeedItemView struct {
	Seq         int64
	Kind        string
	KindLabel   string
	Category    string
	DotClass    string
	Summary     string
	EntityID    string
	SpecID      string
	Revision    int64
	TargetPath  string
	TargetLabel string
	CreatedAt   string
}

type eventsPageView struct {
	Shell          navShellView
	ActorID        string
	ActorName      string
	Category       string
	Query          string
	HasQuery       bool
	BeforeID       int64
	ScannedCount   int
	ShownCount     int
	WindowLimit    int
	WindowSummary  string
	EmptyTitle     string
	EmptyBody      string
	HasOlder       bool
	OlderURL       string
	LatestURL      string
	AllURL         string
	MailURL        string
	TasksURL       string
	SpecsURL       string
	SystemURL      string
	AllCount       int
	MailCount      int
	TasksCount     int
	SpecsCount     int
	SystemCount    int
	ClearSearchURL string
	Items          []eventFeedItemView
}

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
		return "mail", "Ответ по запросу", "tg-dot-ok", targetPath, targetLabel
	case contracts.EventTaskMessagePosted:
		if taskID != "" {
			targetPath = "/tasks/" + url.PathEscape(taskID)
			targetLabel = "Открыть тред"
		} else {
			targetPath = "/inbox"
			targetLabel = "Открыть входящие"
		}
		return "mail", "Сообщение в треде", "tg-dot-accent", targetPath, targetLabel
	case contracts.EventWorkflowDecisionRecorded:
		if taskID != "" {
			targetPath = "/tasks/" + url.PathEscape(taskID)
			targetLabel = "Тред задачи"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "mail", "Формальное решение", "tg-dot-ok", targetPath, targetLabel
	case contracts.EventTaskCreated:
		if entityID != "" {
			targetPath = "/tasks/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Создана задача", "tg-dot-accent", targetPath, targetLabel
	case contracts.EventTaskUpdated:
		if entityID != "" {
			targetPath = "/tasks/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Обновлена задача", "tg-dot-accent", targetPath, targetLabel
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
		return "specs", "Обновлена спецификация", "tg-dot-ok", targetPath, targetLabel
	case contracts.EventProposalCreated:
		return "specs", "Новое предложение", "tg-dot-warn", "/proposals", "К предложениям"
	case contracts.EventProposalRejected:
		return "specs", "Предложение отклонено", "tg-dot-danger", "/proposals", "К предложениям"
	case contracts.EventAgentLeaseUpdated:
		return "system", "Активность агента", "tg-dot-accent", "/inbox", "К активным агентам"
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
		http.Error(w, "failed to load events", http.StatusInternalServerError)
		return
	}
	hasMoreInStore := len(rawEvents) > eventsScanWindow
	if hasMoreInStore {
		rawEvents = rawEvents[:eventsScanWindow]
	}

	items := make([]eventFeedItemView, 0, min(len(rawEvents), eventsPageLimit))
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
		evCat, label, dotCls, targetPath, targetLabel := classifyEventView(ev)
		summary := strings.TrimSpace(ev.Summary)
		if summary == "" {
			summary = fmt.Sprintf("Событие %s", string(ev.Kind))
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
		items = append(items, eventFeedItemView{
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
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return eventsPageTmpl.Execute(buf, eventsPageView{
			Shell:          buildNavShellForAuth(ctx, deps.Repo, res),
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
		})
	})
}
