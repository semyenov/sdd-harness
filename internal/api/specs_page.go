package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

func specStatusLabel(status contracts.SpecStatus) string {
	switch status {
	case contracts.SpecDraft:
		return "Черновик"
	case contracts.SpecApproved:
		return "Утверждена"
	case contracts.SpecSuperseded:
		return "Заменена"
	default:
		if s := strings.TrimSpace(string(status)); s != "" {
			return s
		}
		return "Черновик"
	}
}

func normalizeSpecStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "approved", "draft", "superseded":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesSpecStatusFilter(status contracts.SpecStatus, filter string) bool {
	switch filter {
	case "approved":
		return status == contracts.SpecApproved
	case "draft":
		return status == contracts.SpecDraft
	case "superseded":
		return status == contracts.SpecSuperseded
	default:
		return true
	}
}

func buildSpecsURL(status, query, repo string) string {
	q := url.Values{}
	if status != "" && status != "all" {
		q.Set("status", status)
	}
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	if strings.TrimSpace(repo) != "" {
		q.Set("repo", strings.TrimSpace(repo))
	}
	if encoded := q.Encode(); encoded != "" {
		return "/specs?" + encoded
	}
	return "/specs"
}

func buildSpecsEmptyState(totalCount int, status, query, repo, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" && repo == "" {
		return "Спецификации еще не синхронизированы.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории спецификаций совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" || repo != "" {
		return "Ничего не найдено",
			"В выбранной категории спецификаций пока нет.",
			"Показать все спецификации",
			buildSpecsURL("all", "", "")
	}
	return "Спецификации еще не синхронизированы.", "", "", ""
}

func handleGetSpecsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	statusFilter := normalizeSpecStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	repoFilter := resolveActiveRepo(req)
	needle := strings.ToLower(query)

	allSpecs, err := deps.Repo.ListAllSpecs(req.Context())
	if err != nil {
		http.Error(w, "failed to list specs", http.StatusInternalServerError)
		return
	}
	repoCounts := make(map[string]int)
	for _, s := range allSpecs {
		if rn := strings.TrimSpace(s.RepoName); rn != "" {
			repoCounts[rn]++
		}
	}
	var registeredRepos []store.RepositoryRecord
	if repos, rErr := deps.Repo.ListRepositories(req.Context()); rErr == nil {
		registeredRepos = repos
		for _, rr := range registeredRepos {
			if rn := strings.TrimSpace(rr.RepoID); rn != "" {
				if _, exists := repoCounts[rn]; !exists {
					repoCounts[rn] = 0
				}
			}
		}
	}
	repoTabs := make([]views.SpecRepoTab, 0, len(repoCounts))
	for name, cnt := range repoCounts {
		repoTabs = append(repoTabs, views.SpecRepoTab{
			Name:  name,
			Count: cnt,
			URL:   buildSpecsURL(statusFilter, query, name),
		})
	}
	sort.Slice(repoTabs, func(i, j int) bool {
		return repoTabs[i].Name < repoTabs[j].Name
	})

	specs := allSpecs
	scope := parseActiveScope(repoFilter)
	switch scope.Kind {
	case "repo":
		specs, err = deps.Repo.ListSpecsByRepo(req.Context(), scope.Value)
		if err != nil {
			http.Error(w, "failed to list specs", http.StatusInternalServerError)
			return
		}
	case "project":
		specs = filterSpecsByProjectScope(allSpecs, registeredRepos, scope.Value)
	}
	sort.Slice(specs, func(i, j int) bool {
		if specs[i].Slug != specs[j].Slug {
			return specs[i].Slug < specs[j].Slug
		}
		return specs[i].RepoName < specs[j].RepoName
	})
	actorNames := loadActorNames(req.Context(), deps.Repo)
	maintRecs, _ := deps.Repo.ListCapabilityMaintainers(req.Context())
	maintRows := make([]views.SpecMaintainerRow, 0, len(maintRecs))
	maintByCap := make(map[string]views.SpecMaintainerRow, len(maintRecs))
	for _, rec := range maintRecs {
		row := views.SpecMaintainerRow{
			Capability:      rec.Capability,
			Assigned:        true,
			ReviewerActorID: rec.ReviewerActorID,
			ReviewerName:    displayActorName(actorNames, rec.ReviewerActorID),
			UpdatedAt:       rec.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		}
		maintRows = append(maintRows, row)
		maintByCap[rec.Capability] = row
	}
	activeMats, _ := deps.Repo.ListActiveMaterials(req.Context(), []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})
	activeMatByID := make(map[string]store.MaterialRecord, len(activeMats))
	for _, am := range activeMats {
		activeMatByID[am.ID] = am
	}
	items := make([]views.SpecOverviewItem, 0, len(specs))
	var allCount, approvedCount, draftCount, supersededCount int
	capRowMap := make(map[string]views.SpecMaintainerRow, len(specs)+len(maintRows))
	maps.Copy(capRowMap, maintByCap)
	for _, s := range specs {
		if _, ok := capRowMap[s.Slug]; !ok {
			capRowMap[s.Slug] = views.SpecMaintainerRow{Capability: s.Slug}
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = s.Slug
		}
		bodyText := s.BodyText
		cachedL0 := strings.TrimSpace(s.AbstractL0)
		if strings.TrimSpace(s.SourceMaterialID) != "" {
			if mat, ok := activeMatByID[s.SourceMaterialID]; ok {
				if strings.TrimSpace(bodyText) == "" {
					bodyText = mat.BodyText
				}
				if cachedL0 == "" {
					cachedL0 = strings.TrimSpace(mat.AbstractL0)
				}
			} else {
				bodyText = ""
				cachedL0 = ""
			}
		}
		excerpt, reqCount, scenarioCount := extractSpecSummary(bodyText, title)
		if excerpt == "" && cachedL0 != "" {
			excerpt = cachedL0
		}
		excerpt = stripMarkdownSnippetNoise(excerpt)
		approvedBy := resolveActorName(actorNames, s.ApprovedBy)
		if approvedBy == "" {
			approvedBy = s.ApprovedBy
		}
		if !matchesLiteralQuery(needle, s.Slug, title, excerpt, bodyText, approvedBy, s.ApprovedBy) {
			continue
		}
		allCount++
		switch s.Status {
		case contracts.SpecApproved:
			approvedCount++
		case contracts.SpecDraft:
			draftCount++
		case contracts.SpecSuperseded:
			supersededCount++
		}
		if !matchesSpecStatusFilter(s.Status, statusFilter) {
			continue
		}
		maint := maintByCap[s.Slug]
		itemURL := buildSpecDetailURL(s.Slug, s.RepoName)
		if rs, ok := resolvedRouteScopeFromCtx(req.Context()); ok && rs.Mode == routeScopeExplicit {
			if canon, cErr := resolveSpecCanonicalURL(req.Context(), deps.Repo, &s); cErr == nil && canon != "" {
				itemURL = canon
			}
		}
		items = append(items, views.SpecOverviewItem{
			Slug:              s.Slug,
			RepoName:          s.RepoName,
			Title:             title,
			Excerpt:           excerpt,
			RequirementCount:  reqCount,
			ScenarioCount:     scenarioCount,
			Status:            string(s.Status),
			StatusLabel:       specStatusLabel(s.Status),
			Revision:          s.Revision,
			FullSHA:           s.CurrentSHA256,
			ShortSHA:          shortSHA(s.CurrentSHA256),
			ApprovedBy:        approvedBy,
			MaintainerActorID: maint.ReviewerActorID,
			MaintainerName:    maint.ReviewerName,
			URLPath:           itemURL,
			UpdatedAt:         s.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	capRows := make([]views.SpecMaintainerRow, 0, len(capRowMap))
	for _, row := range capRowMap {
		capRows = append(capRows, row)
	}
	sort.Slice(capRows, func(i, j int) bool {
		return capRows[i].Capability < capRows[j].Capability
	})
	var actorOptions []views.SpecActorOption
	if actors, aErr := deps.Repo.ListActors(req.Context()); aErr == nil {
		for _, a := range actors {
			if a.Active && a.Role != contracts.RoleViewer {
				lbl := a.ID
				if strings.TrimSpace(a.Name) != "" && strings.TrimSpace(a.Name) != a.ID {
					lbl = strings.TrimSpace(a.Name) + " (" + a.ID + ")"
				}
				actorOptions = append(actorOptions, views.SpecActorOption{ID: a.ID, Label: lbl})
			}
		}
		sort.Slice(actorOptions, func(i, j int) bool { return actorOptions[i].Label < actorOptions[j].Label })
	}
	isAdmin := res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role == contracts.RoleAdmin
	csrfToken := ""
	if res.Session != nil {
		csrfToken = res.Session.CSRFToken
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	clearSearchURL := buildSpecsURL(statusFilter, "", repoFilter)
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildSpecsEmptyState(len(specs), statusFilter, query, repoFilter, clearSearchURL)
	pageData := views.SpecsPageData{
		Shell:            toViewNavShell(buildNavShellForRequest(req.Context(), deps.Repo, res, req)),
		ActorID:          res.Actor.ID,
		ActorName:        actorName,
		IsAdmin:          isAdmin,
		CSRFToken:        csrfToken,
		Status:           statusFilter,
		Query:            query,
		HasQuery:         query != "",
		RepoFilter:       repoFilter,
		Repos:            repoTabs,
		AllReposURL:      buildSpecsURL(statusFilter, query, ""),
		AllReposCount:    len(allSpecs),
		AllURL:           buildSpecsURL("all", query, repoFilter),
		ApprovedURL:      buildSpecsURL("approved", query, repoFilter),
		DraftURL:         buildSpecsURL("draft", query, repoFilter),
		SupersededURL:    buildSpecsURL("superseded", query, repoFilter),
		AllCount:         allCount,
		ApprovedCount:    approvedCount,
		DraftCount:       draftCount,
		SupersededCount:  supersededCount,
		ClearSearchURL:   clearSearchURL,
		EmptyTitle:       emptyTitle,
		EmptyBody:        emptyBody,
		EmptyActionLabel: emptyActionLabel,
		EmptyActionURL:   emptyActionURL,
		Items:            items,
		Maintainers:      maintRows,
		CapabilityRows:   capRows,
		ActorOptions:     actorOptions,
	}
	renderTempl(w, req.Context(), http.StatusOK, views.SpecsPage(pageData, uiAssets.viewPaths()))
}

func handleUpsertMaintainerHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "human browser cookie session required", http.StatusForbidden)
		return
	}
	if res.Actor == nil || res.Actor.Role != contracts.RoleAdmin {
		http.Error(w, "admin role required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	capName := strings.TrimSpace(req.PostFormValue("capability"))
	reviewerID := strings.TrimSpace(req.PostFormValue("reviewer_actor_id"))
	if !store.IsValidCapabilityName(capName) || reviewerID == "" {
		http.Error(w, "valid capability (1..128 safe chars) and reviewer_actor_id are required", http.StatusUnprocessableEntity)
		return
	}
	if deps.Scanner == nil {
		http.Error(w, "scanner unavailable", http.StatusServiceUnavailable)
		return
	}
	if !scanTextClean(deps.Scanner, capName, reviewerID) {
		http.Error(w, "maintainer input blocked by secret/PII scanner", http.StatusUnprocessableEntity)
		return
	}
	reviewer, err := deps.Repo.GetActorByID(req.Context(), reviewerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "reviewer actor not found", http.StatusNotFound)
			return
		}
		http.Error(w, "lookup reviewer failed", http.StatusInternalServerError)
		return
	}
	if !reviewer.Active || reviewer.Role == contracts.RoleViewer {
		http.Error(w, "reviewer actor must be active and non-viewer", http.StatusUnprocessableEntity)
		return
	}
	rec, err := deps.Repo.UpsertCapabilityMaintainer(req.Context(), capName, reviewerID)
	if err != nil {
		http.Error(w, "save maintainer failed", http.StatusInternalServerError)
		return
	}
	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "maintainer_updated",
		Decision:   "allow",
		Reason:     fmt.Sprintf("capability=%s reviewer=%s", rec.Capability, rec.ReviewerActorID),
		FilePath:   "/specs",
	}})
	http.Redirect(w, req, "/specs", http.StatusSeeOther)
}

func handleDeleteMaintainerHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "human browser cookie session required", http.StatusForbidden)
		return
	}
	if res.Actor == nil || res.Actor.Role != contracts.RoleAdmin {
		http.Error(w, "admin role required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 16*1024)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	capName := strings.TrimSpace(req.PostFormValue("capability"))
	if capName == "" {
		http.Error(w, "capability is required", http.StatusUnprocessableEntity)
		return
	}
	if _, err := deps.Repo.DeleteCapabilityMaintainer(req.Context(), capName); err != nil {
		http.Error(w, "delete maintainer failed", http.StatusInternalServerError)
		return
	}
	_ = deps.Repo.InsertAuditEvents(req.Context(), []contracts.AuditEvent{{
		OccurredAt: time.Now().UTC(),
		ActorID:    res.Actor.ID,
		AgentKind:  "web",
		SessionID:  res.Session.ID,
		Phase:      contracts.PhaseSpec,
		HookEvent:  "maintainer_deleted",
		Decision:   "allow",
		Reason:     "capability=" + capName,
		FilePath:   "/specs",
	}})
	http.Redirect(w, req, "/specs", http.StatusSeeOther)
}

func parseSpecSlugParam(req *http.Request) (string, bool) {
	rawSlug := chi.URLParam(req, "slug")
	if req.URL.RawPath != "" {
		unescaped, uErr := url.PathUnescape(rawSlug)
		if uErr != nil {
			return "", false
		}
		rawSlug = unescaped
	}
	slug := strings.TrimSpace(rawSlug)
	if slug == "" || len(slug) > 128 || strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		return "", false
	}
	return slug, true
}

func parseSpecRevisionParam(req *http.Request) (int64, bool) {
	rawRev := strings.TrimSpace(chi.URLParam(req, "rev"))
	if rawRev == "" {
		return 0, false
	}
	rev, err := strconv.ParseInt(rawRev, 10, 64)
	if err != nil || rev < 1 {
		return 0, false
	}
	return rev, true
}

func loadAccessibleSpecContent(ctx context.Context, repo store.Repository, spec *store.SpecRecord) (bodyText, abstractL0, overviewL1 string, ok bool, serverErr error) {
	if spec == nil {
		return "", "", "", false, nil
	}
	bodyText = spec.BodyText
	if strings.TrimSpace(spec.SourceMaterialID) != "" {
		mat, mErr := repo.GetMaterial(ctx, spec.SourceMaterialID)
		if mErr != nil {
			if errors.Is(mErr, store.ErrNotFound) {
				return "", "", "", false, nil
			}
			return "", "", "", false, mErr
		}
		if mat == nil || mat.Exposure != contracts.ExposureActive || (mat.Zone != contracts.ZoneConfirmed && mat.Zone != contracts.ZoneTeam) {
			return "", "", "", false, nil
		}
		if strings.TrimSpace(bodyText) == "" {
			bodyText = mat.BodyText
		}
		abstractL0 = strings.TrimSpace(mat.AbstractL0)
		overviewL1 = strings.TrimSpace(mat.OverviewL1)
	}
	return bodyText, abstractL0, overviewL1, true, nil
}

