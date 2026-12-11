package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func guardProject(deps Dependencies, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		project := chi.URLParam(req, "project")
		if contracts.ValidateProjectSegment(project) != nil {
			renderErrorPage(w, req, deps, http.StatusNotFound, "")
			return
		}
		if wantsJSONResponse(req) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "")
			return
		}
		next(w, req)
	}
}

func guardProjectRepo(deps Dependencies, next http.HandlerFunc) http.HandlerFunc {
	return guardProject(deps, func(w http.ResponseWriter, req *http.Request) {
		repoSlug := chi.URLParam(req, "repo")
		if contracts.ValidateRepoSlug(repoSlug) != nil {
			renderErrorPage(w, req, deps, http.StatusNotFound, "")
			return
		}
		next(w, req)
	})
}

func isValidProjectSegment(project string) bool {
	return contracts.ValidateProjectSegment(project) == nil
}

func resolveProjectExists(ctx context.Context, repo store.Repository, project string) ([]store.RepositoryRecord, bool, error) {
	if repo == nil {
		return nil, false, nil
	}
	project = strings.ToLower(strings.TrimSpace(project))
	if !isValidProjectSegment(project) {
		return nil, false, nil
	}
	repos, err := repo.ListRepositoriesByProject(ctx, project)
	if err != nil {
		return nil, false, err
	}
	if len(repos) > 0 {
		return repos, true, nil
	}
	if tasks, tErr := repo.ListTasks(ctx, store.TaskFilter{ProjectKey: project, Limit: 1}); tErr == nil && len(tasks) > 0 {
		return nil, true, nil
	}
	if adrs, aErr := repo.ListADRs(ctx, contracts.ADRFilter{ProjectID: project}); aErr == nil && len(adrs) > 0 {
		return nil, true, nil
	}
	if specs, sErr := repo.ListAllSpecs(ctx); sErr == nil {
		for _, sp := range specs {
			if strings.EqualFold(strings.TrimSpace(sp.ProjectID), project) && (strings.TrimSpace(sp.RepoName) != "" || strings.TrimSpace(sp.RepoID) != "") {
				return nil, true, nil
			}
		}
	}
	return nil, false, nil
}

func resolveProjectRepo(ctx context.Context, repo store.Repository, project, repoSlug string) (*store.RepositoryRecord, error) {
	if repo == nil {
		return nil, store.ErrNotFound
	}
	return repo.GetRepositoryByProjectSlug(ctx, strings.ToLower(strings.TrimSpace(project)), strings.ToLower(strings.TrimSpace(repoSlug)))
}

func resolveRepoProjectAndSlugForRecord(ctx context.Context, repo store.Repository, repoIDOrName, fallbackProjectID string) (string, string) {
	ref := strings.ToLower(strings.TrimSpace(repoIDOrName))
	if ref != "" && repo != nil {
		if rec, err := repo.GetRepository(ctx, ref); err == nil && rec != nil {
			proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
			if proj == "" {
				proj = extractRepoProjectID(*rec)
			}
			slug := strings.ToLower(strings.TrimSpace(rec.RepoSlug))
			if slug == "" {
				slug = contracts.DeriveRepoSlug(rec.RepoID)
			}
			return proj, slug
		}
	}
	proj := strings.ToLower(strings.TrimSpace(fallbackProjectID))
	if proj == "" && ref != "" {
		if idx := strings.Index(ref, "/"); idx > 0 {
			proj = ref[:idx]
		}
	}
	slug := contracts.DeriveRepoSlug(ref)
	return proj, slug
}

func resolveTaskProjectKey(ctx context.Context, repo store.Repository, task *contracts.Task) string {
	if task == nil {
		return ""
	}
	if p := strings.ToLower(strings.TrimSpace(task.ProjectKey)); p != "" {
		return p
	}
	if repo == nil {
		return ""
	}
	links, err := repo.ListTaskRepositories(ctx, task.ID)
	if err != nil || len(links) == 0 {
		return ""
	}
	chosen := links[0].RepoID
	for _, l := range links {
		if strings.EqualFold(strings.TrimSpace(l.Role), "primary") && strings.TrimSpace(l.RepoID) != "" {
			chosen = l.RepoID
			break
		}
	}
	proj, _ := resolveRepoProjectAndSlugForRecord(ctx, repo, chosen, "")
	return proj
}

