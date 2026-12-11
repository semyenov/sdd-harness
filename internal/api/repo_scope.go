package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	RepoCookieName    = "ctx_repo"
	repoCookieMaxAge  = 30 * 24 * 3600
	defaultRepoReturn = "/inbox"
)

type activeRepoCtxKey struct{}
type routeScopeCtxKey struct{}

type routeScopeMode int

const (
	routeScopeLegacy routeScopeMode = iota
	routeScopeExplicit
	routeScopeDirectEntity
)

// resolvedRouteScope carries URL-derived scope for hierarchical and direct-link SSR routes,
// isolating them completely from the ctx_repo cookie (SDD-97 / SDD-101 Wave 2).
type resolvedRouteScope struct {
	Mode      routeScopeMode
	ProjectID string
	RepoSlug  string
	RepoID    string
	ActiveVal string
}

func withResolvedRouteScope(ctx context.Context, scope resolvedRouteScope) context.Context {
	return context.WithValue(ctx, routeScopeCtxKey{}, scope)
}

func resolvedRouteScopeFromCtx(ctx context.Context) (resolvedRouteScope, bool) {
	if ctx == nil {
		return resolvedRouteScope{}, false
	}
	v, ok := ctx.Value(routeScopeCtxKey{}).(resolvedRouteScope)
	return v, ok
}

// ActiveScope represents a normalized operational scope:
//   - Kind == "" (all repositories/projects)
//   - Kind == "repo" (e.g. "org/repo" or "repo")
//   - Kind == "project" (e.g. "project:alpha" -> Value == "alpha")
type ActiveScope struct {
	Raw   string
	Kind  string
	Value string
}

func parseActiveScope(raw string) ActiveScope {
	norm := normalizeRepoFilter(raw)
	if norm == "" {
		return ActiveScope{}
	}
	if ns, ok := strings.CutPrefix(norm, "project:"); ok {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			return ActiveScope{}
		}
		return ActiveScope{
			Raw:   "project:" + ns,
			Kind:  "project",
			Value: ns,
		}
	}
	return ActiveScope{
		Raw:   norm,
		Kind:  "repo",
		Value: norm,
	}
}

func withActiveRepo(ctx context.Context, activeRepo string) context.Context {
	return context.WithValue(ctx, activeRepoCtxKey{}, normalizeRepoFilter(activeRepo))
}

func activeRepoFromCtx(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(activeRepoCtxKey{}).(string)
	return normalizeRepoFilter(v)
}

func resolveActiveRepoFromHuma(hCtx huma.Context) string {
	if hCtx == nil {
		return ""
	}
	u := hCtx.URL()
	q := u.Query()
	if q.Has("repo") {
		return normalizeRepoFilter(q.Get("repo"))
	}
	if rawCookie := hCtx.Header("Cookie"); rawCookie != "" {
		req := &http.Request{Header: http.Header{"Cookie": []string{rawCookie}}}
		if c, err := req.Cookie(RepoCookieName); err == nil && c != nil {
			return normalizeRepoFilter(c.Value)
		}
	}
	return ""
}

func normalizeRepoFilter(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || v == "all" {
		return ""
	}
	return v
}

