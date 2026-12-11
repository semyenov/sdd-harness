package api

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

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
	low := strings.ToLower(strings.TrimSpace(seg))
	return contracts.IsReservedProjectSegment(low) || reservedRootSegments[low]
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

// CanonicalSpecURL возвращает канонический адрес спецификации через internal/contracts:
// /<project>/<repo>/specs/<slug> для репозиторной спецификации или /specs/<slug> для глобального каталога.
func CanonicalSpecURL(project, repo, slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return "/specs"
	}
	project = strings.ToLower(strings.TrimSpace(project))
	repo = strings.ToLower(strings.TrimSpace(repo))
	if project != "" && repo != "" {
		if u, err := contracts.URLRepoSpec(project, repo, slug); err == nil {
			return u
		}
	}
	if u, err := contracts.URLGlobalSpec(slug); err == nil {
		return u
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

// CanonicalSpecRevisionURL строит канонический URL закрепленной ревизии спецификации через internal/contracts.
func CanonicalSpecRevisionURL(project, repo, slug string, rev int64) string {
	if rev < 1 {
		return CanonicalSpecURL(project, repo, slug)
	}
	project = strings.ToLower(strings.TrimSpace(project))
	repo = strings.ToLower(strings.TrimSpace(repo))
	slug = strings.TrimSpace(slug)
	if project != "" && repo != "" {
		if u, err := contracts.URLRepoSpecRevision(project, repo, slug, rev); err == nil {
			return u
		}
	}
	if u, err := contracts.URLGlobalSpecRevision(slug, rev); err == nil {
		return u
	}
	return CanonicalSpecURL(project, repo, slug) + "/revisions/" + strconv.FormatInt(rev, 10)
}

// CanonicalProjectArchitectureURL строит проектный канонический URL архитектуры /<project>/architecture.
func CanonicalProjectArchitectureURL(project string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	if u, err := contracts.URLProjectArchitecture(p); err == nil {
		return u
	}
	return "/architecture"
}

// CanonicalRepoArchitectureURL строит репозиторный канонический URL архитектуры /<project>/<repo>/architecture.
func CanonicalRepoArchitectureURL(project, repo string) string {
	p := strings.ToLower(strings.TrimSpace(project))
	r := strings.ToLower(strings.TrimSpace(repo))
	if u, err := contracts.URLRepoArchitecture(p, r); err == nil {
		return u
	}
	return "/architecture"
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
	if u, err := contracts.URLProjectTask(p, k); err == nil {
		return u
	}
	return safeFlatEntityPath("/tasks/", k, "/tasks")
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
