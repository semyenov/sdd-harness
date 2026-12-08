package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func normalizeTaskStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "active", "in_review", "done", "todo", "in_progress", "archived":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesTaskStatusFilter(status contracts.TaskStatus, filter string) bool {
	switch filter {
	case "active":
		return status == contracts.TaskStatusTodo || status == contracts.TaskStatusInProgress || status == contracts.TaskStatusInReview
	case "in_review":
		return status == contracts.TaskStatusInReview
	case "done":
		return status == contracts.TaskStatusDone || status == contracts.TaskStatusArchived
	case "todo":
		return status == contracts.TaskStatusTodo
	case "in_progress":
		return status == contracts.TaskStatusInProgress
	case "archived":
		return status == contracts.TaskStatusArchived
	default:
		return true
	}
}

func matchesLiteralQuery(needle string, fields ...string) bool {
	if needle == "" {
		return true
	}
	for _, f := range fields {
		if f != "" && strings.Contains(strings.ToLower(f), needle) {
			return true
		}
	}
	return false
}

func buildListFilterURL(basePath, status, query string) string {
	v := url.Values{}
	if status != "" && status != "all" {
		v.Set("status", status)
	}
	if q := strings.TrimSpace(query); q != "" {
		v.Set("q", q)
	}
	if encoded := v.Encode(); encoded != "" {
		return basePath + "?" + encoded
	}
	return basePath
}

func buildTasksURL(status, query string) string {
	return buildListFilterURL("/tasks", status, query)
}

func buildTasksEmptyState(totalCount int, status, query, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" {
		return "Задачи еще не созданы.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории задач совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" {
		return "Ничего не найдено",
			"В выбранной категории задач пока нет.",
			"Показать все задачи",
			buildTasksURL("all", "")
	}
	return "Задачи еще не созданы.", "", "", ""
}

func handleGetTasksHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
			return loginPageTmpl.Execute(buf, nil)
		})
		return
	}
	ctx := req.Context()
	statusFilter := normalizeTaskStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	needle := strings.ToLower(query)

	isAdmin := res.Actor.Role == contracts.RoleAdmin
	tasks, err := deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 200})
	if err != nil {
		http.Error(w, "failed to list tasks", http.StatusInternalServerError)
		return
	}
	pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: isAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	if err != nil {
		http.Error(w, "failed to list action pages", http.StatusInternalServerError)
		return
	}
	msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: isAdmin,
		EnforceACL:    true,
		Limit:         500,
	})
	if err != nil {
		http.Error(w, "failed to list task messages", http.StatusInternalServerError)
		return
	}

	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		taskIDs = append(taskIDs, tasks[i].ID)
	}
	wfByID, wfErr := deps.Repo.ListWorkflows(ctx, taskIDs)
	if wfErr != nil || wfByID == nil {
		wfByID = make(map[string]store.Workflow)
	}

	openPagesByTask := make(map[string]int)
	totalPagesByTask := make(map[string]int)
	for _, p := range pages {
		if p.TaskID == "" {
			continue
		}
		totalPagesByTask[p.TaskID]++
		if p.Status == store.ActionPageStatusOpen {
			openPagesByTask[p.TaskID]++
		}
	}
	msgsByTask := make(map[string]int)
	for _, m := range msgs {
		if m.TaskID == "" {
			continue
		}
		msgsByTask[m.TaskID]++
	}

	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].UpdatedAt.Equal(tasks[j].UpdatedAt) {
			return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt)
		}
		return tasks[i].ID > tasks[j].ID
	})

	actorNames := loadActorNames(ctx, deps.Repo)
	openVisiblePages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	activeAgents, activeByTask := buildActiveAgentLeaseViews(ctx, deps.Repo, res, actorNames, openVisiblePages)
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}

	items := make([]taskOverviewItemView, 0, len(tasks))
	for _, t := range tasks {
		if !matchesTaskStatusFilter(t.Status, statusFilter) {
			continue
		}
		assigneeName := resolveActorName(actorNames, t.AssigneeActorID)
		createdByName := resolveActorName(actorNames, t.CreatedBy)
		if !matchesLiteralQuery(needle, t.TicketKey, t.Title, t.Description, t.ID, t.CreatedBy, createdByName, t.AssigneeActorID, assigneeName) {
			continue
		}
		wf := wfByID[t.ID]
		latestVer := latestWorkflowVersion(wf)
		reviewPath := ""
		if wf.Pending != nil {
			if preview, pErr := decisionBody(t.ID, wf); pErr == nil {
				reviewPath = "/r/" + t.ID + "?snapshot=" + store.HashBytes([]byte(preview))
			}
		}
		agentBadge := ""
		agentState := ""
		agentPhase := ""
		agentProgress := ""
		agentActivity := ""
		if ag, ok := activeByTask[t.ID]; ok {
			agentBadge = ag.AgentBadge
			agentState = ag.StateLabel
			agentPhase = ag.PhaseLabel
			agentProgress = ag.TaskProgress
			agentActivity = ag.ActivitySummary
		}
		items = append(items, taskOverviewItemView{
			ID:                  t.ID,
			TicketKey:           t.TicketKey,
			Title:               t.Title,
			Description:         truncateSnippet(stripMarkdownSnippetNoise(t.Description), 190),
			Status:              taskStatusLabel(t.Status),
			AssigneeActorID:     t.AssigneeActorID,
			AssigneeName:        assigneeName,
			CreatedBy:           t.CreatedBy,
			CreatedByName:       createdByName,
			LatestVersion:       latestVer,
			ThreadPath:          "/t/" + t.ID,
			ArchivePath:         "/inbox?scope=all&task_id=" + t.ID,
			ReviewPath:          reviewPath,
			OpenPageCount:       openPagesByTask[t.ID],
			TotalPageCount:      totalPagesByTask[t.ID],
			MessageCount:        msgsByTask[t.ID],
			ActiveAgentBadge:    agentBadge,
			ActiveAgentState:    agentState,
			ActiveAgentPhase:    agentPhase,
			ActiveAgentProgress: agentProgress,
			ActiveAgentActivity: agentActivity,
			UpdatedAt:           t.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	clearSearchURL := buildTasksURL(statusFilter, "")
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildTasksEmptyState(len(tasks), statusFilter, query, clearSearchURL)
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return tasksPageTmpl.Execute(buf, tasksOverviewPageView{
			Shell:               buildNavShellForAuth(req.Context(), deps.Repo, res),
			ActorID:             res.Actor.ID,
			ActorName:           actorName,
			CSRFToken:           csrfToken,
			ActiveAgents:        activeAgents,
			ActiveAgentsSummary: summarizeActiveAgents(activeAgents, ""),
			Status:              statusFilter,
			Query:               query,
			HasQuery:            query != "",
			AllURL:              buildTasksURL("all", query),
			ActiveURL:           buildTasksURL("active", query),
			InReviewURL:         buildTasksURL("in_review", query),
			DoneURL:             buildTasksURL("done", query),
			ClearSearchURL:      clearSearchURL,
			EmptyTitle:          emptyTitle,
			EmptyBody:           emptyBody,
			EmptyActionLabel:    emptyActionLabel,
			EmptyActionURL:      emptyActionURL,
			Items:               items,
		})
	})
}