// resolveActiveRepo resolves the active repository scope for a Web UI request.
// Explicit URL-derived hierarchical scopes and direct entity links never consult ctx_repo.
// Legacy flat list pages resolve: explicit ?repo= query param > ctx_repo cookie > "" (all repositories).
func resolveActiveRepo(req *http.Request) string {
	if req == nil {
		return ""
	}
	if scope, ok := resolvedRouteScopeFromCtx(req.Context()); ok {
		switch scope.Mode {
		case routeScopeExplicit:
			return normalizeRepoFilter(scope.ActiveVal)
		case routeScopeDirectEntity:
			return ""
		}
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
	switch {
	case strings.HasPrefix(u.Path, "/proposals/"):
		u.Path = "/proposals"
		u.RawQuery = ""
	case strings.HasPrefix(u.Path, "/tasks/"):
		u.Path = "/tasks"
		u.RawQuery = ""
	case strings.HasPrefix(u.Path, "/specs/"):
		u.Path = "/specs"
		u.RawQuery = ""
	case strings.HasPrefix(u.Path, "/adrs/"):
		u.Path = "/adrs"
		u.RawQuery = ""
	case strings.HasPrefix(u.Path, "/pages/"), strings.HasPrefix(u.Path, "/reviews/"):
		u.Path = "/inbox"
		u.RawQuery = ""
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

// extractLogicalReturnSection maps a validated relative return_to path (flat or hierarchical, list or detail)
// to its logical section key and reports whether the path was a detail page (whose query params should be cleared).
func extractLogicalReturnSection(p string) (section string, isDetail bool) {
	trimmed := strings.Trim(strings.TrimSpace(p), "/")
	if trimmed == "" {
		return "inbox", false
	}
	parts := strings.Split(trimmed, "/")
	// Global root paths and flat sections.
	switch parts[0] {
	case "inbox", "projects", "team":
		return parts[0], len(parts) > 1
	case "tasks", "proposals", "specs", "adrs", "agents", "architecture", "events", "timeline":
		return parts[0], len(parts) > 1
	case "pages", "reviews", "review":
		return "inbox", true
	}
	// Hierarchical project or project/repo paths: /{project}[/{repo}][/{section}[/{id}...]].
	if contracts.ValidateProjectSegment(parts[0]) == nil {
		if len(parts) == 1 {
			return "overview", false
		}
		if sec, detail, ok := matchScopedSection(parts[1:]); ok {
			return sec, detail
		}
		if len(parts) >= 2 && contracts.ValidateRepoSlug(parts[1]) == nil {
			if len(parts) == 2 {
				return "overview", false
			}
			if sec, detail, ok := matchScopedSection(parts[2:]); ok {
				return sec, detail
			}
		}
	}
	return "inbox", true
}

func matchScopedSection(rest []string) (section string, isDetail bool, ok bool) {
	if len(rest) == 0 {
		return "", false, false
	}
	switch rest[0] {
	case "tasks", "proposals", "specs", "adrs", "agents", "architecture", "events", "timeline":
		return rest[0], len(rest) > 1, true
	case "pages", "reviews", "review":
		return "inbox", true, true
	default:
		return "", false, false
	}
}

func buildCanonicalSectionPathForScope(ctx context.Context, repo store.Repository, section, repoVal string) string {
	switch section {
	case "inbox":
		return contracts.URLInbox()
	case "projects":
		return contracts.URLProjects()
	case "team":
		return contracts.URLTeam()
	}
	scope := parseActiveScope(repoVal)
	var proj, repoSlug string
	switch scope.Kind {
	case "project":
		p := strings.ToLower(strings.TrimSpace(scope.Value))
		if contracts.ValidateProjectSegment(p) == nil {
			if _, exists, err := resolveProjectExists(ctx, repo, p); err == nil && exists {
				proj = p
			}
		}
	case "repo":
		p, r := resolveRepoProjectAndSlugForRecord(ctx, repo, scope.Value, "")
		if contracts.ValidateProjectSegment(p) == nil && contracts.ValidateRepoSlug(r) == nil {
			if rec, err := resolveProjectRepo(ctx, repo, p, r); err == nil && rec != nil {
				proj = p
				repoSlug = r
			}
		}
	}
	if proj == "" {
		switch section {
		case "tasks", "proposals", "specs", "adrs", "agents", "architecture", "events", "timeline":
			return "/" + section
		case "overview":
			return contracts.URLProjects()
		default:
			return defaultRepoReturn
		}
	}
	if repoSlug != "" {
		switch section {
		case "tasks":
			if u, err := contracts.URLRepoTasks(proj, repoSlug); err == nil {
				return u
			}
		case "proposals":
			if u, err := contracts.URLRepoProposals(proj, repoSlug); err == nil {
				return u
			}
		case "specs":
			if u, err := contracts.URLRepoSpecs(proj, repoSlug); err == nil {
				return u
			}
		case "adrs":
			if u, err := contracts.URLRepoADRs(proj, repoSlug); err == nil {
				return u
			}
		case "agents":
			if u, err := contracts.URLRepoAgents(proj, repoSlug); err == nil {
				return u
			}
		case "architecture":
			if u, err := contracts.URLRepoArchitecture(proj, repoSlug); err == nil {
				return u
			}
		case "events":
			if u, err := contracts.URLRepoEvents(proj, repoSlug); err == nil {
				return u
			}
		case "timeline":
			if u, err := contracts.URLProjectTimeline(proj); err == nil {
				return u
			}
		case "overview":
			if u, err := contracts.URLRepo(proj, repoSlug); err == nil {
				return u
			}
		}
	}
	switch section {
	case "tasks":
		if u, err := contracts.URLProjectTasks(proj); err == nil {
			return u
		}
	case "proposals":
		if u, err := contracts.URLProjectProposals(proj); err == nil {
			return u
		}
	case "specs":
		if u, err := contracts.URLProjectSpecs(proj); err == nil {
			return u
		}
	case "adrs":
		if u, err := contracts.URLProjectADRs(proj); err == nil {
			return u
		}
	case "agents":
		if u, err := contracts.URLProjectAgents(proj); err == nil {
			return u
		}
	case "architecture":
		if u, err := contracts.URLProjectArchitecture(proj); err == nil {
			return u
		}
	case "events":
		if u, err := contracts.URLProjectEvents(proj); err == nil {
			return u
		}
	case "timeline":
		if u, err := contracts.URLProjectTimeline(proj); err == nil {
			return u
		}
	case "overview":
		if u, err := contracts.URLProject(proj); err == nil {
			return u
		}
	}
	return defaultRepoReturn
}

func resolveRepoSwitcherRedirect(ctx context.Context, repo store.Repository, rawReturnTo, newRepoVal string) string {
	sanitized := sanitizeRepoReturnTo(rawReturnTo)
	if sanitized == defaultRepoReturn {
		// Distinguish explicit valid /inbox (possibly with query) from rejected invalid return_to.
		s := strings.TrimSpace(rawReturnTo)
		if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\r\n\\") {
			return defaultRepoReturn
		}
	}
	u, err := url.Parse(sanitized)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return defaultRepoReturn
	}
	section, isDetail := extractLogicalReturnSection(u.Path)
	targetPath := buildCanonicalSectionPathForScope(ctx, repo, section, newRepoVal)
	if isDetail || u.RawQuery == "" {
		return targetPath
	}
	q := u.Query()
	q.Del("repo")
	if enc := q.Encode(); enc != "" {
		return targetPath + "?" + enc
	}
	return targetPath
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

	target := resolveRepoSwitcherRedirect(req.Context(), deps.Repo, req.FormValue("return_to"), repoVal)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, target, http.StatusSeeOther)
}

