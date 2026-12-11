package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerUnifiedURLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/projects", func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectsDirectoryHTML(w, req, deps)
	})

	// Project-scoped routes (guarded per-method so non-GET/POST methods on static L1 routes still return 405).
	r.Get("/{project}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectOverviewHTML(w, req, deps)
	}))
	r.Get("/{project}/tasks", guardProject(deps, withProjectScopedHandler(deps, handleGetTasksHTML)))
	r.Get("/{project}/tasks/{key_or_id}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectTaskHTML(w, req, deps)
	}))
	r.Post("/{project}/tasks/{key_or_id}/reply", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handlePostProjectTaskReplyHTML(w, req, deps)
	}))
	r.Post("/{project}/tasks/{key_or_id}/subscription", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handlePostProjectTaskSubscriptionHTML(w, req, deps)
	}))
	r.Get("/{project}/architecture", guardProject(deps, withProjectScopedHandler(deps, handleGetArchitectureHTML)))
	r.Get("/{project}/specs", guardProject(deps, withProjectScopedHandler(deps, handleGetSpecsHTML)))
	r.Get("/{project}/adrs", guardProject(deps, withProjectScopedHandler(deps, handleGetADRsHTML)))
	r.Get("/{project}/adrs/{id}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectADRDetailHTML(w, req, deps)
	}))
	r.Get("/{project}/proposals", guardProject(deps, withProjectScopedHandler(deps, handleGetProposalsHTML)))
	r.Get("/{project}/proposals/{id}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectProposalDetailHTML(w, req, deps)
	}))
	r.Get("/{project}/pages/{id}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectActionPageHTML(w, req, deps)
	}))
	r.Get("/{project}/reviews/{key_or_id}", guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetProjectReviewHTML(w, req, deps)
	}))
	r.Get("/{project}/agents", guardProject(deps, withProjectScopedHandler(deps, handleGetAgentsHTML)))
	r.Get("/{project}/events", guardProject(deps, withProjectScopedHandler(deps, handleGetEventsHTML)))
	r.Get("/{project}/timeline", guardProject(deps, withProjectScopedHandler(deps, handleGetTimelineHTML)))

	// Repository-scoped routes (guarded by ValidateProjectSegment + ValidateRepoSlug).
	r.Get("/{project}/{repo}", guardProjectRepo(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetRepoOverviewHTML(w, req, deps)
	}))
	r.Get("/{project}/{repo}/architecture", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetArchitectureHTML)))
	r.Get("/{project}/{repo}/specs", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetSpecsHTML)))
	r.Get("/{project}/{repo}/specs/{slug}", guardProjectRepo(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetRepoSpecDetailHTML(w, req, deps)
	}))
	r.Get("/{project}/{repo}/specs/{slug}/revisions/{rev}", guardProjectRepo(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetRepoSpecRevisionHTML(w, req, deps)
	}))
	r.Get("/{project}/{repo}/adrs", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetADRsHTML)))
	r.Get("/{project}/{repo}/adrs/{id}", guardProjectRepo(deps, func(w http.ResponseWriter, req *http.Request) {
		handleGetRepoADRDetailHTML(w, req, deps)
	}))
	r.Get("/{project}/{repo}/tasks", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetTasksHTML)))
	r.Get("/{project}/{repo}/proposals", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetProposalsHTML)))
	r.Get("/{project}/{repo}/agents", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetAgentsHTML)))
	r.Get("/{project}/{repo}/events", guardProjectRepo(deps, withRepoScopedHandler(deps, handleGetEventsHTML)))
}

func withProjectScopedHandler(deps Dependencies, next func(http.ResponseWriter, *http.Request, Dependencies)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, req.Context())
			return
		}
		project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
		_, exists, rErr := resolveProjectExists(req.Context(), deps.Repo, project)
		if rErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if !exists {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Проект не найден.")
			return
		}
		scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
			Mode:      routeScopeExplicit,
			ProjectID: project,
			ActiveVal: "project:" + project,
		}))
		next(w, scopedReq, deps)
	}
}

