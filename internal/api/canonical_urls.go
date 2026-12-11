package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// reservedRootSegments перечисляет корневые сегменты глобальных разделов, системных путей
// и удаленных коротких префиксов, которые запрещено перехватывать проектными маршрутами /{project}/...
var reservedRootSegments = map[string]bool{
	// Глобальные разделы Web UI
	"inbox":        true,
	"tasks":        true,
	"proposals":    true,
	"specs":        true,
	"agents":       true,
	"architecture": true,
	"adrs":         true,
	"events":       true,
	"timeline":     true,
	"team":         true,
	"pages":        true,
	"reviews":      true,
	"review":       true,
	"handoffs":     true,
	"ui":           true,
	"login":        true,
	"logout":       true,

	// Системные пути, API, статика и дистрибуция
	"api":         true,
	"mcp":         true,
	"health":      true,
	"schemas":     true,
	"openapi":     true,
	"docs":        true,
	"assets":      true,
	"static":      true,
	"downloads":   true,
	"install.sh":  true,
	"favicon.ico": true,
	"robots.txt":  true,
	"metrics":     true,

	// Удаленные короткие префиксы (должны оставаться 404)
	"t": true,
	"s": true,
	"p": true,
	"r": true,
}

func isReservedRootSegment(seg string) bool {
	return reservedRootSegments[strings.ToLower(strings.TrimSpace(seg))]
}

func isValidCanonicalSegment(seg string) bool {
	if seg == "" || len(seg) > 128 {
		return false
	}
	if strings.Contains(seg, "/") || strings.Contains(seg, "\\") || strings.Contains(seg, "..") {
		return false
	}
	for _, r := range seg {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func unescapeCanonicalParam(req *http.Request, name string) (string, bool) {
	raw := chi.URLParam(req, name)
	if req != nil && req.URL != nil && req.URL.RawPath != "" {
		unescaped, err := url.PathUnescape(raw)
		if err != nil {
			return "", false
		}
		raw = unescaped
	}
	val := strings.TrimSpace(raw)
	if !isValidCanonicalSegment(val) {
		return "", false
	}
	return val, true
}

func repoShortName(repoID string) string {
	s := strings.ToLower(strings.TrimSpace(repoID))
	if s == "" {
		return ""
	}
	if _, short, ok := strings.Cut(s, "/"); ok && short != "" {
		return short
	}
	return s
}

// resolveRepoCanonicalSegments вычисляет канонические сегменты (project, repo) для repoName
// без дублирования владельца Git и с проверкой зарезервированных корневых имен.
func resolveRepoCanonicalSegments(repoName string, repos []store.RepositoryRecord) (string, string, bool) {
	raw := strings.TrimSpace(repoName)
	if raw == "" {
		return "", "", false
	}
	var project, repo string
	for _, rec := range repos {
		if strings.EqualFold(strings.TrimSpace(rec.RepoID), raw) {
			project = extractRepoProjectID(rec)
			repo = repoShortName(rec.RepoID)
			if project == "" {
				project = "default"
			}
			break
		}
	}
	if repo == "" {
		lower := strings.ToLower(raw)
		if org, name, hasSlash := strings.Cut(lower, "/"); hasSlash && org != "" && name != "" {
			project = org
			repo = name
		} else {
			project = "default"
			repo = lower
		}
	}
	project = strings.ToLower(strings.TrimSpace(project))
	repo = strings.ToLower(strings.TrimSpace(repo))
	if !isValidCanonicalSegment(project) || !isValidCanonicalSegment(repo) || isReservedRootSegment(project) {
		return "", "", false
	}
	return project, repo, true
}

// CheckCanonicalRouteCollisions проверяет, не конфликтует ли проектное имя ни одного
// зарегистрированного репозитория с зарезервированными корневыми путями CTX Hub.
func CheckCanonicalRouteCollisions(repos []store.RepositoryRecord) []string {
	seen := make(map[string]struct{})
	var collisions []string
	for _, rec := range repos {
		project := strings.ToLower(strings.TrimSpace(extractRepoProjectID(rec)))
		if project == "" {
			if org, _, hasSlash := strings.Cut(strings.ToLower(strings.TrimSpace(rec.RepoID)), "/"); hasSlash {
				project = org
			}
		}
		if project != "" && isReservedRootSegment(project) {
			msg := fmt.Sprintf("repo %q project %q collides with reserved root path /%s", rec.RepoID, project, project)
			if _, dup := seen[msg]; !dup {
				seen[msg] = struct{}{}
				collisions = append(collisions, msg)
			}
		}
	}
	sort.Strings(collisions)
	return collisions
}

// CanonicalSpecURL возвращает канонический адрес спецификации:
// /<project>/<repo>/specs/<slug> для репозиторной спецификации или /specs/<slug> для глобального каталога.
func CanonicalSpecURL(project, repo, slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return "/specs"
	}
	project = strings.ToLower(strings.TrimSpace(project))
	repo = strings.ToLower(strings.TrimSpace(repo))
	if project != "" && repo != "" && isValidCanonicalSegment(project) && isValidCanonicalSegment(repo) && !isReservedRootSegment(project) {
		return "/" + url.PathEscape(project) + "/" + url.PathEscape(repo) + "/specs/" + url.PathEscape(slug)
	}
	return "/specs/" + url.PathEscape(slug)
}

// CanonicalSpecURLForRepo строит канонический URL спецификации с учетом реестра репозиториев.
func CanonicalSpecURLForRepo(repoName, slug string, repos []store.RepositoryRecord) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return "/specs"
	}
	rn := strings.TrimSpace(repoName)
	if rn == "" {
		return "/specs/" + url.PathEscape(slug)
	}
	if project, repo, ok := resolveRepoCanonicalSegments(rn, repos); ok {
		return CanonicalSpecURL(project, repo, slug)
	}
	return "/specs/" + url.PathEscape(slug) + "?repo=" + url.QueryEscape(rn)
}