func resolveProposalProjectKey(ctx context.Context, repo store.Repository, pr *store.ProposalRecord) string {
	if pr == nil {
		return ""
	}
	if p := strings.ToLower(strings.TrimSpace(pr.ProjectID)); p != "" {
		return p
	}
	if repo != nil && strings.TrimSpace(pr.TaskUUID) != "" {
		if task, err := repo.GetTask(ctx, pr.TaskUUID); err == nil && task != nil {
			if p := resolveTaskProjectKey(ctx, repo, task); p != "" {
				return p
			}
		}
	}
	if strings.TrimSpace(pr.RepoName) != "" {
		proj, _ := resolveRepoProjectAndSlugForRecord(ctx, repo, pr.RepoName, "")
		return proj
	}
	return ""
}

func resolveActionPageProjectKey(ctx context.Context, repo store.Repository, page store.ActionPage) string {
	if repo != nil && strings.TrimSpace(page.TaskID) != "" {
		if task, err := repo.GetTask(ctx, page.TaskID); err == nil && task != nil {
			if proj := resolveTaskProjectKey(ctx, repo, task); proj != "" {
				return proj
			}
		}
	}
	if strings.TrimSpace(page.RepoName) != "" {
		if proj, _ := resolveRepoProjectAndSlugForRecord(ctx, repo, page.RepoName, ""); proj != "" {
			return proj
		}
	}
	if repo != nil && strings.TrimSpace(page.TargetID) != "" {
		switch page.Kind {
		case store.ActionPageKindProposalApprove:
			if pr, err := repo.GetProposal(ctx, page.TargetID); err == nil && pr != nil {
				if proj := resolveProposalProjectKey(ctx, repo, pr); proj != "" {
					return proj
				}
			}
		case store.ActionPageKindSpecApprove:
			if sp, err := repo.GetSpecBySlug(ctx, page.TargetID); err == nil && sp != nil {
				if proj, _ := resolveRepoProjectAndSlugForRecord(ctx, repo, specRepoRef(sp), sp.ProjectID); proj != "" {
					return proj
				}
			}
		}
	}
	return ""
}

func isSpecAccessible(ctx context.Context, repo store.Repository, spec *store.SpecRecord) (*store.MaterialRecord, bool, error) {
	if spec == nil {
		return nil, false, nil
	}
	matID := strings.TrimSpace(spec.SourceMaterialID)
	if matID == "" {
		return nil, true, nil
	}
	mat, err := repo.GetMaterial(ctx, matID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if mat == nil || mat.Exposure != contracts.ExposureActive || (mat.Zone != contracts.ZoneConfirmed && mat.Zone != contracts.ZoneTeam) {
		return nil, false, nil
	}
	return mat, true, nil
}

func specRepoRef(spec *store.SpecRecord) string {
	if spec == nil {
		return ""
	}
	if rn := strings.TrimSpace(spec.RepoName); rn != "" {
		return rn
	}
	return strings.TrimSpace(spec.RepoID)
}

func resolveSpecCanonicalURL(ctx context.Context, repo store.Repository, spec *store.SpecRecord) (string, error) {
	if spec == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	repoRef := specRepoRef(spec)
	if repoRef == "" {
		return contracts.URLGlobalSpec(spec.Slug)
	}
	proj, slug := resolveRepoProjectAndSlugForRecord(ctx, repo, repoRef, spec.ProjectID)
	return contracts.URLRepoSpec(proj, slug, spec.Slug)
}

func resolveSpecRevisionCanonicalURL(ctx context.Context, repo store.Repository, spec *store.SpecRecord, rev int64) (string, error) {
	if spec == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	repoRef := specRepoRef(spec)
	if repoRef == "" {
		return contracts.URLGlobalSpecRevision(spec.Slug, rev)
	}
	proj, slug := resolveRepoProjectAndSlugForRecord(ctx, repo, repoRef, spec.ProjectID)
	return contracts.URLRepoSpecRevision(proj, slug, spec.Slug, rev)
}

func taskCanonicalLeaf(task *contracts.Task) string {
	if task == nil {
		return ""
	}
	if k := strings.TrimSpace(task.TicketKey); k != "" {
		return k
	}
	return strings.TrimSpace(task.ID)
}

func resolveTaskCanonicalURL(ctx context.Context, repo store.Repository, task *contracts.Task) (string, error) {
	if task == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	proj := resolveTaskProjectKey(ctx, repo, task)
	return contracts.URLProjectTask(proj, taskCanonicalLeaf(task))
}

func resolveReviewCanonicalURL(ctx context.Context, repo store.Repository, task *contracts.Task) (string, error) {
	if task == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	proj := resolveTaskProjectKey(ctx, repo, task)
	return contracts.URLProjectReview(proj, taskCanonicalLeaf(task))
}

func resolveADRCanonicalURL(ctx context.Context, repo store.Repository, rec *contracts.ADR) (string, error) {
	if rec == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	proj := strings.ToLower(strings.TrimSpace(rec.ProjectID))
	if rec.Scope == contracts.ADRScopeService {
		resolvedProj, repoSlug := resolveRepoProjectAndSlugForRecord(ctx, repo, rec.RepoName, proj)
		if resolvedProj != "" {
			proj = resolvedProj
		}
		return contracts.URLADR(proj, repoSlug, contracts.ADRScopeService, rec.ID)
	}
	return contracts.URLADR(proj, "", contracts.ADRScopePlatform, rec.ID)
}

func resolveProposalCanonicalURL(ctx context.Context, repo store.Repository, pr *store.ProposalRecord) (string, error) {
	if pr == nil {
		return "", contracts.ErrInvalidURLIdentifier
	}
	proj := resolveProposalProjectKey(ctx, repo, pr)
	return contracts.URLProjectProposal(proj, pr.ID)
}

func resolveActionPageCanonicalURL(ctx context.Context, repo store.Repository, page store.ActionPage) (string, error) {
	proj := resolveActionPageProjectKey(ctx, repo, page)
	return contracts.URLProjectPage(proj, page.ID)
}

func safeFlatEntityPath(prefix, rawID, sectionFallback string) string {
	cleanID, err := contracts.ValidateURLLeafIdentifier(strings.TrimSpace(rawID))
	if err != nil {
		return sectionFallback
	}
	return prefix + cleanID
}

func resolveTaskCanonicalURLWithFallback(ctx context.Context, repo store.Repository, task *contracts.Task) string {
	if task == nil {
		return "/tasks"
	}
	if canon, err := resolveTaskCanonicalURL(ctx, repo, task); err == nil && canon != "" {
		return canon
	}
	return safeFlatEntityPath("/tasks/", task.ID, "/tasks")
}

func resolveTaskIDCanonicalURLWithFallback(ctx context.Context, repo store.Repository, taskID string) string {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return "/tasks"
	}
	if repo != nil {
		if task, err := repo.GetTask(ctx, id); err == nil && task != nil {
			return resolveTaskCanonicalURLWithFallback(ctx, repo, task)
		}
	}
	return safeFlatEntityPath("/tasks/", id, "/tasks")
}