func withRepoScopedHandler(deps Dependencies, next func(http.ResponseWriter, *http.Request, Dependencies)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, req.Context())
			return
		}
		project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
		repoSlug := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "repo")))
		repoRec, rErr := resolveProjectRepo(req.Context(), deps.Repo, project, repoSlug)
		if rErr != nil {
			if errors.Is(rErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Репозиторий не найден.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
			Mode:      routeScopeExplicit,
			ProjectID: project,
			RepoSlug:  repoSlug,
			RepoID:    repoRec.RepoID,
			ActiveVal: repoRec.RepoID,
		}))
		next(w, scopedReq, deps)
	}
}

func handleGetProjectsDirectoryHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	repos, err := deps.Repo.ListRepositories(ctx)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	byProject := make(map[string][]views.ProjectDirectoryRepoItem)
	for _, rec := range repos {
		proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
		if proj == "" {
			proj = extractRepoProjectID(rec)
		}
		if err := contracts.ValidateProjectSegment(proj); err != nil {
			continue
		}
		slug := strings.ToLower(strings.TrimSpace(rec.RepoSlug))
		if slug == "" {
			slug = contracts.DeriveRepoSlug(rec.RepoID)
		}
		repoURL, uErr := contracts.URLRepo(proj, slug)
		if uErr != nil {
			continue
		}
		byProject[proj] = append(byProject[proj], views.ProjectDirectoryRepoItem{
			RepoID:      rec.RepoID,
			RepoSlug:    slug,
			DisplayName: rec.DisplayName,
			Stack:       rec.Stack,
			Kind:        rec.Kind,
			URLPath:     repoURL,
		})
	}
	// Also surface projects that have tasks or ADRs even without registered repositories yet.
	if tasks, tErr := deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 500}); tErr == nil {
		for _, t := range tasks {
			pk := strings.ToLower(strings.TrimSpace(t.ProjectKey))
			if pk != "" && contracts.ValidateProjectSegment(pk) == nil {
				if _, exists := byProject[pk]; !exists {
					byProject[pk] = nil
				}
			}
		}
	}
	if adrs, aErr := deps.Repo.ListADRs(ctx, contracts.ADRFilter{}); aErr == nil {
		for _, a := range adrs {
			pk := strings.ToLower(strings.TrimSpace(a.ProjectID))
			if pk != "" && contracts.ValidateProjectSegment(pk) == nil {
				if _, exists := byProject[pk]; !exists {
					byProject[pk] = nil
				}
			}
		}
	}

	projectIDs := make([]string, 0, len(byProject))
	for pid := range byProject {
		projectIDs = append(projectIDs, pid)
	}
	sort.Strings(projectIDs)

	items := make([]views.ProjectDirectoryItem, 0, len(projectIDs))
	for _, pid := range projectIDs {
		projRepos := byProject[pid]
		sort.Slice(projRepos, func(i, j int) bool {
			return projRepos[i].RepoSlug < projRepos[j].RepoSlug
		})
		projURL, _ := contracts.URLProject(pid)
		tasksURL, _ := contracts.URLProjectTasks(pid)
		specsURL, _ := contracts.URLProjectSpecs(pid)
		archURL, _ := contracts.URLProjectArchitecture(pid)
		adrsURL, _ := contracts.URLProjectADRs(pid)
		items = append(items, views.ProjectDirectoryItem{
			ProjectID: pid,
			URLPath:   projURL,
			TasksURL:  tasksURL,
			SpecsURL:  specsURL,
			ArchURL:   archURL,
			ADRsURL:   adrsURL,
			Repos:     projRepos,
		})
	}

	shell := buildNavShellForRequest(ctx, deps.Repo, res, req)
	shell.BreadcrumbTitle = "Проекты"
	renderTempl(w, ctx, http.StatusOK, views.ProjectsPage(views.ProjectsPageData{
		Shell:    toViewNavShell(shell),
		Projects: items,
	}, uiAssets.viewPaths()))
}

func handleGetProjectOverviewHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	repos, exists, rErr := resolveProjectExists(ctx, deps.Repo, project)
	if rErr != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if !exists {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Проект не найден.")
		return
	}

	scopedReq := req.WithContext(withResolvedRouteScope(ctx, resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))

	repoItems := make([]views.ProjectDirectoryRepoItem, 0, len(repos))
	for _, rec := range repos {
		slug := strings.ToLower(strings.TrimSpace(rec.RepoSlug))
		if slug == "" {
			slug = contracts.DeriveRepoSlug(rec.RepoID)
		}
		repoURL, uErr := contracts.URLRepo(project, slug)
		if uErr != nil {
			continue
		}
		repoItems = append(repoItems, views.ProjectDirectoryRepoItem{
			RepoID:      rec.RepoID,
			RepoSlug:    slug,
			DisplayName: rec.DisplayName,
			Stack:       rec.Stack,
			Kind:        rec.Kind,
			URLPath:     repoURL,
		})
	}
	sort.Slice(repoItems, func(i, j int) bool {
		return repoItems[i].RepoSlug < repoItems[j].RepoSlug
	})

	tasksURL, _ := contracts.URLProjectTasks(project)
	archURL, _ := contracts.URLProjectArchitecture(project)
	specsURL, _ := contracts.URLProjectSpecs(project)
	adrsURL, _ := contracts.URLProjectADRs(project)
	proposalsURL, _ := contracts.URLProjectProposals(project)
	agentsURL, _ := contracts.URLProjectAgents(project)
	eventsURL, _ := contracts.URLProjectEvents(project)
	timelineURL, _ := contracts.URLProjectTimeline(project)

	sections := []views.ProjectSectionLink{
		{Label: "Задачи", URLPath: tasksURL},
		{Label: "Архитектура", URLPath: archURL},
		{Label: "Спецификации", URLPath: specsURL},
		{Label: "ADR", URLPath: adrsURL},
		{Label: "Предложения", URLPath: proposalsURL},
		{Label: "Агенты", URLPath: agentsURL},
		{Label: "События", URLPath: eventsURL},
		{Label: "Таймлайн", URLPath: timelineURL},
	}

	shell := buildNavShellForRequest(scopedReq.Context(), deps.Repo, res, scopedReq)
	shell.BreadcrumbTitle = project
	renderTempl(w, scopedReq.Context(), http.StatusOK, views.ProjectOverviewPage(views.ProjectOverviewPageData{
		Shell:     toViewNavShell(shell),
		ProjectID: project,
		Sections:  sections,
		Repos:     repoItems,
	}, uiAssets.viewPaths()))
}

func handleGetRepoOverviewHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	repoSlug := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "repo")))
	repoRec, rErr := resolveProjectRepo(ctx, deps.Repo, project, repoSlug)
	if rErr != nil {
		if errors.Is(rErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Репозиторий не найден.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	scopedReq := req.WithContext(withResolvedRouteScope(ctx, resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		RepoSlug:  repoSlug,
		RepoID:    repoRec.RepoID,
		ActiveVal: repoRec.RepoID,
	}))

	projURL, _ := contracts.URLProject(project)
	archURL, _ := contracts.URLRepoArchitecture(project, repoSlug)
	specsURL, _ := contracts.URLRepoSpecs(project, repoSlug)
	adrsURL, _ := contracts.URLRepoADRs(project, repoSlug)
	tasksURL, _ := contracts.URLRepoTasks(project, repoSlug)
	proposalsURL, _ := contracts.URLRepoProposals(project, repoSlug)
	agentsURL, _ := contracts.URLRepoAgents(project, repoSlug)
	eventsURL, _ := contracts.URLRepoEvents(project, repoSlug)

	sections := []views.ProjectSectionLink{
		{Label: "Архитектура", URLPath: archURL},
		{Label: "Спецификации", URLPath: specsURL},
		{Label: "ADR", URLPath: adrsURL},
		{Label: "Задачи", URLPath: tasksURL},
		{Label: "Предложения", URLPath: proposalsURL},
		{Label: "Агенты", URLPath: agentsURL},
		{Label: "События", URLPath: eventsURL},
	}

	shell := buildNavShellForRequest(scopedReq.Context(), deps.Repo, res, scopedReq)
	shell.BreadcrumbTitle = repoRec.RepoID
	renderTempl(w, scopedReq.Context(), http.StatusOK, views.RepoOverviewPage(views.RepoOverviewPageData{
		Shell:         toViewNavShell(shell),
		ProjectID:     project,
		ProjectURL:    projURL,
		RepoSlug:      repoSlug,
		RepoID:        repoRec.RepoID,
		DisplayName:   repoRec.DisplayName,
		Stack:         repoRec.Stack,
		Kind:          repoRec.Kind,
		DefaultBranch: repoRec.DefaultBranch,
		Sections:      sections,
	}, uiAssets.viewPaths()))
}