// CanonicalSpecRevisionURL строит канонический URL закрепленной ревизии спецификации.
func CanonicalSpecRevisionURL(project, repo, slug string, rev int64) string {
	base := CanonicalSpecURL(project, repo, slug)
	if rev < 1 {
		return base
	}
	return base + "/revisions/" + strconv.FormatInt(rev, 10)
}

// CanonicalProjectArchitectureURL строит проектный канонический URL архитектуры /<project>/architecture.
func CanonicalProjectArchitectureURL(project string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	if !isValidCanonicalSegment(p) || isReservedRootSegment(p) {
		return "/architecture"
	}
	return "/" + url.PathEscape(p) + "/architecture"
}

// CanonicalRepoArchitectureURL строит репозиторный канонический URL архитектуры /<project>/<repo>/architecture.
func CanonicalRepoArchitectureURL(project, repo string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	r := strings.ToLower(strings.TrimSpace(repo))
	if !isValidCanonicalSegment(p) || !isValidCanonicalSegment(r) || isReservedRootSegment(p) {
		return "/architecture"
	}
	return "/" + url.PathEscape(p) + "/" + url.PathEscape(r) + "/architecture"
}

// CanonicalRepoArchitectureURLForRepo строит канонический URL архитектуры для указанного repo_id.
func CanonicalRepoArchitectureURLForRepo(repoName string, repos []store.RepositoryRecord) string {
	rn := strings.TrimSpace(repoName)
	if rn == "" {
		return "/architecture"
	}
	if project, repo, ok := resolveRepoCanonicalSegments(rn, repos); ok {
		return CanonicalRepoArchitectureURL(project, repo)
	}
	return "/architecture?repo=" + url.QueryEscape(rn)
}

// CanonicalProjectTaskURL строит проектный канонический URL задачи /<project>/tasks/<key>.
func CanonicalProjectTaskURL(project, key string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	k := strings.TrimSpace(key)
	if !isValidCanonicalSegment(p) || !isValidCanonicalSegment(k) || isReservedRootSegment(p) {
		return "/tasks/" + url.PathEscape(k)
	}
	return "/" + url.PathEscape(p) + "/tasks/" + url.PathEscape(k)
}