func buildSpecArchLinks(spec *store.SpecRecord, registeredRepos []store.RepositoryRecord) ([]views.SpecArchLink, []views.SpecArchComponentLink) {
	if spec == nil || strings.TrimSpace(spec.RepoName) == "" {
		return nil, nil
	}
	var ownerRepo *store.RepositoryRecord
	for i := range registeredRepos {
		if strings.EqualFold(strings.TrimSpace(registeredRepos[i].RepoID), strings.TrimSpace(spec.RepoName)) {
			ownerRepo = &registeredRepos[i]
			break
		}
	}
	if ownerRepo == nil {
		return nil, nil
	}
	manifest := parseArchManifestDTO(ownerRepo.ArchitectureJSON)
	if manifest == nil {
		return nil, nil
	}
	repoArchURL := CanonicalRepoArchitectureURLForRepo(ownerRepo.RepoID, registeredRepos)
	wantSlug := strings.TrimSpace(spec.Slug)

	containerSet := make(map[string]archContainerDTO)
	containerByID := make(map[string]archContainerDTO, len(manifest.Containers))
	for _, c := range manifest.Containers {
		cid := strings.TrimSpace(c.ID)
		if cid == "" {
			continue
		}
		containerByID[cid] = c
		for _, ex := range c.Exposes {
			if strings.EqualFold(strings.TrimSpace(ex.Slug), wantSlug) {
				containerSet[cid] = c
				break
			}
		}
	}

	var linkedComponents []views.SpecArchComponentLink
	for _, comp := range manifest.Components {
		matched := slices.ContainsFunc(comp.Specs, func(s string) bool {
			return strings.EqualFold(strings.TrimSpace(s), wantSlug)
		})
		if !matched {
			continue
		}
		cid := strings.TrimSpace(comp.ContainerID)
		if cid != "" {
			if c, exists := containerByID[cid]; exists {
				containerSet[cid] = c
			}
		}
		compURL := buildArchQueryURL(repoArchURL, "", "c3", "", false, cid) + "#c3-components"
		linkedComponents = append(linkedComponents, views.SpecArchComponentLink{
			ID:          comp.ID,
			ContainerID: cid,
			URL:         compURL,
			Packages:    comp.Packages,
		})
	}
	sort.Slice(linkedComponents, func(i, j int) bool {
		return linkedComponents[i].ID < linkedComponents[j].ID
	})

	linkedContainers := make([]views.SpecArchLink, 0, len(containerSet))
	for cid, c := range containerSet {
		linkedContainers = append(linkedContainers, views.SpecArchLink{
			ID:   cid,
			Kind: c.Kind,
			URL:  buildArchQueryURL(repoArchURL, "", "c3", "", false, cid) + "#c3-components",
		})
	}
	sort.Slice(linkedContainers, func(i, j int) bool {
		return linkedContainers[i].ID < linkedContainers[j].ID
	})
	return linkedContainers, linkedComponents
}

