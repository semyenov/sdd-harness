package api

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func buildArchQueryURL(basePath, repoParam, view, stack string, drifted bool, container string) string {
	u, err := url.Parse(basePath)
	if err != nil || u.Path == "" {
		u = &url.URL{Path: "/architecture"}
	}
	q := u.Query()
	if strings.TrimSpace(repoParam) != "" && u.Path == "/architecture" {
		q.Set("repo", strings.TrimSpace(repoParam))
	}
	if strings.TrimSpace(view) != "" {
		q.Set("view", strings.TrimSpace(view))
	}
	if strings.TrimSpace(stack) != "" {
		q.Set("stack", strings.TrimSpace(stack))
	}
	if drifted {
		q.Set("drifted", "1")
	}
	if strings.TrimSpace(container) != "" {
		q.Set("container", strings.TrimSpace(container))
	}
	u.RawQuery = q.Encode()
	return u.RequestURI()
}

func registerArchitecturePageRoutes(r chi.Router, deps Dependencies) {
	r.Get("/architecture", func(w http.ResponseWriter, req *http.Request) {
		handleGetArchitectureHTML(w, req, deps)
	})
}

func handleGetArchitectureHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	ctx := req.Context()
	res, err := authenticateHTTPRequest(ctx, deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, ctx)
		return
	}
	requestedRepo := resolveActiveRepo(req)
	basePath := "/architecture"
	if rs, ok := resolvedRouteScopeFromCtx(ctx); ok && rs.Mode == routeScopeExplicit {
		if rs.RepoSlug != "" && rs.ProjectID != "" {
			if p, uErr := contracts.URLRepoArchitecture(rs.ProjectID, rs.RepoSlug); uErr == nil {
				basePath = p
			}
		} else if rs.ProjectID != "" {
			if p, uErr := contracts.URLProjectArchitecture(rs.ProjectID); uErr == nil {
				basePath = p
			}
		}
	}
	renderArchitecturePage(w, req, deps, res, requestedRepo, basePath)
}