func resolveCanonicalRepoID(ctx context.Context, storeRepo store.Repository, project, repo string) (string, *store.RepositoryRecord, bool) {
	if storeRepo == nil {
		return "", nil, false
	}
	wantProject := strings.ToLower(strings.TrimSpace(project))
	wantRepo := strings.ToLower(strings.TrimSpace(repo))
	if !isValidCanonicalSegment(wantProject) || !isValidCanonicalSegment(wantRepo) || isReservedRootSegment(wantProject) {
		return "", nil, false
	}
	repos, err := storeRepo.ListRepositories(ctx)
	if err == nil {
		for i := range repos {
			p, r, ok := resolveRepoCanonicalSegments(repos[i].RepoID, repos)
			if ok && p == wantProject && r == wantRepo {
				rec := repos[i]
				return rec.RepoID, &rec, true
			}
		}
	}
	if specs, sErr := storeRepo.ListAllSpecs(ctx); sErr == nil {
		for _, sp := range specs {
			if strings.TrimSpace(sp.RepoName) == "" {
				continue
			}
			p, r, ok := resolveRepoCanonicalSegments(sp.RepoName, repos)
			if ok && p == wantProject && r == wantRepo {
				return sp.RepoName, nil, true
			}
		}
	}
	return "", nil, false
}

func resolveCanonicalTaskURL(ctx context.Context, storeRepo store.Repository, task *contracts.Task) (string, bool) {
	if task == nil || storeRepo == nil {
		return "", false
	}
	links, err := storeRepo.ListTaskRepositories(ctx, task.ID)
	if err != nil || len(links) == 0 {
		return "", false
	}
	repos, _ := storeRepo.ListRepositories(ctx)
	var singleProject string
	for _, link := range links {
		p, _, ok := resolveRepoCanonicalSegments(link.RepoID, repos)
		if !ok {
			return "", false
		}
		if singleProject == "" {
			singleProject = p
		} else if singleProject != p {
			return "", false
		}
	}
	if singleProject == "" {
		return "", false
	}
	key := strings.TrimSpace(task.TicketKey)
	if key == "" {
		key = task.ID
	}
	return CanonicalProjectTaskURL(singleProject, key), true
}

func taskBelongsToProject(ctx context.Context, storeRepo store.Repository, repos []store.RepositoryRecord, taskID, wantProject string) bool {
	links, err := storeRepo.ListTaskRepositories(ctx, taskID)
	if err != nil || len(links) == 0 {
		return false
	}
	wantProject = strings.ToLower(strings.TrimSpace(wantProject))
	for _, link := range links {
		if p, _, ok := resolveRepoCanonicalSegments(link.RepoID, repos); ok && p == wantProject {
			return true
		}
	}
	return false
}

// registerCanonicalURLRoutes регистрирует канонические проектные и репозиторные маршруты
// и обертку legacy-редиректа /tasks/{task_id}. Должна вызываться в NewRouter после всех глобальных маршрутов.
func registerCanonicalURLRoutes(r chi.Router, deps Dependencies) {
	// Обертка над legacy /tasks/{task_id}: редиректит на /<project>/tasks/<key> при однозначном проекте,
	// сохраняя 200 OK для задач без привязанных репозиториев.
	r.Get("/tasks/{task_id}", func(w http.ResponseWriter, req *http.Request) {
		handleLegacyTaskRedirectOrRender(w, req, deps)
	})

	// Проектные канонические маршруты
	r.Get("/{project}/tasks/{key}", func(w http.ResponseWriter, req *http.Request) {
		handleGetCanonicalProjectTaskHTML(w, req, deps)
	})
	r.Get("/{project}/architecture", func(w http.ResponseWriter, req *http.Request) {
		handleGetCanonicalProjectArchitectureHTML(w, req, deps)
	})

	// Репозиторные канонические маршруты
	r.Get("/{project}/{repo}/architecture", func(w http.ResponseWriter, req *http.Request) {
		handleGetCanonicalRepoArchitectureHTML(w, req, deps)
	})
	r.Get("/{project}/{repo}/specs/{slug}", func(w http.ResponseWriter, req *http.Request) {
		handleGetCanonicalSpecRouteHTML(w, req, deps, false)
	})
	r.Get("/{project}/{repo}/specs/{slug}/revisions/{rev}", func(w http.ResponseWriter, req *http.Request) {
		handleGetCanonicalSpecRouteHTML(w, req, deps, true)
	})
}