func resolveTaskAnchorURLWithFallback(ctx context.Context, repo store.Repository, task *contracts.Task, taskID, anchorPrefix, anchorID string) string {
	base := ""
	if task != nil {
		base = resolveTaskCanonicalURLWithFallback(ctx, repo, task)
	} else {
		base = resolveTaskIDCanonicalURLWithFallback(ctx, repo, taskID)
	}
	cleanAnchor, err := contracts.ValidateURLLeafIdentifier(strings.TrimSpace(anchorID))
	if err != nil || base == "/tasks" {
		return base
	}
	return base + "#" + anchorPrefix + cleanAnchor
}

func resolveReviewCanonicalURLWithFallback(ctx context.Context, repo store.Repository, task *contracts.Task, taskID string) string {
	if task == nil && repo != nil && strings.TrimSpace(taskID) != "" {
		if loaded, err := repo.GetTask(ctx, strings.TrimSpace(taskID)); err == nil && loaded != nil {
			task = loaded
		}
	}
	if task != nil {
		if canon, err := resolveReviewCanonicalURL(ctx, repo, task); err == nil && canon != "" {
			return canon
		}
		return safeFlatEntityPath("/reviews/", task.ID, "/inbox")
	}
	return safeFlatEntityPath("/reviews/", taskID, "/inbox")
}

func resolveActionPageCanonicalURLWithFallback(ctx context.Context, repo store.Repository, page store.ActionPage) string {
	if canon, err := resolveActionPageCanonicalURL(ctx, repo, page); err == nil && canon != "" {
		return canon
	}
	return safeFlatEntityPath("/pages/", page.ID, "/inbox")
}

func resolveActionPageIDCanonicalURLWithFallback(ctx context.Context, repo store.Repository, pageID string) string {
	id := strings.TrimSpace(pageID)
	if id == "" {
		return "/inbox"
	}
	if repo != nil {
		if page, err := repo.GetActionPage(ctx, id); err == nil {
			return resolveActionPageCanonicalURLWithFallback(ctx, repo, page)
		}
	}
	return safeFlatEntityPath("/pages/", id, "/inbox")
}