func loadSpecConsumerRepos(ctx context.Context, repo store.Repository, spec *store.SpecRecord, registeredRepos []store.RepositoryRecord) []views.SpecConsumerRepo {
	if spec == nil || strings.TrimSpace(spec.RepoName) == "" {
		return nil
	}
	dependents, err := repo.ListRepoDependents(ctx, spec.RepoName)
	if err != nil || len(dependents) == 0 {
		return nil
	}
	wantSlug := strings.TrimSpace(spec.Slug)
	var out []views.SpecConsumerRepo
	for _, d := range dependents {
		if !strings.EqualFold(strings.TrimSpace(d.ContractSlug), wantSlug) {
			continue
		}
		pinnedShort := d.PinnedSHA256
		if len(pinnedShort) > 12 {
			pinnedShort = pinnedShort[:12]
		}
		out = append(out, views.SpecConsumerRepo{
			ConsumerRepoID: d.ConsumerRepoID,
			PinnedShort:    pinnedShort,
			Drifted:        d.Drifted,
			ArchURL:        CanonicalRepoArchitectureURLForRepo(d.ConsumerRepoID, registeredRepos),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ConsumerRepoID < out[j].ConsumerRepoID
	})
	return out
}

func handleGetCanonicalSpecHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, project, repoSlug, repoID, slug string, requestedRev int64) {
	ctx := req.Context()
	spec, err := deps.Repo.GetSpecByRepoSlug(ctx, repoID, slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	_, accessible, aErr := isSpecAccessible(ctx, deps.Repo, spec)
	if aErr != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if !accessible {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
		return
	}
	var revRec *store.SpecRevisionRecord
	if requestedRev > 0 {
		rr, rErr := deps.Repo.GetSpecRevision(ctx, spec.ID, requestedRev)
		if rErr != nil {
			if errors.Is(rErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		revRec = rr
	}
	scopedReq := req.WithContext(withResolvedRouteScope(ctx, resolvedRouteScope{
		Mode:      routeScopeExplicit,
		ProjectID: project,
		RepoSlug:  repoSlug,
		RepoID:    repoID,
		ActiveVal: repoID,
	}))
	renderSpecDetailHTML(w, scopedReq, deps, res, spec, revRec, project, repoSlug)
}

func handleGetSpecHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	slug, ok := parseSpecSlugParam(req)
	if !ok {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор спецификации.")
		return
	}

	ctx := req.Context()
	// Legacy explicit ?repo= query parameter (never ctx_repo cookie!).
	if req.URL != nil && req.URL.Query().Has("repo") {
		explicitRepo := normalizeRepoFilter(req.URL.Query().Get("repo"))
		spec, sErr := deps.Repo.GetSpecByRepoSlug(ctx, explicitRepo, slug)
		if sErr != nil {
			if errors.Is(sErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		_, accessible, aErr := isSpecAccessible(ctx, deps.Repo, spec)
		if aErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if !accessible {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		if specRepoRef(spec) != "" {
			if canon, cErr := resolveSpecCanonicalURL(ctx, deps.Repo, spec); cErr == nil && canon != "" {
				writeCanonicalRedirect(w, req, canon, "repo")
				return
			}
		}
		renderSpecDetailHTML(w, req, deps, res, spec, nil, "", "")
		return
	}

	allSpecs, err := deps.Repo.ListAllSpecs(ctx)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	var idMatch *store.SpecRecord
	var slugMatches []store.SpecRecord
	for i := range allSpecs {
		item := allSpecs[i]
		if item.ID != slug && item.Slug != slug {
			continue
		}
		_, accessible, aErr := isSpecAccessible(ctx, deps.Repo, &item)
		if aErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if !accessible {
			continue
		}
		if item.ID == slug && idMatch == nil {
			cp := item
			idMatch = &cp
		}
		if item.Slug == slug {
			slugMatches = append(slugMatches, item)
		}
	}

	if idMatch != nil {
		if canon, cErr := resolveSpecCanonicalURL(ctx, deps.Repo, idMatch); cErr == nil && canon != "" {
			writeCanonicalRedirect(w, req, canon, "repo")
			return
		}
		if full, fErr := deps.Repo.GetSpecByRepoSlug(ctx, idMatch.RepoName, idMatch.Slug); fErr == nil {
			renderSpecDetailHTML(w, req, deps, res, full, nil, "", "")
			return
		}
	}

	switch len(slugMatches) {
	case 0:
		renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
		return
	case 1:
		m := slugMatches[0]
		full, fErr := deps.Repo.GetSpecByRepoSlug(ctx, m.RepoName, m.Slug)
		if fErr != nil {
			if errors.Is(fErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		_, accessible, aErr := isSpecAccessible(ctx, deps.Repo, full)
		if aErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if !accessible {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		if specRepoRef(full) == "" {
			renderSpecDetailHTML(w, req, deps, res, full, nil, "", "")
			return
		}
		if canon, cErr := resolveSpecCanonicalURL(ctx, deps.Repo, full); cErr == nil && canon != "" {
			writeCanonicalRedirect(w, req, canon, "repo")
			return
		}
		renderSpecDetailHTML(w, req, deps, res, full, nil, "", "")
		return
	default:
		candidates := make([]views.DisambiguationCandidate, 0, len(slugMatches))
		for i := range slugMatches {
			m := slugMatches[i]
			canon, cErr := resolveSpecCanonicalURL(ctx, deps.Repo, &m)
			if cErr != nil || canon == "" {
				canon = buildSpecDetailURL(m.Slug, m.RepoName)
			}
			proj := ""
			repoLabel := "Глобальная спецификация"
			if ref := specRepoRef(&m); ref != "" {
				proj, _ = resolveRepoProjectAndSlugForRecord(ctx, deps.Repo, ref, m.ProjectID)
				repoLabel = ref
			}
			candidates = append(candidates, views.DisambiguationCandidate{
				EntityLabel:  "Спецификация",
				ProjectID:    proj,
				RepoLabel:    repoLabel,
				Title:        firstNonEmpty(strings.TrimSpace(m.Title), m.Slug),
				StatusLabel:  specStatusLabel(m.Status),
				Revision:     m.Revision,
				CanonicalURL: canon,
			})
		}
		renderDisambiguation(
			w, req, deps, res,
			"Выберите спецификацию",
			"Спецификация с таким идентификатором найдена в нескольких репозиториях. Выберите нужную версию.",
			slug,
			candidates,
		)
	}
}

func handleGetGlobalSpecRevisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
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

	ctx := req.Context()
	allSpecs, err := deps.Repo.ListAllSpecs(ctx)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	type specRevMatch struct {
		spec store.SpecRecord
		rev  *store.SpecRevisionRecord
	}
	var idMatch *specRevMatch
	var slugMatches []specRevMatch
	for i := range allSpecs {
		item := allSpecs[i]
		if item.ID != slug && item.Slug != slug {
			continue
		}
		_, accessible, aErr := isSpecAccessible(ctx, deps.Repo, &item)
		if aErr != nil {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if !accessible {
			continue
		}
		revRec, rErr := deps.Repo.GetSpecRevision(ctx, item.ID, revNum)
		if rErr != nil {
			if errors.Is(rErr, store.ErrNotFound) {
				continue
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if item.ID == slug && idMatch == nil {
			idMatch = &specRevMatch{spec: item, rev: revRec}
		}
		if item.Slug == slug {
			slugMatches = append(slugMatches, specRevMatch{spec: item, rev: revRec})
		}
	}

	if idMatch != nil {
		if canon, cErr := resolveSpecRevisionCanonicalURL(ctx, deps.Repo, &idMatch.spec, revNum); cErr == nil && canon != "" {
			writeCanonicalRedirect(w, req, canon, "repo")
			return
		}
	}

	switch len(slugMatches) {
	case 0:
		renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
		return
	case 1:
		m := slugMatches[0]
		if specRepoRef(&m.spec) == "" {
			full, fErr := deps.Repo.GetSpecByRepoSlug(ctx, m.spec.RepoName, m.spec.Slug)
			if fErr != nil {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
				return
			}
			renderSpecDetailHTML(w, req, deps, res, full, m.rev, "", "")
			return
		}
		if canon, cErr := resolveSpecRevisionCanonicalURL(ctx, deps.Repo, &m.spec, revNum); cErr == nil && canon != "" {
			writeCanonicalRedirect(w, req, canon, "repo")
			return
		}
		renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
		return
	default:
		candidates := make([]views.DisambiguationCandidate, 0, len(slugMatches))
		for _, m := range slugMatches {
			canon, cErr := resolveSpecRevisionCanonicalURL(ctx, deps.Repo, &m.spec, revNum)
			if cErr != nil || canon == "" {
				continue
			}
			proj := ""
			repoLabel := "Глобальная спецификация"
			if ref := specRepoRef(&m.spec); ref != "" {
				proj, _ = resolveRepoProjectAndSlugForRecord(ctx, deps.Repo, ref, m.spec.ProjectID)
				repoLabel = ref
			}
			candidates = append(candidates, views.DisambiguationCandidate{
				EntityLabel:  "Спецификация",
				ProjectID:    proj,
				RepoLabel:    repoLabel,
				Title:        firstNonEmpty(strings.TrimSpace(m.spec.Title), m.spec.Slug),
				StatusLabel:  specStatusLabel(m.rev.Status),
				Revision:     m.rev.Revision,
				CanonicalURL: canon,
			})
		}
		if len(candidates) == 0 {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Ревизия спецификации не найдена или недоступна.")
			return
		}
		renderDisambiguation(
			w, req, deps, res,
			"Выберите ревизию спецификации",
			"Найдено несколько доступных спецификаций с таким идентификатором и ревизией.",
			fmt.Sprintf("%s (rev %d)", slug, revNum),
			candidates,
		)
	}
}

func renderSpecDetailHTML(
	w http.ResponseWriter,
	req *http.Request,
	deps Dependencies,
	res *authResult,
	spec *store.SpecRecord,
	revRec *store.SpecRevisionRecord,
	project string,
	repoSlug string,
) {
	ctx := req.Context()
	mat, accessible, aErr := isSpecAccessible(ctx, deps.Repo, spec)
	if aErr != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if !accessible {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
		return
	}

	isPinned := revRec != nil
	bodyText := spec.BodyText
	displayStatus := spec.Status
	displayRevision := spec.Revision
	displaySHA := spec.CurrentSHA256
	displayApprovedBy := spec.ApprovedBy
	displayUpdatedAt := spec.UpdatedAt
	var specAbstractL0, specOverviewL1 string

	if isPinned {
		bodyText = revRec.BodyMarkdown
		displayStatus = revRec.Status
		displayRevision = revRec.Revision
		displaySHA = revRec.ContentSHA256
		displayApprovedBy = revRec.ApprovedBy
		displayUpdatedAt = revRec.CreatedAt
	} else if mat != nil {
		if strings.TrimSpace(bodyText) == "" {
			bodyText = mat.BodyText
		}
		specAbstractL0 = strings.TrimSpace(mat.AbstractL0)
		specOverviewL1 = strings.TrimSpace(mat.OverviewL1)
	}
	registeredRepos, _ := deps.Repo.ListRepositories(ctx)
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = spec.Slug
	}
	if specAbstractL0 == "" || specOverviewL1 == "" {
		detL0, detL1 := store.ExtractDeterministicTiers(title, bodyText, nil)
		if specAbstractL0 == "" {
			specAbstractL0 = detL0
		}
		if specOverviewL1 == "" {
			specOverviewL1 = detL1
		}
	}
	overviewHTML, _, _ := renderEditorialMarkdown(specOverviewL1)
	var relatedDecisions []views.RelatedDecisionItem
	if approvedProps, pErr := deps.Repo.ListProposals(ctx, contracts.ProposalApproved); pErr == nil {
		for _, pr := range approvedProps {
			if pr.SpecID != spec.ID {
				continue
			}
			l0, _ := store.ExtractDeterministicTiers(pr.Title, pr.BodyText, nil)
			relatedDecisions = append(relatedDecisions, views.RelatedDecisionItem{
				Title:      pr.Title,
				VikingURI:  "viking://resources/team/decisions/" + pr.ID + ".md",
				ShortSHA:   shortSHA(pr.BlobSHA256),
				AbstractL0: l0,
			})
		}
	}
	renderBody := stripDuplicateLeadingH1(bodyText, title)
	bodyHTML, toc, err := renderEditorialMarkdown(renderBody)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	repoRef := specRepoRef(spec)
	if repoRef != "" && (project == "" || repoSlug == "") {
		project, repoSlug = resolveRepoProjectAndSlugForRecord(ctx, deps.Repo, repoRef, spec.ProjectID)
	}

	latestSpecURL := buildSpecDetailURL(spec.Slug, spec.RepoName)
	if u, uErr := contracts.URLSpec(project, repoSlug, spec.Slug); uErr == nil {
		latestSpecURL = u
	}
	pinnedRevisionURL := ""
	if displayRevision >= 1 {
		if u, uErr := contracts.URLSpecRevision(project, repoSlug, spec.Slug, displayRevision); uErr == nil {
			pinnedRevisionURL = u
		}
	}
	canonicalPath := latestSpecURL
	if isPinned && pinnedRevisionURL != "" {
		canonicalPath = pinnedRevisionURL
	}
	repoSpecsURL := ""
	backToSpecsURL := buildSpecsURL("all", "", spec.RepoName)
	if project != "" && repoSlug != "" {
		if u, uErr := contracts.URLRepoSpecs(project, repoSlug); uErr == nil {
			repoSpecsURL = u
			backToSpecsURL = u
		}
	}

	var revisionLinks []views.SpecRevisionLink
	if revs, rErr := deps.Repo.ListSpecRevisions(ctx, spec.ID); rErr == nil && len(revs) > 0 {
		revisionLinks = make([]views.SpecRevisionLink, 0, len(revs))
		for _, r := range revs {
			revURL, uErr := contracts.URLSpecRevision(project, repoSlug, spec.Slug, r.Revision)
			if uErr != nil {
				continue
			}
			revisionLinks = append(revisionLinks, views.SpecRevisionLink{
				Revision:    r.Revision,
				StatusLabel: specStatusLabel(r.Status),
				URLPath:     revURL,
				IsCurrent:   isPinned && r.Revision == displayRevision,
			})
		}
	}

	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	isHistorical := isPinned && displayRevision < spec.Revision
	canOpenDecision := !isHistorical && displayStatus != contracts.SpecApproved && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	shell := buildNavShellForRequest(ctx, deps.Repo, res, req)
	shell.BreadcrumbTitle = spec.Slug
	shell.BreadcrumbSubtitle = title
	shell.BreadcrumbStatus = specStatusLabel(displayStatus)
	if displayStatus == contracts.SpecApproved {
		shell.BreadcrumbTone = "ok"
	} else {
		shell.BreadcrumbTone = "warn"
	}
	repoArchURL := ""
	if strings.TrimSpace(spec.RepoName) != "" {
		repoArchURL = CanonicalRepoArchitectureURLForRepo(spec.RepoName, registeredRepos)
	}
	linkedContainers, linkedComponents := buildSpecArchLinks(spec, registeredRepos)
	consumerRepos := loadSpecConsumerRepos(ctx, deps.Repo, spec, registeredRepos)
	relevantADRs := loadSpecRelevantADRs(ctx, deps.Repo, spec, registeredRepos, linkedContainers, linkedComponents)
	var requestedRev int64
	if isPinned {
		requestedRev = displayRevision
	}

	renderTempl(w, ctx, http.StatusOK, views.SpecDetailPage(views.SpecDetailPageData{
		Shell:                toViewNavShell(shell),
		TOC:                  toc,
		SpecID:               spec.ID,
		SpecKind:             spec.SpecKind,
		Slug:                 spec.Slug,
		ProjectID:            project,
		RepoSlug:             repoSlug,
		RepoName:             spec.RepoName,
		RepoSpecsURL:         repoSpecsURL,
		RepoArchURL:          repoArchURL,
		BackToSpecsURL:       backToSpecsURL,
		Title:                title,
		Status:               string(displayStatus),
		StatusLabel:          specStatusLabel(displayStatus),
		Revision:             displayRevision,
		LatestRevision:       spec.Revision,
		RequestedRevision:    requestedRev,
		IsPinnedRevision:     isPinned,
		IsHistoricalRevision: isHistorical,
		LatestSpecURL:        latestSpecURL,
		LatestCanonicalPath:  latestSpecURL,
		PinnedRevisionURL:    pinnedRevisionURL,
		Revisions:            revisionLinks,
		CurrentSHA256:        displaySHA,
		ShortSHA:             shortSHA(displaySHA),
		ApprovedBy:           displayApprovedBy,
		ApprovedSHA256:       spec.ApprovedSHA256,
		UpdatedAt:            displayUpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		BodyHTML:             string(bodyHTML),
		AbstractL0:           specAbstractL0,
		OverviewHTML:         string(overviewHTML),
		LinkedContainers:     linkedContainers,
		LinkedComponents:     linkedComponents,
		ConsumerRepos:        consumerRepos,
		RelevantADRs:         relevantADRs,
		RelatedDecisions:     relatedDecisions,
		CanOpenDecision:      canOpenDecision,
		CanonicalPath:        canonicalPath,
		OpenDecisionPath:     "/specs/" + url.PathEscape(spec.Slug) + "/open-decision",
		CSRFToken:            csrf,
	}, uiAssets.viewPaths()))
}

// stripDuplicateLeadingH1 убирает первый содержательный Markdown-блок H1 при рендеринге /specs/{slug},
// если его видимый текст совпадает с заголовком страницы (не изменяя исходный документ в хранилище).
func stripDuplicateLeadingH1(body, title string) string {
	want := strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if want == "" || strings.TrimSpace(body) == "" {
		return body
	}
	work := strings.TrimPrefix(body, "\uFEFF")
	work = strings.ReplaceAll(work, "\r\n", "\n")
	src := []byte(work)
	doc := safeMarkdown.Parser().Parse(text.NewReader(src))
	first := doc.FirstChild()
	if first == nil {
		return body
	}
	h, ok := first.(*ast.Heading)
	if !ok || h.Level != 1 {
		return body
	}
	var textBuf strings.Builder
	_ = ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Text:
			textBuf.Write(node.Segment.Value(src))
			if node.SoftLineBreak() || node.HardLineBreak() {
				textBuf.WriteByte(' ')
			}
		case *ast.String:
			textBuf.Write(node.Value)
		}
		return ast.WalkContinue, nil
	})
	got := strings.Join(strings.Fields(strings.TrimSpace(textBuf.String())), " ")
	if !strings.EqualFold(got, want) {
		return body
	}
	lines := h.Lines()
	if lines.Len() == 0 {
		return body
	}
	end := lines.At(lines.Len() - 1).Stop
	for end < len(src) && src[end] != '\n' {
		end++
	}
	if end < len(src) && src[end] == '\n' {
		end++
	}
	// Если это Setext-заголовок (Title\n===), пропускаем также строку подчеркивания ===.
	if end < len(src) {
		nextEnd := end
		for nextEnd < len(src) && src[nextEnd] != '\n' {
			nextEnd++
		}
		if isSetextH1Underline(string(src[end:nextEnd])) {
			end = nextEnd
			if end < len(src) && src[end] == '\n' {
				end++
			}
		}
	}
	restLines := strings.Split(string(src[end:]), "\n")
	for len(restLines) > 0 && strings.TrimSpace(restLines[0]) == "" {
		restLines = restLines[1:]
	}
	return strings.Join(restLines, "\n")
}

func isSetextH1Underline(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	spaces := 0
	for spaces < len(trimmed) && trimmed[spaces] == ' ' {
		spaces++
	}
	if spaces > 3 || spaces >= len(trimmed) {
		return false
	}
	for i := spaces; i < len(trimmed); i++ {
		if trimmed[i] != '=' {
			return false
		}
	}
	return true
}

func nonEmptyPrefix(prefix, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	return prefix + val
}

func loadSpecRelevantADRs(ctx context.Context, repo store.Repository, spec *store.SpecRecord, registeredRepos []store.RepositoryRecord, containers []views.SpecArchLink, components []views.SpecArchComponentLink) []views.RelatedADRItem {
	if repo == nil || spec == nil {
		return nil
	}
	projectID := strings.TrimSpace(spec.ProjectID)
	if projectID == "" && strings.TrimSpace(spec.RepoName) != "" {
		if p, _, ok := resolveRepoCanonicalSegments(spec.RepoName, registeredRepos); ok {
			projectID = p
		}
	}
	allADRs, err := repo.ListADRs(ctx, contracts.ADRFilter{
		ProjectID: projectID,
		Limit:     100,
	})
	if err != nil || len(allADRs) == 0 {
		return nil
	}
	c2Set := make(map[string]bool, len(containers))
	for _, c := range containers {
		c2Set[strings.ToLower(strings.TrimSpace(c.ID))] = true
	}
	c3Set := make(map[string]bool, len(components))
	for _, c := range components {
		c3Set[strings.ToLower(strings.TrimSpace(c.ID))] = true
	}
	var matched []contracts.ADR
	for _, a := range allADRs {
		if adrMatchesSpec(a, spec.RepoName, spec.Slug, c2Set, c3Set) {
			matched = append(matched, a)
		}
	}
	sortADRsDeterministic(matched)
	out := make([]views.RelatedADRItem, 0, len(matched))
	for _, a := range matched {
		out = append(out, views.RelatedADRItem{
			ID:          a.ID,
			ADRNumber:   formatADRNumber(a.ADRNumber),
			Title:       a.Title,
			Status:      string(a.Status),
			StatusLabel: adrStatusLabel(a.Status),
			URLPath:     "/adrs/" + url.PathEscape(a.ID),
		})
	}
	return out
}

func filterSpecsByProjectScope(allSpecs []store.SpecRecord, repos []store.RepositoryRecord, projectID string) []store.SpecRecord {
	projectID = strings.ToLower(strings.TrimSpace(projectID))
	if projectID == "" {
		return allSpecs
	}
	allowed := make(map[string]struct{})
	for _, r := range repos {
		if strings.EqualFold(strings.TrimSpace(r.ProjectID), projectID) {
			if id := strings.ToLower(strings.TrimSpace(r.RepoID)); id != "" {
				allowed[id] = struct{}{}
			}
		}
	}
	prefix := projectID + "/"
	out := make([]store.SpecRecord, 0, len(allSpecs))
	for _, s := range allSpecs {
		rn := strings.ToLower(strings.TrimSpace(s.RepoName))
		if rn == "" {
			continue
		}
		if _, ok := allowed[rn]; ok || strings.HasPrefix(rn, prefix) || strings.EqualFold(strings.TrimSpace(s.ProjectID), projectID) {
			out = append(out, s)
		}
	}
	return out
}
