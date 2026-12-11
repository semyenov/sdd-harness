package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/web"
	"gopkg.in/yaml.v3"
)

func formatADRNumber(n *int) string {
	if n == nil || *n <= 0 {
		return ""
	}
	return strconv.Itoa(*n)
}

func adrStatusLabel(status contracts.ADRStatus) string {
	switch status {
	case contracts.ADRStatusAccepted:
		return "Принят"
	case contracts.ADRStatusAmended:
		return "Дополнен"
	case contracts.ADRStatusProposed:
		return "Предложен"
	case contracts.ADRStatusDraft:
		return "Черновик"
	case contracts.ADRStatusSuperseded:
		return "Заменён"
	case contracts.ADRStatusDeprecated:
		return "Устарел"
	case contracts.ADRStatusRejected:
		return "Отклонён"
	default:
		return string(status)
	}
}

// adrMarkdownForDisplay omits MADR metadata already shown in the passport.
func adrMarkdownForDisplay(src string) string {
	body := strings.TrimPrefix(strings.ReplaceAll(src, "\r\n", "\n"), "\uFEFF")
	rest, opened := strings.CutPrefix(body, "---\n")
	if !opened {
		return body
	}
	offset := 0
	for line := range strings.SplitSeq(rest, "\n") {
		next := min(offset+len(line)+1, len(rest))
		if strings.TrimRight(line, " \t") == "---" {
			var metadata map[string]yaml.Node
			if err := yaml.Unmarshal([]byte(rest[:offset]), &metadata); err == nil && len(metadata) > 0 {
				return rest[next:]
			}
			break
		}
		offset = next
	}
	return body
}

var adrNumberedHeading = regexp.MustCompile(`(?i)^ADR[-_ ]?([0-9]+)(?: *: *| +)(.+)$`)

func matchesADRTitle(heading, title string, number *int) bool {
	if strings.EqualFold(heading, title) {
		return true
	}
	if number == nil {
		return false
	}
	parts := adrNumberedHeading.FindStringSubmatch(heading)
	if parts == nil {
		return false
	}
	headingNumber, err := strconv.Atoi(parts[1])
	return err == nil && headingNumber == *number && strings.EqualFold(parts[2], title)
}

func registerADRUIRoutes(r chi.Router, deps Dependencies) {
	registerTaskContinuityUIRoutes(r, deps)

	r.Get("/adrs", func(w http.ResponseWriter, req *http.Request) {
		handleGetADRsHTML(w, req, deps)
	})

	r.Get("/adrs/{id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetLegacyADRDetailHTML(w, req, deps)
	})
}

func handleGetADRsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	q := req.URL.Query()
	filter := contracts.ADRFilter{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		Scope:     contracts.ADRScope(strings.TrimSpace(q.Get("scope"))),
		RepoName:  strings.TrimSpace(q.Get("repo_name")),
		Status:    contracts.ADRStatus(strings.TrimSpace(q.Get("status"))),
		TicketKey: strings.TrimSpace(q.Get("ticket_key")),
		C4Ref:     strings.TrimSpace(q.Get("c4_ref")),
		Query:     strings.TrimSpace(q.Get("q")),
	}
	if routeScope, ok := resolvedRouteScopeFromCtx(req.Context()); ok && routeScope.Mode == routeScopeExplicit {
		filter.ProjectID = routeScope.ProjectID
		filter.RepoName = routeScope.RepoID
	} else if filter.ProjectID == "" && filter.RepoName == "" {
		scope := parseActiveScope(resolveActiveRepo(req))
		switch scope.Kind {
		case "project":
			filter.ProjectID = scope.Value
		case "repo":
			filter.RepoName = scope.Value
		}
	}
	items, err := deps.Repo.ListADRs(req.Context(), filter)
	if err != nil {
		http.Error(w, "failed to load ADRs", http.StatusInternalServerError)
		return
	}
	viewItems := make([]views.ADRListItem, 0, len(items))
	acceptedCount, draftCount := 0, 0
	for _, a := range items {
		switch a.Status {
		case contracts.ADRStatusAccepted, contracts.ADRStatusAmended:
			acceptedCount++
		case contracts.ADRStatusDraft, contracts.ADRStatusProposed:
			draftCount++
		}
		itemURL := "/adrs/" + a.ID
		if routeScope, ok := resolvedRouteScopeFromCtx(req.Context()); ok && routeScope.Mode == routeScopeExplicit {
			if canon, cErr := resolveADRCanonicalURL(req.Context(), deps.Repo, &a); cErr == nil && canon != "" {
				itemURL = canon
			}
		}
		viewItems = append(viewItems, views.ADRListItem{
			ID:          a.ID,
			ADRNumber:   formatADRNumber(a.ADRNumber),
			Title:       a.Title,
			ProjectID:   a.ProjectID,
			Scope:       string(a.Scope),
			RepoName:    a.RepoName,
			TicketKey:   a.TicketKey,
			Status:      string(a.Status),
			StatusLabel: adrStatusLabel(a.Status),
			SourcePath:  a.SourcePath,
			Unapproved:  a.CurrentSHA256 != "" && a.ApprovedSHA256 != a.CurrentSHA256,
			URLPath:     itemURL,
		})
	}
	pageData := views.ADRsPageData{
		Shell:         toViewNavShell(buildNavShellForRequest(req.Context(), deps.Repo, res, req)),
		ScopeFilter:   string(filter.Scope),
		StatusFilter:  string(filter.Status),
		Query:         filter.Query,
		AllCount:      len(viewItems),
		AcceptedCount: acceptedCount,
		DraftCount:    draftCount,
		Items:         viewItems,
	}
	renderTempl(w, req.Context(), http.StatusOK, views.ADRsPage(pageData, uiAssets.viewPaths()))
}

func handleGetLegacyADRDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(chi.URLParam(req, "id")))
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
		return
	}
	rec, err := deps.Repo.GetADR(req.Context(), id.String())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Запись ADR не найдена.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if canonical, cErr := resolveADRCanonicalURL(req.Context(), deps.Repo, rec); cErr == nil && canonical != "" {
		writeCanonicalRedirect(w, req, canonical)
		return
	}
	renderADRDetailHTML(w, req, deps, res, rec)
}

func renderADRDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, rec *contracts.ADR) {
	title := strings.Join(strings.Fields(rec.Title), " ")
	bodyHTML, toc, err := web.RenderEditorialDocumentMatchingTitle(adrMarkdownForDisplay(rec.BodyMD), make(map[string]bool), func(heading string) bool {
		return matchesADRTitle(heading, title, rec.ADRNumber)
	})
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	ev := make([]views.ADREvidenceView, 0, len(rec.EvidenceRefs))
	for _, e := range rec.EvidenceRefs {
		ev = append(ev, views.ADREvidenceView{Kind: e.Kind, Ref: e.Ref})
	}
	warns := make([]views.ADRWarningView, 0, len(rec.ParseWarnings))
	for _, pw := range rec.ParseWarnings {
		warns = append(warns, views.ADRWarningView{Code: pw.Code, Message: pw.Message})
	}
	outLinks := make([]views.ADRLinkView, 0, len(rec.OutgoingLinks))
	for _, l := range rec.OutgoingLinks {
		outLinks = append(outLinks, views.ADRLinkView{Kind: string(l.Kind), TargetID: l.ToADRID, URLPath: "/adrs/" + l.ToADRID})
	}
	inLinks := make([]views.ADRLinkView, 0, len(rec.IncomingLinks))
	for _, l := range rec.IncomingLinks {
		inLinks = append(inLinks, views.ADRLinkView{Kind: string(l.Kind), TargetID: l.FromADRID, URLPath: "/adrs/" + l.FromADRID})
	}
	shell := buildNavShellForRequest(req.Context(), deps.Repo, res, req)
	number := formatADRNumber(rec.ADRNumber)
	shell.BreadcrumbTitle = rec.Title
	if number != "" {
		shell.BreadcrumbTitle = "ADR-" + number
	}
	shell.BreadcrumbStatus = adrStatusLabel(rec.Status)
	switch rec.Status {
	case contracts.ADRStatusAccepted, contracts.ADRStatusAmended:
		shell.BreadcrumbTone = "ok"
	case contracts.ADRStatusDraft, contracts.ADRStatusProposed:
		shell.BreadcrumbTone = "warn"
	}
	allRepos, _ := deps.Repo.ListRepositories(req.Context())
	allSpecs, _ := deps.Repo.ListAllSpecs(req.Context())
	c4Links := make([]views.ADRC4RefView, 0, len(rec.AffectsC4))
	for _, rawRef := range rec.AffectsC4 {
		resolved := ResolveADRC4Ref(rawRef, rec.RepoName, rec.ProjectID, allRepos, allSpecs)
		c4Links = append(c4Links, views.ADRC4RefView{
			Raw:      resolved.Raw,
			Kind:     resolved.Kind,
			Label:    resolved.Label,
			URLPath:  resolved.URLPath,
			Resolved: resolved.Resolved,
		})
	}
	ticketURL := ResolveADRTicketURL(req.Context(), deps.Repo, rec.ProjectID, rec.TicketKey)

	detail := views.ADRDetailPageData{
		Shell:          toViewNavShell(shell),
		ID:             rec.ID,
		ADRNumber:      number,
		Title:          rec.Title,
		ProjectID:      rec.ProjectID,
		Scope:          string(rec.Scope),
		RepoName:       rec.RepoName,
		TicketKey:      rec.TicketKey,
		TicketURLPath:  ticketURL,
		Status:         string(rec.Status),
		StatusLabel:    shell.BreadcrumbStatus,
		SourcePath:     rec.SourcePath,
		Unapproved:     rec.CurrentSHA256 != "" && rec.ApprovedSHA256 != rec.CurrentSHA256,
		AffectsC4:      rec.AffectsC4,
		AffectsC4Links: c4Links,
		DiagramRefs:    rec.DiagramRefs,
		EvidenceRefs:   ev,
		ParseWarnings:  warns,
		OutgoingLinks:  outLinks,
		IncomingLinks:  inLinks,
		BodyHTML:       string(bodyHTML),
		TOC:            toc,
	}
	renderTempl(w, req.Context(), http.StatusOK, views.ADRDetailPage(detail, uiAssets.viewPaths()))
}