func resolveTaskInProject(ctx context.Context, repo store.Repository, project, keyOrID string) (task *contracts.Task, needsCanonicalRedirect bool, err error) {
	if _, vErr := contracts.ValidateURLLeafIdentifier(keyOrID); vErr != nil {
		return nil, false, store.ErrNotFound
	}
	if parsed, pErr := uuid.Parse(keyOrID); pErr == nil {
		t, tErr := repo.GetTask(ctx, parsed.String())
		if tErr != nil {
			return nil, false, tErr
		}
		if !strings.EqualFold(resolveTaskProjectKey(ctx, repo, t), project) {
			return nil, false, store.ErrNotFound
		}
		return t, strings.TrimSpace(t.TicketKey) != "", nil
	}
	t, tErr := repo.GetTaskByProjectTicket(ctx, project, keyOrID)
	if tErr != nil {
		return nil, false, tErr
	}
	return t, keyOrID != t.TicketKey, nil
}

func handleGetProjectTaskHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	keyOrID := strings.TrimSpace(chi.URLParam(req, "key_or_id"))
	task, redirectNeeded, tErr := resolveTaskInProject(req.Context(), deps.Repo, project, keyOrID)
	if tErr != nil {
		if errors.Is(tErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if redirectNeeded {
		if canon, cErr := contracts.URLProjectTask(project, taskCanonicalLeaf(task)); cErr == nil {
			writeCanonicalRedirect(w, req, canon)
			return
		}
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))
	renderTaskThreadHTML(w, scopedReq, deps, res, task.ID)
}

func handlePostProjectTaskReplyHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	keyOrID := strings.TrimSpace(chi.URLParam(req, "key_or_id"))
	task, _, tErr := resolveTaskInProject(req.Context(), deps.Repo, project, keyOrID)
	if tErr != nil {
		if errors.Is(tErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	redirectBase, _ := contracts.URLProjectTask(project, taskCanonicalLeaf(task))
	handlePostTaskThreadReplyForTaskID(w, req, deps, task.ID, redirectBase)
}

func handlePostProjectTaskSubscriptionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	keyOrID := strings.TrimSpace(chi.URLParam(req, "key_or_id"))
	task, _, tErr := resolveTaskInProject(req.Context(), deps.Repo, project, keyOrID)
	if tErr != nil {
		if errors.Is(tErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	redirectBase, _ := contracts.URLProjectTask(project, taskCanonicalLeaf(task))
	handleTaskSubscriptionToggleForTaskID(w, req, deps, task.ID, redirectBase)
}

func handleGetProjectReviewHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	keyOrID := strings.TrimSpace(chi.URLParam(req, "key_or_id"))
	task, redirectNeeded, tErr := resolveTaskInProject(req.Context(), deps.Repo, project, keyOrID)
	if tErr != nil {
		if errors.Is(tErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Страница согласования не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if redirectNeeded {
		if canon, cErr := contracts.URLProjectReview(project, taskCanonicalLeaf(task)); cErr == nil {
			writeCanonicalRedirect(w, req, canon)
			return
		}
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))
	renderReviewPageHTML(w, scopedReq, deps, res, task)
}

func handleGetProjectADRDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	id, pErr := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if pErr != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
		return
	}
	rec, aErr := deps.Repo.GetADR(req.Context(), id.String())
	if aErr != nil {
		if errors.Is(aErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	recProject := strings.ToLower(strings.TrimSpace(rec.ProjectID))
	if rec.Scope == contracts.ADRScopeService && rec.RepoName != "" {
		if rp, _ := resolveRepoProjectAndSlugForRecord(req.Context(), deps.Repo, rec.RepoName, recProject); rp != "" {
			recProject = rp
		}
	}
	if recProject != project {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
		return
	}
	if rec.Scope == contracts.ADRScopeService {
		if canon, cErr := resolveADRCanonicalURL(req.Context(), deps.Repo, rec); cErr == nil && canon != "" {
			writeCanonicalRedirect(w, req, canon)
			return
		}
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))
	renderADRDetailHTML(w, scopedReq, deps, res, rec)
}

func handleGetRepoADRDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	repoSlug := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "repo")))
	repoRec, rErr := resolveProjectRepo(req.Context(), deps.Repo, project, repoSlug)
	if rErr != nil {
		if errors.Is(rErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	id, pErr := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if pErr != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
		return
	}
	rec, aErr := deps.Repo.GetADR(req.Context(), id.String())
	if aErr != nil {
		if errors.Is(aErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if rec.Scope == contracts.ADRScopePlatform && strings.EqualFold(strings.TrimSpace(rec.ProjectID), project) {
		if canon, cErr := contracts.URLProjectADR(project, rec.ID); cErr == nil {
			writeCanonicalRedirect(w, req, canon)
			return
		}
	}
	if rec.Scope != contracts.ADRScopeService || !strings.EqualFold(strings.TrimSpace(rec.RepoName), repoRec.RepoID) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
		return
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		RepoSlug:  repoSlug,
		RepoID:    repoRec.RepoID,
		ActiveVal: repoRec.RepoID,
	}))
	renderADRDetailHTML(w, scopedReq, deps, res, rec)
}

func handleGetProjectProposalDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	if proposalID == "" {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}
	pr, pErr := deps.Repo.GetProposal(req.Context(), proposalID)
	if pErr != nil {
		if errors.Is(pErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено или было удалено.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if pr == nil || !strings.EqualFold(resolveProposalProjectKey(req.Context(), deps.Repo, pr), project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))
	renderProposalDetailHTML(w, scopedReq, deps, res, pr)
}

func handleGetProjectActionPageHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	parsed, pErr := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if pErr != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
		return
	}
	page, aErr := deps.Repo.GetActionPage(req.Context(), parsed.String())
	if aErr != nil {
		if errors.Is(aErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	// ACL check BEFORE project check / rendering so unauthorized actors always get unified 404.
	if !canAccessTaskMail(req.Context(), deps.Repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
		return
	}
	if !strings.EqualFold(resolveActionPageProjectKey(req.Context(), deps.Repo, page), project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Страница действия не найдена или недоступна.")
		return
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		ActiveVal: "project:" + project,
	}))
	renderActionPageHTML(w, scopedReq, deps, res, page)
}

func handleGetRepoSpecDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	repoSlug := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "repo")))
	slug, ok := parseSpecSlugParam(req)
	if !ok {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
		return
	}
	repoRec, rErr := resolveProjectRepo(req.Context(), deps.Repo, project, repoSlug)
	if rErr != nil {
		if errors.Is(rErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	spec, sErr := deps.Repo.GetSpecByRepoSlug(req.Context(), repoRec.RepoID, slug)
	if sErr != nil {
		if errors.Is(sErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		RepoSlug:  repoSlug,
		RepoID:    repoRec.RepoID,
		ActiveVal: repoRec.RepoID,
	}))
	renderSpecDetailHTML(w, scopedReq, deps, res, spec, nil, project, repoSlug)
}

func handleGetRepoSpecRevisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	project := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "project")))
	repoSlug := strings.ToLower(strings.TrimSpace(chi.URLParam(req, "repo")))
	slug, ok := parseSpecSlugParam(req)
	if !ok {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
		return
	}
	revNum, ok := parseSpecRevisionParam(req)
	if !ok {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
		return
	}
	repoRec, rErr := resolveProjectRepo(req.Context(), deps.Repo, project, repoSlug)
	if rErr != nil {
		if errors.Is(rErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	spec, sErr := deps.Repo.GetSpecByRepoSlug(req.Context(), repoRec.RepoID, slug)
	if sErr != nil {
		if errors.Is(sErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	_, accessible, aErr := isSpecAccessible(req.Context(), deps.Repo, spec)
	if aErr != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if !accessible {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
		return
	}
	revRec, revErr := deps.Repo.GetSpecRevision(req.Context(), spec.ID, revNum)
	if revErr != nil {
		if errors.Is(revErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	scopedReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		RepoSlug:  repoSlug,
		RepoID:    repoRec.RepoID,
		ActiveVal: repoRec.RepoID,
	}))
	renderSpecDetailHTML(w, scopedReq, deps, res, spec, revRec, project, repoSlug)
}
