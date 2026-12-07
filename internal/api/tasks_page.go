package api

import (
	"bytes"
	"net/http"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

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
		if ag, ok := activeByTask[t.ID]; ok {
			agentBadge = ag.AgentBadge
			agentState = ag.StateLabel
		}
		items = append(items, taskOverviewItemView{
			ID:               t.ID,
			TicketKey:        t.TicketKey,
			Title:            t.Title,
			Description:      truncateSnippet(stripMarkdownSnippetNoise(t.Description), 190),
			Status:           taskStatusLabel(t.Status),
			AssigneeActorID:  t.AssigneeActorID,
			AssigneeName:     resolveActorName(actorNames, t.AssigneeActorID),
			CreatedBy:        t.CreatedBy,
			CreatedByName:    resolveActorName(actorNames, t.CreatedBy),
			LatestVersion:    latestVer,
			ThreadPath:       "/t/" + t.ID,
			ArchivePath:      "/inbox?scope=all&task_id=" + t.ID,
			ReviewPath:       reviewPath,
			OpenPageCount:    openPagesByTask[t.ID],
			TotalPageCount:   totalPagesByTask[t.ID],
			MessageCount:     msgsByTask[t.ID],
			ActiveAgentBadge: agentBadge,
			ActiveAgentState: agentState,
			UpdatedAt:        t.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	renderHTML(w, http.StatusOK, func(buf *bytes.Buffer) error {
		return tasksPageTmpl.Execute(buf, tasksOverviewPageView{
			Shell:               buildNavShellForAuth(req.Context(), deps.Repo, res),
			ActorID:             res.Actor.ID,
			ActorName:           actorName,
			CSRFToken:           csrfToken,
			ActiveAgents:        activeAgents,
			ActiveAgentsSummary: summarizeActiveAgents(activeAgents, ""),
			Items:               items,
		})
	})
}
