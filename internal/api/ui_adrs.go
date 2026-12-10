package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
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

func registerADRUIRoutes(r chi.Router, deps Dependencies) {
	r.Get("/adrs", func(w http.ResponseWriter, req *http.Request) {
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
		if filter.ProjectID == "" && filter.RepoName == "" {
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
				URLPath:     "/adrs/" + a.ID,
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
	})

	r.Get("/adrs/{id}", func(w http.ResponseWriter, req *http.Request) {
		res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
		if err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, req.Context())
			return
		}
		id := strings.TrimSpace(chi.URLParam(req, "id"))
		rec, err := deps.Repo.GetADR(req.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "ADR not found", http.StatusNotFound)
				return
			}
			http.Error(w, "failed to load ADR", http.StatusInternalServerError)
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
		detail := views.ADRDetailPageData{
			Shell:         toViewNavShell(buildNavShellForRequest(req.Context(), deps.Repo, res, req)),
			ID:            rec.ID,
			ADRNumber:     formatADRNumber(rec.ADRNumber),
			Title:         rec.Title,
			ProjectID:     rec.ProjectID,
			Scope:         string(rec.Scope),
			RepoName:      rec.RepoName,
			TicketKey:     rec.TicketKey,
			Status:        string(rec.Status),
			StatusLabel:   adrStatusLabel(rec.Status),
			SourcePath:    rec.SourcePath,
			Unapproved:    rec.CurrentSHA256 != "" && rec.ApprovedSHA256 != rec.CurrentSHA256,
			AffectsC4:     rec.AffectsC4,
			DiagramRefs:   rec.DiagramRefs,
			EvidenceRefs:  ev,
			ParseWarnings: warns,
			OutgoingLinks: outLinks,
			IncomingLinks: inLinks,
			BodyRaw:       rec.BodyMD,
		}
		renderTempl(w, req.Context(), http.StatusOK, views.ADRDetailPage(detail, uiAssets.viewPaths()))
	})
}