// repoScopeResolver caches task-to-repository links for the duration of a single HTTP request.
type repoScopeResolver struct {
	ctx          context.Context
	repo         store.Repository
	taskRepos    map[string][]string
	knownRepos   []store.RepositoryRecord
	repoProjects map[string]string
}

func extractRepoProjectID(rec store.RepositoryRecord) string {
	if p := strings.ToLower(strings.TrimSpace(rec.ProjectID)); p != "" && p != "default" {
		return p
	}
	if len(rec.ArchitectureJSON) > 0 {
		var meta struct {
			ProjectID string `json:"project_id"`
			Project   string `json:"project"`
		}
		if err := json.Unmarshal(rec.ArchitectureJSON, &meta); err == nil {
			if p := strings.ToLower(strings.TrimSpace(meta.ProjectID)); p != "" && p != "default" {
				return p
			}
			if p := strings.ToLower(strings.TrimSpace(meta.Project)); p != "" && p != "default" {
				return p
			}
		}
	}
	if idx := strings.Index(strings.TrimSpace(rec.RepoID), "/"); idx > 0 {
		return strings.ToLower(strings.TrimSpace(rec.RepoID[:idx]))
	}
	return strings.ToLower(strings.TrimSpace(rec.ProjectID))
}

func newRepoScopeResolver(ctx context.Context, repo store.Repository) *repoScopeResolver {
	var known []store.RepositoryRecord
	if repo != nil {
		known, _ = repo.ListRepositories(ctx)
	}
	projects := make(map[string]string, len(known))
	for _, rec := range known {
		rid := normalizeRepoFilter(rec.RepoID)
		if rid == "" {
			continue
		}
		if pid := extractRepoProjectID(rec); pid != "" {
			projects[rid] = pid
		}
	}
	return &repoScopeResolver{
		ctx:          ctx,
		repo:         repo,
		taskRepos:    make(map[string][]string),
		knownRepos:   known,
		repoProjects: projects,
	}
}