func renderArchitecturePage(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, requestedRepo, basePath string) {
	ctx := req.Context()
	stackFilter := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("stack")))
	driftedOnly := req.URL.Query().Get("drifted") == "1" || strings.EqualFold(req.URL.Query().Get("drifted"), "true")
	requestedView := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("view")))
	containerFilter := strings.TrimSpace(req.URL.Query().Get("container"))

	repoQueryParam := ""
	if basePath == "/architecture" {
		repoQueryParam = requestedRepo
	}

	allRepos, err := deps.Repo.ListRepositories(ctx)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	stackCounts := make(map[string]int)
	var filteredNodes []store.RepositoryRecord
	var filteredEdges []store.RepoDependency
	var cards []views.ArchRepoCard
	usedByMap := make(map[string][]views.ArchRepoDep)
	totalEdges := 0
	driftedEdges := 0

	allDeps, err := deps.Repo.ListAllRepoDependencies(ctx)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	allDepsByRepo := make(map[string][]store.RepoDependency, len(allRepos))
	for _, d := range allDeps {
		allDepsByRepo[d.ConsumerRepoID] = append(allDepsByRepo[d.ConsumerRepoID], d)
		usedByMap[d.ProviderRepoID] = append(usedByMap[d.ProviderRepoID], views.ArchRepoDep{
			ProviderRepoID: d.ConsumerRepoID,
			ContractSlug:   d.ContractSlug,
			ContractURL:    CanonicalSpecURLForRepo(d.ProviderRepoID, d.ContractSlug, allRepos),
			Drifted:        d.Drifted,
		})
	}

	scopedRepoIDs := map[string]bool{}
	if requestedRepo != "" {
		scope := parseActiveScope(requestedRepo)
		if scope.Kind == "project" {
			repoResolver := newRepoScopeResolver(ctx, deps.Repo)
			for _, repo := range allRepos {
				if repoResolver.repoMatchesProject(repo.RepoID, scope.Value) {
					scopedRepoIDs[repo.RepoID] = true
				}
			}
		} else {
			scopedRepoIDs[requestedRepo] = true
			for _, d := range allDepsByRepo[requestedRepo] {
				if p := strings.TrimSpace(d.ProviderRepoID); p != "" {
					scopedRepoIDs[p] = true
				}
			}
			for _, u := range usedByMap[requestedRepo] {
				if c := strings.TrimSpace(u.ProviderRepoID); c != "" {
					scopedRepoIDs[c] = true
				}
			}
		}
	}

	buildFilterURL := func(stack string, drifted bool) string {
		return buildArchQueryURL(basePath, repoQueryParam, requestedView, stack, drifted, containerFilter)
	}

	scopedTotalRepos := 0
	repoOptions := make([]views.ArchRepoOption, 0, len(allRepos))
	for _, repo := range allRepos {
		label := repo.DisplayName
		if label == "" {
			label = repo.RepoID
		}
		repoOptions = append(repoOptions, views.ArchRepoOption{
			RepoID: repo.RepoID,
			Label:  label,
			URL:    CanonicalRepoArchitectureURLForRepo(repo.RepoID, allRepos),
		})
		if requestedRepo != "" && !scopedRepoIDs[repo.RepoID] {
			continue
		}
		scopedTotalRepos++
		if repo.Stack != "" {
			stackCounts[strings.ToLower(repo.Stack)]++
		}
		depsList := allDepsByRepo[repo.RepoID]
		repoDrifted := 0
		var depViews []views.ArchRepoDep
		for _, d := range depsList {
			if requestedRepo != "" && (!scopedRepoIDs[d.ConsumerRepoID] || !scopedRepoIDs[d.ProviderRepoID]) {
				continue
			}
			totalEdges++
			if d.Drifted {
				driftedEdges++
				repoDrifted++
			}
			pinnedShort := d.PinnedSHA256
			if len(pinnedShort) > 12 {
				pinnedShort = pinnedShort[:12]
			}
			depViews = append(depViews, views.ArchRepoDep{
				ProviderRepoID: d.ProviderRepoID,
				ContractSlug:   d.ContractSlug,
				ContractURL:    CanonicalSpecURLForRepo(d.ProviderRepoID, d.ContractSlug, allRepos),
				PinnedShort:    pinnedShort,
				Drifted:        d.Drifted,
			})
		}
		if stackFilter != "" && strings.ToLower(repo.Stack) != stackFilter {
			continue
		}
		if driftedOnly && repoDrifted == 0 {
			continue
		}
		filteredNodes = append(filteredNodes, repo)
		if requestedRepo == "" {
			filteredEdges = append(filteredEdges, depsList...)
		} else {
			for _, d := range depsList {
				if scopedRepoIDs[d.ConsumerRepoID] && scopedRepoIDs[d.ProviderRepoID] {
					filteredEdges = append(filteredEdges, d)
				}
			}
		}
		shaShort := repo.ArchitectureSHA256
		if len(shaShort) > 12 {
			shaShort = shaShort[:12]
		}
		displayName := repo.DisplayName
		if displayName == "" {
			displayName = repo.RepoID
		}
		cards = append(cards, views.ArchRepoCard{
			RepoID:        repo.RepoID,
			DisplayName:   displayName,
			DefaultBranch: repo.DefaultBranch,
			Kind:          repo.Kind,
			Stack:         repo.Stack,
			ArchSHAShort:  shaShort,
			ArchURL:       CanonicalRepoArchitectureURLForRepo(repo.RepoID, allRepos),
			SpecsURL:      "/specs?repo=" + url.QueryEscape(repo.RepoID),
			Dependencies:  depViews,
			UsedBy:        usedByMap[repo.RepoID],
			DriftedCount:  repoDrifted,
		})
	}

	stacks := make([]views.ArchStackTab, 0, len(stackCounts))
	for s, cnt := range stackCounts {
		stacks = append(stacks, views.ArchStackTab{
			Name:  s,
			Count: cnt,
			URL:   buildFilterURL(s, false),
		})
	}
	sort.Slice(stacks, func(i, j int) bool {
		return stacks[i].Name < stacks[j].Name
	})

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}

	var focusRepo *store.RepositoryRecord
	var focusManifest *archManifestDTO
	for i := range filteredNodes {
		m := parseArchManifestDTO(filteredNodes[i].ArchitectureJSON)
		if requestedRepo != "" && filteredNodes[i].RepoID == requestedRepo {
			focusRepo = &filteredNodes[i]
			focusManifest = m
			break
		}
		if focusRepo == nil && (manifestHasC2(m) || manifestHasC3(m)) {
			focusRepo = &filteredNodes[i]
			focusManifest = m
		}
	}

	hasC2 := manifestHasC2(focusManifest)
	hasC3 := manifestHasC3(focusManifest)
	focusBaseURL := basePath
	focusRepoParam := repoQueryParam
	if focusRepo != nil {
		focusBaseURL = CanonicalRepoArchitectureURLForRepo(focusRepo.RepoID, allRepos)
		focusRepoParam = ""
		if focusBaseURL == "/architecture" {
			focusRepoParam = focusRepo.RepoID
		}
	}

	var containerFilters []views.ArchContainerFilter
	if focusManifest != nil && len(focusManifest.Containers) > 0 {
		containerFilters = make([]views.ArchContainerFilter, 0, len(focusManifest.Containers))
		for _, c := range focusManifest.Containers {
			cid := strings.TrimSpace(c.ID)
			if cid == "" {
				continue
			}
			containerFilters = append(containerFilters, views.ArchContainerFilter{
				ID:     cid,
				URL:    buildArchQueryURL(focusBaseURL, focusRepoParam, "c3", stackFilter, driftedOnly, cid) + "#c3-components",
				Active: strings.EqualFold(containerFilter, cid),
			})
		}
	}
	clearContainerURL := buildArchQueryURL(focusBaseURL, focusRepoParam, "c3", stackFilter, driftedOnly, "") + "#c3-components"

	var c3Components []views.ArchC3Component
	if hasC3 {
		unassignedConsumers := computeUnassignedComponentContainers(focusManifest)
		c3Components = make([]views.ArchC3Component, 0, len(focusManifest.Components))
		for _, comp := range focusManifest.Components {
			cid := strings.TrimSpace(comp.ContainerID)
			if containerFilter != "" && !strings.EqualFold(cid, containerFilter) {
				continue
			}
			var containerURL string
			if cid != "" {
				containerURL = buildArchQueryURL(focusBaseURL, focusRepoParam, "c3", stackFilter, driftedOnly, cid) + "#c3-components"
			}
			var usedByContainers []views.ArchContainerFilter
			if cid == "" {
				for _, consumerCID := range unassignedConsumers[comp.ID] {
					usedByContainers = append(usedByContainers, views.ArchContainerFilter{
						ID:     consumerCID,
						URL:    buildArchQueryURL(focusBaseURL, focusRepoParam, "c3", stackFilter, driftedOnly, consumerCID) + "#c3-components",
						Active: strings.EqualFold(containerFilter, consumerCID),
					})
				}
			}
			var specLinks []views.ArchSpecLink
			if len(comp.Specs) > 0 {
				sortedSpecs := append([]string(nil), comp.Specs...)
				sort.Strings(sortedSpecs)
				seenSpec := make(map[string]struct{}, len(sortedSpecs))
				for _, rawSlug := range sortedSpecs {
					slug := strings.TrimSpace(rawSlug)
					if slug == "" {
						continue
					}
					if _, dup := seenSpec[slug]; dup {
						continue
					}
					seenSpec[slug] = struct{}{}
					specRepoID := ""
					if focusRepo != nil {
						specRepoID = focusRepo.RepoID
					}
					specLinks = append(specLinks, views.ArchSpecLink{
						Slug: slug,
						URL:  CanonicalSpecURLForRepo(specRepoID, slug, allRepos),
					})
				}
			}
			c3Components = append(c3Components, views.ArchC3Component{
				ID:               comp.ID,
				ContainerID:      cid,
				ContainerURL:     containerURL,
				UsedByContainers: usedByContainers,
				Description:      comp.Description,
				Packages:         comp.Packages,
				Specs:            specLinks,
				AllowedImports:   comp.AllowedImports,
				StdlibOnly:       comp.StdlibOnly,
			})
		}
	}

	diagramView := "landscape"
	switch requestedView {
	case "c2":
		if hasC2 {
			diagramView = "c2"
		}
	case "c3":
		if hasC3 {
			diagramView = "c3"
		}
	case "landscape":
		diagramView = "landscape"
	default:
		if containerFilter != "" && hasC3 {
			diagramView = "c3"
		} else if len(filteredNodes) == 1 && hasC2 {
			diagramView = "c2"
		}
	}

	diagramTitle := "Граф сервисов и контрактов"
	if focusRepo != nil {
		focusName := focusRepo.DisplayName
		if focusName == "" {
			focusName = focusRepo.RepoID
		}
		switch diagramView {
		case "c2":
			diagramTitle = "Система и контейнеры (C1/C2) — " + focusName
		case "c3":
			if containerFilter != "" {
				diagramTitle = fmt.Sprintf("Компоненты контейнера %s (C3) — %s", containerFilter, focusName)
			} else {
				diagramTitle = "Компоненты и зависимости (C3) — " + focusName
			}
		}
	}

	var diagramSVG template.HTML
	if len(filteredNodes) > 0 {
		diagramSVG = renderArchitectureSVG(diagramView, filteredNodes, filteredEdges, focusRepo, focusManifest, allRepos, containerFilter)
	}

	buildViewURL := func(view string) string {
		cf := ""
		if view == "c3" {
			cf = containerFilter
		}
		return buildArchQueryURL(basePath, repoQueryParam, view, stackFilter, driftedOnly, cf)
	}

	sort.Slice(repoOptions, func(i, j int) bool {
		return repoOptions[i].RepoID < repoOptions[j].RepoID
	})
	specsURL := "/specs"
	if requestedRepo != "" {
		specsURL = "/specs?repo=" + url.QueryEscape(requestedRepo)
	}

	allADRs, _ := deps.Repo.ListADRs(ctx, contracts.ADRFilter{Limit: 200})
	sortADRsDeterministic(allADRs)
	toRelatedADR := func(a contracts.ADR) views.RelatedADRItem {
		return views.RelatedADRItem{
			ID:          a.ID,
			ADRNumber:   formatADRNumber(a.ADRNumber),
			Title:       a.Title,
			Status:      string(a.Status),
			StatusLabel: adrStatusLabel(a.Status),
			URLPath:     "/adrs/" + url.PathEscape(a.ID),
		}
	}

	scopedRepoSet := make(map[string]bool, len(cards))
	for i := range cards {
		scopedRepoSet[cards[i].RepoID] = true
		var repoADRs []views.RelatedADRItem
		for _, a := range allADRs {
			if adrMatchesRepo(a, cards[i].RepoID) {
				repoADRs = append(repoADRs, toRelatedADR(a))
			}
		}
		cards[i].ADRs = repoADRs
	}

	if focusRepo != nil && len(c3Components) > 0 {
		for i := range c3Components {
			var compADRs []views.RelatedADRItem
			for _, a := range allADRs {
				if adrMatchesC3Component(a, focusRepo.RepoID, c3Components[i].ID) {
					compADRs = append(compADRs, toRelatedADR(a))
				}
			}
			c3Components[i].ADRs = compADRs
		}
	}

	var relevantADRs []views.RelatedADRItem
	seenArchADR := make(map[string]bool)
	for _, a := range allADRs {
		if seenArchADR[a.ID] {
			continue
		}
		matched := false
		for repoID := range scopedRepoSet {
			if adrMatchesRepo(a, repoID) {
				matched = true
				break
			}
		}
		if matched {
			seenArchADR[a.ID] = true
			relevantADRs = append(relevantADRs, toRelatedADR(a))
		}
	}

	w.Header().Set("Content-Security-Policy", actionPageCSP)
	w.Header().Set("Cache-Control", "no-store")
	renderTempl(w, ctx, http.StatusOK, views.ArchitecturePage(views.ArchitecturePageData{
		Shell:             toViewNavShell(buildNavShellForRequest(ctx, deps.Repo, res, req)),
		ActorID:           res.Actor.ID,
		ActorName:         actorName,
		RepoFilter:        requestedRepo,
		RepoOptions:       repoOptions,
		SpecsURL:          specsURL,
		AllFilterURL:      buildFilterURL("", false),
		DriftedFilterURL:  buildFilterURL("", true),
		StackFilter:       stackFilter,
		DriftedOnly:       driftedOnly,
		ContainerFilter:   containerFilter,
		ClearContainerURL: clearContainerURL,
		ContainerFilters:  containerFilters,
		TotalRepos:        scopedTotalRepos,
		TotalEdges:        totalEdges,
		DriftedEdges:      driftedEdges,
		Stacks:            stacks,
		Repos:             cards,
		Mermaid:           renderArchitecturePageMermaid(filteredNodes, filteredEdges),
		DiagramView:       diagramView,
		DiagramTitle:      diagramTitle,
		DiagramSVG:        string(diagramSVG),
		HasC2View:         hasC2,
		HasC3View:         hasC3,
		C3Components:      c3Components,
		RelevantADRs:      relevantADRs,
		ViewC2URL:         buildViewURL("c2"),
		ViewC3URL:         buildViewURL("c3"),
		ViewLandscapeURL:  buildViewURL("landscape"),
	}, uiAssets.viewPaths()))
}

func renderArchitecturePageMermaid(repos []store.RepositoryRecord, edges []store.RepoDependency) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	nodeID := func(repoID string) string {
		var sb strings.Builder
		for _, r := range repoID {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				sb.WriteRune(r)
			} else {
				sb.WriteRune('_')
			}
		}
		if sb.Len() == 0 {
			return "repo"
		}
		return "r_" + sb.String()
	}
	for _, r := range repos {
		label := r.RepoID
		if r.Stack != "" {
			label = fmt.Sprintf("%s (%s)", r.RepoID, r.Stack)
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", nodeID(r.RepoID), strings.ReplaceAll(label, `"`, `'`))
	}
	for _, e := range edges {
		slug := strings.ReplaceAll(e.ContractSlug, `"`, `'`)
		if e.Drifted {
			fmt.Fprintf(&b, "  %s -. \"DRIFT: %s\" .-> %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		} else {
			fmt.Fprintf(&b, "  %s -->|\"%s\"| %s\n", nodeID(e.ConsumerRepoID), slug, nodeID(e.ProviderRepoID))
		}
	}
	return b.String()
}
