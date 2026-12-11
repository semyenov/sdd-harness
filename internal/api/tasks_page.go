package api

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func normalizeTaskView(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "waves") {
		return "waves"
	}
	return "list"
}

func buildTasksWavesURL() string {
	return "/tasks?view=waves"
}

func buildWavePageViews(report openspec.WavePlanReport) (string, []views.WaveNodeView, []views.WaveOverlapView, []string, int) {
	waveCols := computeWaveColumnNumbers(report.Waves)

	inCycle := make(map[string]bool)
	cycles := make([]string, 0, len(report.Cycles))
	for _, cyc := range report.Cycles {
		if len(cyc) == 0 {
			continue
		}
		cycles = append(cycles, strings.Join(cyc, " -> "))
		for _, name := range cyc {
			inCycle[name] = true
		}
	}

	hasConflict := make(map[string]bool)
	overlaps := make([]views.WaveOverlapView, 0, len(report.PathOverlaps))
	for _, ov := range report.PathOverlaps {
		hasConflict[ov.ChangeA] = true
		hasConflict[ov.ChangeB] = true
		overlaps = append(overlaps, views.WaveOverlapView{
			ChangeA: ov.ChangeA,
			ChangeB: ov.ChangeB,
			PathA:   ov.PathA,
			PathB:   ov.PathB,
		})
	}

	issueCount := len(cycles)
	nodes := make([]views.WaveNodeView, 0, len(report.Waves))
	for _, w := range report.Waves {
		conflict := hasConflict[w.Change]
		hasErr := w.ParseError != "" || len(w.MissingDependencies) > 0 || inCycle[w.Change]
		if w.ParseError != "" || len(w.MissingDependencies) > 0 {
			issueCount++
		}
		status := "Готова"
		tone := "ok"
		switch {
		case hasErr:
			status = "Ошибка"
			tone = "danger"
		case conflict:
			status = "Конфликт путей"
			tone = "danger"
		case !w.Ready:
			status = "Заблокирована"
			tone = "warn"
		}
		nodes = append(nodes, views.WaveNodeView{
			Change:              w.Change,
			Wave:                waveCols[w.Change],
			Status:              status,
			Tone:                tone,
			OwnedPaths:          append([]string(nil), w.OwnedPaths...),
			DependsOn:           append([]string(nil), w.DependsOn...),
			BlockedBy:           append([]string(nil), w.BlockedBy...),
			MissingDependencies: append([]string(nil), w.MissingDependencies...),
			ParseError:          w.ParseError,
			HasConflict:         conflict,
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Wave != nodes[j].Wave {
			return nodes[i].Wave < nodes[j].Wave
		}
		return nodes[i].Change < nodes[j].Change
	})

	svg := renderWaveGraphSVG(report)
	return svg, nodes, overlaps, cycles, issueCount
}

func normalizeTaskStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "active", "in_review", "done", "todo", "in_progress", "archived":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func taskFilterStatuses(filter string) []contracts.TaskStatus {
	switch filter {
	case "active":
		return []contracts.TaskStatus{
			contracts.TaskStatusTodo,
			contracts.TaskStatusInProgress,
			contracts.TaskStatusInReview,
		}
	case "in_review":
		return []contracts.TaskStatus{contracts.TaskStatusInReview}
	case "done":
		return []contracts.TaskStatus{
			contracts.TaskStatusDone,
			contracts.TaskStatusArchived,
		}
	case "todo":
		return []contracts.TaskStatus{contracts.TaskStatusTodo}
	case "in_progress":
		return []contracts.TaskStatus{contracts.TaskStatusInProgress}
	case "archived":
		return []contracts.TaskStatus{contracts.TaskStatusArchived}
	default:
		return nil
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

func isTasksListPartialRequest(req *http.Request) bool {
	if !strings.EqualFold(strings.TrimSpace(req.Header.Get("HX-Request")), "true") {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(req.Header.Get("HX-Boosted")), "true") {
		return false
	}
	target := strings.TrimPrefix(strings.TrimSpace(req.Header.Get("HX-Target")), "#")
	return target == "tasks-list-wrap"
}

func handleGetTasksHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	viewMode := normalizeTaskView(req.URL.Query().Get("view"))
	statusFilter := normalizeTaskStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	isAdmin := res.Actor.Role == contracts.RoleAdmin

	var waveReport openspec.WavePlanReport
	if deps.WavePlanProvider != nil {
		if rep, wErr := deps.WavePlanProvider(ctx); wErr == nil {
			waveReport = rep
		}
	}
	waveSVG, waveNodes, waveOverlaps, waveCycles, waveIssueCount := buildWavePageViews(waveReport)

	if viewMode == "waves" {
		csrfToken := ""
		if res.Session != nil {
			csrfToken = res.Session.CSRFToken
		}
		actorName := strings.TrimSpace(res.Actor.Name)
		if actorName == "" {
			actorName = res.Actor.ID
		}
		pageData := views.TasksPageData{
			Shell:             toViewNavShell(buildNavShellForRequest(ctx, deps.Repo, res, req)),
			ActorID:           res.Actor.ID,
			ActorName:         actorName,
			CSRFToken:         csrfToken,
			View:              "waves",
			ListViewURL:       buildTasksURL(statusFilter, query),
			WavesViewURL:      buildTasksWavesURL(),
			WaveCount:         len(waveNodes),
			WaveConflictCount: len(waveOverlaps),
			WaveIssueCount:    waveIssueCount,
			WaveGraphSVG:      waveSVG,
			WaveNodes:         waveNodes,
			WaveOverlaps:      waveOverlaps,
			WaveCycles:        waveCycles,
			Status:            statusFilter,
			Query:             query,
		}
		renderTempl(w, ctx, http.StatusOK, views.TasksPage(pageData, uiAssets.viewPaths()))
		return
	}

	allTasks, err := deps.Repo.ListTasks(ctx, store.TaskFilter{
		Query: query,
		Limit: 200,
	})
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	activeRepo := resolveActiveRepo(req)
	repoResolver := newRepoScopeResolver(ctx, deps.Repo)
	if activeRepo != "" {
		scopedTasks := make([]contracts.Task, 0, len(allTasks))
		for _, t := range allTasks {
			if repoResolver.MatchesTaskRecord(t, activeRepo) {
				scopedTasks = append(scopedTasks, t)
			}
		}
		allTasks = scopedTasks
	}

	var allCount, activeCount, inReviewCount, doneCount int
	allowedStatuses := make(map[contracts.TaskStatus]bool)
	for _, st := range taskFilterStatuses(statusFilter) {
		allowedStatuses[st] = true
	}
	tasks := allTasks[:0:0]
	for _, t := range allTasks {
		allCount++
		switch t.Status {
		case contracts.TaskStatusTodo, contracts.TaskStatusInProgress:
			activeCount++
		case contracts.TaskStatusInReview:
			activeCount++
			inReviewCount++
		case contracts.TaskStatusDone, contracts.TaskStatusArchived:
			doneCount++
		}
		if len(allowedStatuses) == 0 || allowedStatuses[t.Status] {
			tasks = append(tasks, t)
		}
	}

	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].UpdatedAt.Equal(tasks[j].UpdatedAt) {
			return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt)
		}
		return tasks[i].ID > tasks[j].ID
	})

	taskIDs := make([]string, 0, len(tasks))
	for i := range tasks {
		taskIDs = append(taskIDs, tasks[i].ID)
	}

	openPagesByTask := make(map[string]int)
	totalPagesByTask := make(map[string]int)
	msgsByTask := make(map[string]int)
	wfByID := make(map[string]store.Workflow)
	var actorNames map[string]string
	var activeByTask map[string]activeAgentLeaseView

	if len(taskIDs) > 0 {
		pages, err := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
			TaskIDs:       taskIDs,
			ViewerActorID: res.Actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         200,
		})
		if err != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		msgs, err := deps.Repo.ListTaskMessages(ctx, store.TaskMessageFilter{
			TaskIDs:       taskIDs,
			ViewerActorID: res.Actor.ID,
			ViewerIsAdmin: isAdmin,
			EnforceACL:    true,
			Limit:         500,
		})
		if err != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if loadedWF, wfErr := deps.Repo.ListWorkflows(ctx, taskIDs); wfErr == nil && loadedWF != nil {
			wfByID = loadedWF
		}

		openVisiblePages := make([]store.ActionPage, 0, len(pages))
		for _, p := range pages {
			if p.TaskID == "" {
				continue
			}
			totalPagesByTask[p.TaskID]++
			if p.Status == store.ActionPageStatusOpen {
				openPagesByTask[p.TaskID]++
				openVisiblePages = append(openVisiblePages, p)
			}
		}
		for _, m := range msgs {
			if m.TaskID == "" {
				continue
			}
			msgsByTask[m.TaskID]++
		}

		actorNames = loadActorNames(ctx, deps.Repo)
		_, activeByTask = buildActiveAgentLeaseViews(ctx, deps.Repo, res, actorNames, openVisiblePages)
	}

	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}

	routeScope, hasRouteScope := resolvedRouteScopeFromCtx(ctx)
	items := make([]views.TaskOverviewItem, 0, len(tasks))
	for _, t := range tasks {
		assigneeName := resolveActorName(actorNames, t.AssigneeActorID)
		createdByName := resolveActorName(actorNames, t.CreatedBy)
		wf := wfByID[t.ID]
		latestVer := latestWorkflowVersion(wf)
		threadPath := "/tasks/" + t.ID
		reviewBasePath := "/reviews/" + t.ID
		if hasRouteScope && routeScope.Mode == routeScopeExplicit && routeScope.ProjectID != "" {
			leaf := taskCanonicalLeaf(&t)
			if p, pErr := contracts.URLProjectTask(routeScope.ProjectID, leaf); pErr == nil {
				threadPath = p
			}
			if r, rErr := contracts.URLProjectReview(routeScope.ProjectID, leaf); rErr == nil {
				reviewBasePath = r
			}
		}
		reviewPath := ""
		if wf.Pending != nil {
			if preview, pErr := decisionBody(t.ID, wf); pErr == nil {
				reviewPath = reviewBasePath + "?snapshot=" + store.HashBytes([]byte(preview))
			}
		}
		agentBadge := ""
		agentState := ""
		agentPhase := ""
		agentProgress := ""
		agentActivity := ""
		if t.Status != contracts.TaskStatusDone && t.Status != contracts.TaskStatusArchived {
			if ag, ok := activeByTask[t.ID]; ok {
				agentBadge = ag.AgentBadge
				agentState = ag.StateLabel
				agentPhase = ag.PhaseLabel
				agentProgress = ag.TaskProgress
				agentActivity = ag.ActivitySummary
			}
		}
		items = append(items, views.TaskOverviewItem{
			ID:                  t.ID,
			TicketKey:           t.TicketKey,
			RepoID:              repoResolver.PrimaryTaskRepo(t.ID),
			Title:               t.Title,
			Description:         truncateSnippet(stripMarkdownSnippetNoise(t.Description), 190),
			Status:              taskStatusLabel(t.Status),
			AssigneeActorID:     t.AssigneeActorID,
			AssigneeName:        assigneeName,
			CreatedBy:           t.CreatedBy,
			CreatedByName:       createdByName,
			LatestVersion:       latestVer,
			ThreadPath:          threadPath,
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
	pageData := views.TasksPageData{
		ActorID:           res.Actor.ID,
		ActorName:         actorName,
		CSRFToken:         csrfToken,
		View:              "list",
		ListViewURL:       buildTasksURL(statusFilter, query),
		WavesViewURL:      buildTasksWavesURL(),
		WaveCount:         len(waveNodes),
		WaveConflictCount: len(waveOverlaps),
		WaveIssueCount:    waveIssueCount,
		Status:            statusFilter,
		Query:             query,
		HasQuery:          query != "",
		AllURL:            buildTasksURL("all", query),
		ActiveURL:         buildTasksURL("active", query),
		InReviewURL:       buildTasksURL("in_review", query),
		DoneURL:           buildTasksURL("done", query),
		AllCount:          allCount,
		ActiveCount:       activeCount,
		InReviewCount:     inReviewCount,
		DoneCount:         doneCount,
		ClearSearchURL:    clearSearchURL,
		EmptyTitle:        emptyTitle,
		EmptyBody:         emptyBody,
		EmptyActionLabel:  emptyActionLabel,
		EmptyActionURL:    emptyActionURL,
		Items:             items,
	}

	if isTasksListPartialRequest(req) {
		renderTempl(w, ctx, http.StatusOK, views.TasksListPartial(pageData))
		return
	}

	pageData.Shell = toViewNavShell(buildNavShellForRequest(ctx, deps.Repo, res, req))
	renderTempl(w, ctx, http.StatusOK, views.TasksPage(pageData, uiAssets.viewPaths()))
}