func (r *repoScopeResolver) repoMatchesProject(repoID, projectNS string) bool {
	if r == nil || repoID == "" || projectNS == "" {
		return false
	}
	rid := normalizeRepoFilter(repoID)
	ns := strings.ToLower(strings.TrimSpace(projectNS))
	if rid == "" || ns == "" {
		return false
	}
	if p, ok := r.repoProjects[rid]; ok && p == ns {
		return true
	}
	if idx := strings.Index(rid, "/"); idx > 0 && rid[:idx] == ns {
		return true
	}
	return false
}

func (r *repoScopeResolver) matchesScopeValues(repoID, projectID, activeScope string) bool {
	scope := parseActiveScope(activeScope)
	if scope.Kind == "" {
		return true
	}
	if scope.Kind == "project" {
		if strings.ToLower(strings.TrimSpace(projectID)) == scope.Value {
			return true
		}
		return r.repoMatchesProject(repoID, scope.Value)
	}
	return normalizeRepoFilter(repoID) == scope.Value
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
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	repos := r.TaskRepos(taskID)
	if scope.Kind == "project" {
		for _, rid := range repos {
			if r.repoMatchesProject(rid, scope.Value) {
				return true
			}
		}
		return false
	}
	return slices.Contains(repos, scope.Value)
}

func (r *repoScopeResolver) MatchesTaskRecord(task contracts.Task, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if scope.Kind == "project" && strings.EqualFold(strings.TrimSpace(task.ProjectKey), scope.Value) {
		return true
	}
	return r.MatchesTask(task.ID, activeRepo)
}

func isReservedRepoSubdir(seg string) bool {
	switch strings.ToLower(strings.TrimSpace(seg)) {
	case "specs", "proposals", "tasks", "changes", "archive", "docs", "contracts", "reviews", "pages", "events", "timeline":
		return true
	default:
		return false
	}
}

// extractRepoFromPath extracts <org>/<repo> or <repo> from strings containing "repos/<repo_id>/".
func extractRepoFromPath(candidates ...string) string {
	return extractRepoFromPathWithKnown(nil, candidates...)
}

func extractRepoFromPathWithKnown(known []store.RepositoryRecord, candidates ...string) string {
	for _, raw := range candidates {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		lower := strings.ToLower(s)
		_, rest, ok := strings.Cut(lower, "repos/")
		if !ok || rest == "" {
			continue
		}
		rest = strings.TrimLeft(rest, "/")
		if rest == "" {
			continue
		}
		// 1. Prefer longest prefix match against known registered repositories at a segment boundary.
		bestKnown := ""
		for _, rec := range known {
			rid := normalizeRepoFilter(rec.RepoID)
			if rid == "" {
				continue
			}
			if rest == rid || strings.HasPrefix(rest, rid+"/") {
				if len(rid) > len(bestKnown) {
					bestKnown = rid
				}
			}
		}
		if bestKnown != "" {
			return bestKnown
		}
		// 2. Fallback: preserve two-segment <org>/<repo> unless second segment is a reserved sub-directory.
		segs := strings.Split(rest, "/")
		if len(segs) == 0 || segs[0] == "" {
			continue
		}
		if len(segs) >= 2 && segs[1] != "" && !isReservedRepoSubdir(segs[1]) {
			return normalizeRepoFilter(segs[0] + "/" + segs[1])
		}
		return normalizeRepoFilter(segs[0])
	}
	return ""
}

func (r *repoScopeResolver) extractRepo(candidates ...string) string {
	if r == nil {
		return extractRepoFromPath(candidates...)
	}
	return extractRepoFromPathWithKnown(r.knownRepos, candidates...)
}

// ProposalRepo attributes a proposal strictly via task-repo links, explicit RepoName, or canonical SpecID path.
// It never performs substring matching against ProposalRecord.Title.
func (r *repoScopeResolver) ProposalRepo(p store.ProposalRecord) string {
	if rid := r.PrimaryTaskRepo(p.TaskUUID); rid != "" {
		return rid
	}
	if rid := normalizeRepoFilter(p.RepoName); rid != "" {
		return rid
	}
	if rid := r.extractRepo(p.SpecID); rid != "" {
		return rid
	}
	return ""
}

