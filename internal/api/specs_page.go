package api

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"sort"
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

func buildSpecDetailURL(slug, repo string) string {
	base := "/specs/" + url.PathEscape(slug)
	if r := strings.TrimSpace(repo); r != "" {
		return base + "?repo=" + url.QueryEscape(r)
	}
	return base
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
			URLPath:           buildSpecDetailURL(s.Slug, s.RepoName),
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

func handleGetSpecHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения данных из БД.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	rawSlug := chi.URLParam(req, "slug")
	if req.URL.RawPath != "" {
		unescaped, uErr := url.PathUnescape(rawSlug)
		if uErr != nil {
			renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор спецификации.")
			return
		}
		rawSlug = unescaped
	}
	slug := strings.TrimSpace(rawSlug)
	if slug == "" || len(slug) > 128 || strings.Contains(slug, "/") || strings.Contains(slug, "\\") || strings.Contains(slug, "..") {
		renderErrorPage(w, req, deps, http.StatusBadRequest, "Некорректный идентификатор спецификации.")
		return
	}
	repoFilter := resolveActiveRepo(req)
	var spec *store.SpecRecord
	if repoFilter != "" {
		spec, err = deps.Repo.GetSpecByRepoSlug(req.Context(), repoFilter, slug)
	} else {
		spec, err = deps.Repo.GetSpecBySlug(req.Context(), slug)
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			if repoFilter == "" {
				if specs, lErr := deps.Repo.ListAllSpecs(req.Context()); lErr == nil {
					var slugMatches []store.SpecRecord
					for _, item := range specs {
						if item.ID == slug && strings.TrimSpace(item.Slug) != "" {
							http.Redirect(w, req, buildSpecDetailURL(item.Slug, item.RepoName), http.StatusFound)
							return
						}
						if item.Slug == slug {
							slugMatches = append(slugMatches, item)
						}
					}
					if len(slugMatches) == 1 {
						if found, fErr := deps.Repo.GetSpecByRepoSlug(req.Context(), slugMatches[0].RepoName, slugMatches[0].Slug); fErr == nil {
							spec = found
							err = nil
						}
					}
				}
			}
			if err != nil {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
				return
			}
		} else {
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
	}
	bodyText := spec.BodyText
	// Если спецификация привязана к материалу, всегда проверяем ExposureActive и зону confirmed/team,
	// чтобы отозванный или карантинный материал не отображался через предзаполненный spec.BodyText.
	var specAbstractL0, specOverviewL1 string
	if strings.TrimSpace(spec.SourceMaterialID) != "" {
		mat, mErr := deps.Repo.GetMaterial(req.Context(), spec.SourceMaterialID)
		if mErr != nil {
			if errors.Is(mErr, store.ErrNotFound) {
				renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
				return
			}
			renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
			return
		}
		if mat == nil || mat.Exposure != contracts.ExposureActive || (mat.Zone != contracts.ZoneConfirmed && mat.Zone != contracts.ZoneTeam) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Спецификация не найдена или недоступна.")
			return
		}
		if strings.TrimSpace(bodyText) == "" {
			bodyText = mat.BodyText
		}
		specAbstractL0 = strings.TrimSpace(mat.AbstractL0)
		specOverviewL1 = strings.TrimSpace(mat.OverviewL1)
	}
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
	if approvedProps, pErr := deps.Repo.ListProposals(req.Context(), contracts.ProposalApproved); pErr == nil {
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
	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	canOpenDecision := spec.Status != contracts.SpecApproved && res.AuthMode == "cookie" && res.Session != nil && res.Actor != nil && res.Actor.Role != contracts.RoleViewer
	shell := buildNavShellForRequest(req.Context(), deps.Repo, res, req)
	shell.BreadcrumbTitle = spec.Slug
	shell.BreadcrumbSubtitle = title
	shell.BreadcrumbStatus = specStatusLabel(spec.Status)
	if spec.Status == contracts.SpecApproved {
		shell.BreadcrumbTone = "ok"
	} else {
		shell.BreadcrumbTone = "warn"
	}
	renderTempl(w, req.Context(), http.StatusOK, views.SpecDetailPage(views.SpecDetailPageData{
		Shell:            toViewNavShell(shell),
		TOC:              toc,
		Slug:             spec.Slug,
		RepoName:         spec.RepoName,
		BackToSpecsURL:   buildSpecsURL("all", "", spec.RepoName),
		Title:            title,
		Status:           string(spec.Status),
		StatusLabel:      specStatusLabel(spec.Status),
		Revision:         spec.Revision,
		CurrentSHA256:    spec.CurrentSHA256,
		ShortSHA:         shortSHA(spec.CurrentSHA256),
		ApprovedBy:       spec.ApprovedBy,
		ApprovedSHA256:   spec.ApprovedSHA256,
		UpdatedAt:        spec.UpdatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		BodyHTML:         string(bodyHTML),
		AbstractL0:       specAbstractL0,
		OverviewHTML:     string(overviewHTML),
		RelatedDecisions: relatedDecisions,
		CanOpenDecision:  canOpenDecision,
		CanonicalPath:    buildSpecDetailURL(spec.Slug, spec.RepoName),
		OpenDecisionPath: "/specs/" + url.PathEscape(spec.Slug) + "/open-decision",
		CSRFToken:        csrf,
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
		if _, ok := allowed[rn]; ok || strings.HasPrefix(rn, prefix) {
			out = append(out, s)
		}
	}
	return out
}