func handleLegacyTaskRedirectOrRender(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	parsed, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "task_id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
		return
	}
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	task, err := deps.Repo.GetTask(req.Context(), parsed.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if canonicalPath, ok := resolveCanonicalTaskURL(req.Context(), deps.Repo, task); ok {
		target := canonicalPath
		if req.URL != nil && req.URL.RawQuery != "" {
			target += "?" + req.URL.RawQuery
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, req, target, http.StatusFound)
		return
	}
	handleGetTaskThreadHTML(w, req, deps)
}

func handleGetCanonicalProjectTaskHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	project, ok := unescapeCanonicalParam(req, "project")
	if !ok || isReservedRootSegment(project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	key, ok := unescapeCanonicalParam(req, "key")
	if !ok {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор задачи.")
		return
	}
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

	var matchedTaskID string
	if parsed, uErr := uuid.Parse(key); uErr == nil {
		task, gErr := deps.Repo.GetTask(ctx, parsed.String())
		if gErr == nil && task != nil && taskBelongsToProject(ctx, deps.Repo, repos, task.ID, project) {
			matchedTaskID = task.ID
		} else if gErr != nil && !errors.Is(gErr, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
	} else {
		tasks, lErr := deps.Repo.ListTasks(ctx, store.TaskFilter{Query: key, Limit: 200})
		if lErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		var matches []string
		for _, t := range tasks {
			if strings.EqualFold(strings.TrimSpace(t.TicketKey), key) && taskBelongsToProject(ctx, deps.Repo, repos, t.ID, project) {
				matches = append(matches, t.ID)
			}
		}
		if len(matches) == 1 {
			matchedTaskID = matches[0]
		}
	}

	if matchedTaskID == "" {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
		return
	}

	viewFilter := normalizeThreadViewFilter(req.URL.Query().Get("view"))
	view, status, err := buildTaskThreadView(ctx, deps, matchedTaskID, res, viewFilter, "")
	if err != nil {
		if status == http.StatusNotFound {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Задача не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	renderTempl(w, ctx, http.StatusOK, views.ThreadPage(buildTaskThreadTemplData(view), uiAssets.viewPaths()))
}

func handleGetCanonicalProjectArchitectureHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	project, ok := unescapeCanonicalParam(req, "project")
	if !ok || isReservedRootSegment(project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	repos, err := deps.Repo.ListRepositories(req.Context())
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	wantProject := strings.ToLower(project)
	hasProject := slices.ContainsFunc(repos, func(rec store.RepositoryRecord) bool {
		p, _, valid := resolveRepoCanonicalSegments(rec.RepoID, repos)
		return valid && p == wantProject
	})
	if !hasProject {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Проект не найден или недоступен.")
		return
	}
	renderArchitecturePage(w, req, deps, res, "project:"+wantProject, CanonicalProjectArchitectureURL(wantProject))
}

func handleGetCanonicalRepoArchitectureHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	project, ok := unescapeCanonicalParam(req, "project")
	if !ok || isReservedRootSegment(project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	repoSeg, ok := unescapeCanonicalParam(req, "repo")
	if !ok {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	repoID, rec, found := resolveCanonicalRepoID(req.Context(), deps.Repo, project, repoSeg)
	if !found || rec == nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Репозиторий не найден или недоступен.")
		return
	}
	renderArchitecturePage(w, req, deps, res, repoID, CanonicalRepoArchitectureURL(project, repoSeg))
}

func handleGetCanonicalSpecRouteHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, withRevision bool) {
	project, ok := unescapeCanonicalParam(req, "project")
	if !ok || isReservedRootSegment(project) {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	repoSeg, ok := unescapeCanonicalParam(req, "repo")
	if !ok {
		renderErrorPage(w, req, deps, http.StatusNotFound, "")
		return
	}
	slug, ok := unescapeCanonicalParam(req, "slug")
	if !ok {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор спецификации.")
		return
	}
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	var requestedRev int64
	if withRevision {
		rawRev := strings.TrimSpace(chi.URLParam(req, "rev"))
		rev, parseErr := strconv.ParseInt(rawRev, 10, 64)
		if parseErr != nil || rev < 1 {
			renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный номер ревизии спецификации.")
			return
		}
		requestedRev = rev
	}
	repoID, _, found := resolveCanonicalRepoID(req.Context(), deps.Repo, project, repoSeg)
	if !found {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
		return
	}
	handleGetCanonicalSpecHTML(w, req, deps, res, project, repoSeg, repoID, slug, requestedRev)
}
