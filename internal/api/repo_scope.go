package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	RepoCookieName    = "ctx_repo"
	repoCookieMaxAge  = 30 * 24 * 3600
	defaultRepoReturn = "/inbox"
)

func normalizeRepoFilter(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || v == "all" {
		return ""
	}
	return v
}

// resolveActiveRepo resolves the active repository scope for a Web UI request.
// Priority: explicit ?repo= query param > ctx_repo cookie > "" (all repositories).
func resolveActiveRepo(req *http.Request) string {
	if req == nil {
		return ""
	}
	if req.URL != nil {
		q := req.URL.Query()
		if q.Has("repo") {
			return normalizeRepoFilter(q.Get("repo"))
		}
	}
	if c, err := req.Cookie(RepoCookieName); err == nil && c != nil {
		return normalizeRepoFilter(c.Value)
	}
	return ""
}

func currentRequestPath(req *http.Request) string {
	if req == nil || req.URL == nil {
		return defaultRepoReturn
	}
	p := req.URL.Path
	if p == "" {
		p = defaultRepoReturn
	}
	if req.URL.RawQuery != "" {
		return p + "?" + req.URL.RawQuery
	}
	return p
}

// sanitizeRepoReturnTo validates return_to as a local relative path and strips any stale ?repo= parameter.
func sanitizeRepoReturnTo(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return defaultRepoReturn
	}
	if strings.ContainsAny(s, "\r\n\\") {
		return defaultRepoReturn
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return defaultRepoReturn
	}
	q := u.Query()
	if q.Has("repo") {
		q.Del("repo")
		u.RawQuery = q.Encode()
	}
	out := u.RequestURI()
	if out == "" || !strings.HasPrefix(out, "/") || strings.HasPrefix(out, "//") {
		return defaultRepoReturn
	}
	return out
}

func handlePostUIRepo(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	authRes, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || authRes == nil || authRes.Actor == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if authRes.AuthMode == "cookie" {
		csrf := strings.TrimSpace(req.FormValue("csrf_token"))
		if csrf == "" {
			csrf = strings.TrimSpace(req.Header.Get("X-CSRF-Token"))
		}
		if authRes.Session == nil || !constantTimeEqual(csrf, authRes.Session.CSRFToken) {
			http.Error(w, "invalid csrf token", http.StatusForbidden)
			return
		}
	}

	repoVal := normalizeRepoFilter(req.FormValue("repo"))
	secure := deps.SecureCookies || req.TLS != nil || strings.EqualFold(strings.TrimSpace(req.Header.Get("X-Forwarded-Proto")), "https")
	cookie := &http.Cookie{
		Name:     RepoCookieName,
		Value:    repoVal,
		Path:     "/",
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	}
	if repoVal == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(0, 0).UTC()
	} else {
		cookie.MaxAge = repoCookieMaxAge
		cookie.Expires = time.Now().UTC().Add(time.Duration(repoCookieMaxAge) * time.Second)
	}
	http.SetCookie(w, cookie)

	target := sanitizeRepoReturnTo(req.FormValue("return_to"))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, target, http.StatusSeeOther)
}

// repoScopeResolver caches task-to-repository links for the duration of a single HTTP request.
type repoScopeResolver struct {
	ctx        context.Context
	repo       store.Repository
	taskRepos  map[string][]string
	knownRepos []store.RepositoryRecord
}

func newRepoScopeResolver(ctx context.Context, repo store.Repository) *repoScopeResolver {
	var known []store.RepositoryRecord
	if repo != nil {
		known, _ = repo.ListRepositories(ctx)
	}
	return &repoScopeResolver{
		ctx:        ctx,
		repo:       repo,
		taskRepos:  make(map[string][]string),
		knownRepos: known,
	}
}

func (r *repoScopeResolver) TaskRepos(taskID string) []string {
	id := strings.TrimSpace(taskID)
	if id == "" || r == nil || r.repo == nil {
		return nil
	}
	if cached, ok := r.taskRepos[id]; ok {
		return cached
	}
	links, err := r.repo.ListTaskRepositories(r.ctx, id)
	if err != nil || len(links) == 0 {
		r.taskRepos[id] = nil
		return nil
	}
	seen := make(map[string]struct{}, len(links))
	out := make([]string, 0, len(links))
	for _, l := range links {
		rid := normalizeRepoFilter(l.RepoID)
		if rid == "" {
			continue
		}
		if _, dup := seen[rid]; dup {
			continue
		}
		seen[rid] = struct{}{}
		out = append(out, rid)
	}
	sort.Strings(out)
	r.taskRepos[id] = out
	return out
}