func (r *repoScopeResolver) MatchesProposal(p store.ProposalRecord, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if p.TaskUUID != "" && len(r.TaskRepos(p.TaskUUID)) > 0 {
		return r.MatchesTask(p.TaskUUID, activeRepo)
	}
	return r.matchesScopeValues(r.ProposalRepo(p), p.ProjectID, activeRepo)
}

func (r *repoScopeResolver) LeaseRepo(l store.AgentLease) string {
	if rid := r.PrimaryTaskRepo(l.TaskID); rid != "" {
		return rid
	}
	return r.extractRepo(l.WorktreeKey, l.Branch)
}

func (r *repoScopeResolver) MatchesLease(l store.AgentLease, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if len(r.TaskRepos(l.TaskID)) > 0 && r.MatchesTask(l.TaskID, activeRepo) {
		return true
	}
	rid := r.extractRepo(l.WorktreeKey, l.Branch)
	return r.matchesScopeValues(rid, "", activeRepo)
}

func (r *repoScopeResolver) InboxItemRepo(it InboxItem) string {
	if rid := r.PrimaryTaskRepo(it.TaskID); rid != "" {
		return rid
	}
	return r.extractRepo(it.URLPath, it.Title, it.Subtitle)
}

func (r *repoScopeResolver) MatchesInboxItem(it InboxItem, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if it.TaskID != "" && len(r.TaskRepos(it.TaskID)) > 0 {
		return r.MatchesTask(it.TaskID, activeRepo)
	}
	rid := r.extractRepo(it.URLPath, it.Title, it.Subtitle)
	return r.matchesScopeValues(rid, "", activeRepo)
}

func (r *repoScopeResolver) MatchesActionPage(p store.ActionPage, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if p.TaskID != "" && len(r.TaskRepos(p.TaskID)) > 0 {
		return r.MatchesTask(p.TaskID, activeRepo)
	}
	rid := r.extractRepo(p.TargetID, p.Title)
	return r.matchesScopeValues(rid, "", activeRepo)
}

func (r *repoScopeResolver) MatchesSpec(s store.SpecRecord, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	rid := r.extractRepo(s.Slug)
	return r.matchesScopeValues(rid, "", activeRepo)
}

func (r *repoScopeResolver) MatchesURI(uri, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	rid := r.extractRepo(uri)
	return r.matchesScopeValues(rid, "", activeRepo)
}

func eventPayloadString(payload map[string]any, keys ...string) string {
	if len(payload) == 0 {
		return ""
	}
	for _, k := range keys {
		if raw, ok := payload[k]; ok {
			if s, ok := raw.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func (r *repoScopeResolver) StreamEventRepo(ev contracts.Event) string {
	if rid := r.PrimaryTaskRepo(ev.EntityID); rid != "" {
		return rid
	}
	if tid := eventPayloadString(ev.Payload, "task_id", "task_uuid"); tid != "" {
		if rid := r.PrimaryTaskRepo(tid); rid != "" {
			return rid
		}
	}
	if rid := normalizeRepoFilter(eventPayloadString(ev.Payload, "repo_name", "repo_id")); rid != "" {
		return rid
	}
	return r.extractRepo(ev.EntityID, ev.SpecID, ev.Summary)
}

func (r *repoScopeResolver) MatchesStreamEvent(ev contracts.Event, activeRepo string) bool {
	scope := parseActiveScope(activeRepo)
	if scope.Kind == "" {
		return true
	}
	if len(r.TaskRepos(ev.EntityID)) > 0 {
		return r.MatchesTask(ev.EntityID, activeRepo)
	}
	if tid := eventPayloadString(ev.Payload, "task_id", "task_uuid"); tid != "" && len(r.TaskRepos(tid)) > 0 {
		return r.MatchesTask(tid, activeRepo)
	}
	projectID := eventPayloadString(ev.Payload, "project_id")
	return r.matchesScopeValues(r.StreamEventRepo(ev), projectID, activeRepo)
}