func resolveProposalCanonicalURLWithFallback(ctx context.Context, repo store.Repository, pr *store.ProposalRecord) string {
	if pr == nil {
		return "/proposals"
	}
	if canon, err := resolveProposalCanonicalURL(ctx, repo, pr); err == nil && canon != "" {
		return canon
	}
	return safeFlatEntityPath("/proposals/", pr.ID, "/proposals")
}

func resolveSpecCanonicalURLWithFallback(ctx context.Context, repo store.Repository, spec *store.SpecRecord) string {
	if spec == nil {
		return "/specs"
	}
	if canon, err := resolveSpecCanonicalURL(ctx, repo, spec); err == nil && canon != "" {
		return canon
	}
	if global, err := contracts.URLGlobalSpec(spec.Slug); err == nil && global != "" {
		return global
	}
	return "/specs"
}

func resolveADRCanonicalURLWithFallback(ctx context.Context, repo store.Repository, rec *contracts.ADR) string {
	if rec == nil {
		return "/adrs"
	}
	if canon, err := resolveADRCanonicalURL(ctx, repo, rec); err == nil && canon != "" {
		return canon
	}
	// If a service ADR lost its repo_slug but still has a valid project, fall back to project ADR path.
	if rec.Scope == contracts.ADRScopeService {
		if projPath, err := contracts.URLProjectADR(strings.ToLower(strings.TrimSpace(rec.ProjectID)), rec.ID); err == nil && projPath != "" {
			return projPath
		}
	}
	return safeFlatEntityPath("/adrs/", rec.ID, "/adrs")
}

func resolveADRIDCanonicalURLWithFallback(ctx context.Context, repo store.Repository, adrID string) string {
	id := strings.TrimSpace(adrID)
	if id == "" {
		return "/adrs"
	}
	if repo != nil {
		if rec, err := repo.GetADR(ctx, id); err == nil && rec != nil {
			return resolveADRCanonicalURLWithFallback(ctx, repo, rec)
		}
	}
	return safeFlatEntityPath("/adrs/", id, "/adrs")
}

func buildRedirectLocation(canonicalPath string, origQuery url.Values, dropKeys ...string) string {
	if !strings.HasPrefix(canonicalPath, "/") || strings.HasPrefix(canonicalPath, "//") {
		return "/inbox"
	}
	if len(origQuery) == 0 {
		return canonicalPath
	}
	copied := make(url.Values, len(origQuery))
	for k, vals := range origQuery {
		copied[k] = append([]string(nil), vals...)
	}
	for _, drop := range dropKeys {
		copied.Del(drop)
	}
	if enc := copied.Encode(); enc != "" {
		return canonicalPath + "?" + enc
	}
	return canonicalPath
}

func writeCanonicalRedirect(w http.ResponseWriter, req *http.Request, canonicalPath string, dropKeys ...string) {
	var q url.Values
	if req != nil && req.URL != nil {
		q = req.URL.Query()
	}
	loc := buildRedirectLocation(canonicalPath, q, dropKeys...)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, loc, http.StatusFound)
}

func renderDisambiguation(
	w http.ResponseWriter,
	req *http.Request,
	deps Dependencies,
	res *authResult,
	heading, description, lookupKey string,
	candidates []views.DisambiguationCandidate,
) {
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].ProjectID != candidates[j].ProjectID {
			return candidates[i].ProjectID < candidates[j].ProjectID
		}
		if candidates[i].RepoLabel != candidates[j].RepoLabel {
			return candidates[i].RepoLabel < candidates[j].RepoLabel
		}
		if candidates[i].Title != candidates[j].Title {
			return candidates[i].Title < candidates[j].Title
		}
		return candidates[i].CanonicalURL < candidates[j].CanonicalURL
	})
	directReq := req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	shell := buildNavShellForRequest(directReq.Context(), deps.Repo, res, directReq)
	shell.BreadcrumbTitle = heading
	entityKind := ""
	if len(candidates) > 0 && candidates[0].EntityLabel == "Спецификация" {
		entityKind = "spec"
	}
	renderTempl(w, directReq.Context(), http.StatusOK, views.DisambiguationPage(views.DisambiguationPageData{
		Shell:       toViewNavShell(shell),
		EntityKind:  entityKind,
		Heading:     heading,
		Description: description,
		LookupKey:   lookupKey,
		Candidates:  candidates,
	}, uiAssets.viewPaths()))
}