func (r *repoScopeResolver) PrimaryTaskRepo(taskID string) string {
	repos := r.TaskRepos(taskID)
	if len(repos) == 0 {
		return ""
	}
	return repos[0]
}

func (r *repoScopeResolver) MatchesTask(taskID, activeRepo string) bool {
	if activeRepo == "" {
		return true
	}
	return slices.Contains(r.TaskRepos(taskID), activeRepo)
}

// extractRepoFromPath extracts <repo_id> from strings containing "repos/<repo_id>/".
func extractRepoFromPath(candidates ...string) string {
	for _, raw := range candidates {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		lower := strings.ToLower(s)
		if _, rest, ok := strings.Cut(lower, "repos/"); ok {
			if before, _, hasSlash := strings.Cut(rest, "/"); hasSlash && before != "" {
				return normalizeRepoFilter(before)
			}
			if rest != "" {
				return normalizeRepoFilter(rest)
			}
		}
	}
	return ""
}

func (r *repoScopeResolver) ProposalRepo(p store.ProposalRecord) string {
	if rid := r.PrimaryTaskRepo(p.TaskUUID); rid != "" {
		return rid
	}
	if rid := extractRepoFromPath(p.SpecID, p.Title); rid != "" {
		return rid
	}
	lowerTitle := strings.ToLower(p.Title)
	for _, repo := range r.knownRepos {
		if repo.RepoID == "" {
			continue
		}
		if strings.Contains(lowerTitle, strings.ToLower(repo.RepoID)) {
			return normalizeRepoFilter(repo.RepoID)
		}
		if _, short, ok := strings.Cut(repo.RepoID, "/"); ok && len(short) >= 4 && strings.Contains(lowerTitle, strings.ToLower(short)) {
			return normalizeRepoFilter(repo.RepoID)
		}
	}
	return ""
}

func (r *repoScopeResolver) MatchesProposal(p store.ProposalRecord, activeRepo string) bool {
	if activeRepo == "" {
		return true
	}
	if p.TaskUUID != "" && len(r.TaskRepos(p.TaskUUID)) > 0 {
		return r.MatchesTask(p.TaskUUID, activeRepo)
	}
	return r.ProposalRepo(p) == activeRepo
}

func (r *repoScopeResolver) LeaseRepo(l store.AgentLease) string {
	if rid := r.PrimaryTaskRepo(l.TaskID); rid != "" {
		return rid
	}
	return extractRepoFromPath(l.WorktreeKey, l.Branch)
}

func (r *repoScopeResolver) MatchesLease(l store.AgentLease, activeRepo string) bool {
	if activeRepo == "" {
		return true
	}
	if r.MatchesTask(l.TaskID, activeRepo) && len(r.TaskRepos(l.TaskID)) > 0 {
		return true
	}
	if rid := extractRepoFromPath(l.WorktreeKey, l.Branch); rid == activeRepo {
		return true
	}
	return false
}

func (r *repoScopeResolver) InboxItemRepo(it InboxItem) string {
	if rid := r.PrimaryTaskRepo(it.TaskID); rid != "" {
		return rid
	}
	return extractRepoFromPath(it.URLPath, it.Title, it.Subtitle)
}

func (r *repoScopeResolver) MatchesInboxItem(it InboxItem, activeRepo string) bool {
	if activeRepo == "" {
		return true
	}
	if it.TaskID != "" && len(r.TaskRepos(it.TaskID)) > 0 {
		return r.MatchesTask(it.TaskID, activeRepo)
	}
	return extractRepoFromPath(it.URLPath, it.Title, it.Subtitle) == activeRepo
}

func (r *repoScopeResolver) StreamEventRepo(ev contracts.Event) string {
	if rid := r.PrimaryTaskRepo(ev.EntityID); rid != "" {
		return rid
	}
	return extractRepoFromPath(ev.EntityID, ev.SpecID, ev.Summary)
}

func (r *repoScopeResolver) MatchesStreamEvent(ev contracts.Event, activeRepo string) bool {
	if activeRepo == "" {
		return true
	}
	if len(r.TaskRepos(ev.EntityID)) > 0 {
		return r.MatchesTask(ev.EntityID, activeRepo)
	}
	return r.StreamEventRepo(ev) == activeRepo
}
