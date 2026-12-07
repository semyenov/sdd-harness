package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type eventFeedItemView struct {
	Seq          int64
	Kind         string
	KindLabel    string
	Category     string
	DotClass     string
	Summary      string
	EntityID     string
	SpecID       string
	Revision     int64
	TargetPath   string
	TargetLabel  string
	CreatedAt    string
}

type eventsPageView struct {
	Shell          navShellView
	ActorID        string
	ActorName      string
	Category       string
	Query          string
	HasQuery       bool
	AllURL         string
	MailURL        string
	TasksURL       string
	SpecsURL       string
	SystemURL      string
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

func buildEventsURL(category, query string) string {
	v := url.Values{}
	if category != "" && category != "all" {
		v.Set("category", category)
	}
	if q := strings.TrimSpace(query); q != "" {
		v.Set("q", q)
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
			targetPath = "/p/" + url.PathEscape(entityID)
			targetLabel = "Открыть запрос (/p)"
		} else {
			targetPath = "/inbox?scope=all"
			targetLabel = "Открыть почту"
		}
		return "mail", "Ответ по запросу", "tg-dot-ok", targetPath, targetLabel
	case contracts.EventTaskMessagePosted:
		if taskID != "" {
			targetPath = "/t/" + url.PathEscape(taskID)
			targetLabel = "Открыть тред (/t)"
		} else {
			targetPath = "/inbox"
			targetLabel = "Открыть входящие"
		}
		return "mail", "Сообщение в треде", "tg-dot-accent", targetPath, targetLabel
	case contracts.EventWorkflowDecisionRecorded:
		if taskID != "" {
			targetPath = "/t/" + url.PathEscape(taskID)
			targetLabel = "Тред задачи (/t)"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "mail", "Формальное решение", "tg-dot-ok", targetPath, targetLabel
	case contracts.EventTaskCreated:
		if entityID != "" {
			targetPath = "/t/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу (/t)"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Создана задача", "tg-dot-accent", targetPath, targetLabel
	case contracts.EventTaskUpdated:
		if entityID != "" {
			targetPath = "/t/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу (/t)"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Обновлена задача", "tg-dot-accent", targetPath, targetLabel
	case contracts.EventTaskPinsUpdated:
		if entityID != "" {
			targetPath = "/t/" + url.PathEscape(entityID)
			targetLabel = "Открыть задачу (/t)"
		} else {
			targetPath = "/tasks"
			targetLabel = "К задачам"
		}
		return "tasks", "Обновлены закрепления задачи", "", targetPath, targetLabel
	case contracts.EventSpecUpdated:
		if specID != "" {
			targetPath = "/s/" + url.PathEscape(specID)
			targetLabel = "Открыть спецификацию (/s)"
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
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}

	ctx := req.Context()
	category := normalizeEventCategory(req.URL.Query().Get("category"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	queryLower := strings.ToLower(query)

	var sinceSeq int64
	if rel, ok := deps.Repo.(store.ReliabilityRepository); ok {
		if st, sErr := rel.GetStreamState(ctx); sErr == nil && st.HighWatermark > 400 {
			sinceSeq = st.HighWatermark - 400
			if sinceSeq < st.RetentionBoundary {
				sinceSeq = st.RetentionBoundary
			}
		}
	}

	rawEvents, err := deps.Repo.ListEventsSince(ctx, sinceSeq, 400)
	if err != nil {
		http.Error(w, "failed to load events", http.StatusInternalServerError)
		return
	}

	items := make([]eventFeedItemView, 0, len(rawEvents))
	// Показываем сначала самые свежие события, фильтруя каждое через canActorSeeEvent.
	for i := len(rawEvents) - 1; i >= 0; i-- {
		ev := rawEvents[i]
		if !canActorSeeEvent(ctx, deps.Repo, res.Actor, ev) {
			continue
		}
		evCat, label, dotCls, targetPath, targetLabel := classifyEventView(ev)
		if category != "all" && evCat != category {
			continue
		}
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
		if len(items) >= 120 {
			break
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
			AllURL:         buildEventsURL("all", query),
			MailURL:        buildEventsURL("mail", query),
			TasksURL:       buildEventsURL("tasks", query),
			SpecsURL:       buildEventsURL("specs", query),
			SystemURL:      buildEventsURL("system", query),
			ClearSearchURL: buildEventsURL(category, ""),
			Items:          items,
		})
	})
}
