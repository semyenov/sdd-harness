package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerProposalHTMLRoutes(r chi.Router, deps Dependencies) {
	r.Get("/proposals", func(w http.ResponseWriter, req *http.Request) {
		handleGetProposalsHTML(w, req, deps)
	})
	r.Get("/proposals/{id}", func(w http.ResponseWriter, req *http.Request) {
		handleGetProposalDetailHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/open-decision", func(w http.ResponseWriter, req *http.Request) {
		handleOpenProposalDecisionHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/approve", func(w http.ResponseWriter, req *http.Request) {
		handleApproveProposalHTML(w, req, deps)
	})
	r.Post("/proposals/{id}/reject", func(w http.ResponseWriter, req *http.Request) {
		handleRejectProposalHTML(w, req, deps)
	})
	r.Post("/specs/{slug}/open-decision", func(w http.ResponseWriter, req *http.Request) {
		handleOpenSpecDecisionHTML(w, req, deps)
	})
}

const stalePublishingProposalThreshold = 5 * time.Minute

func proposalStatusLabel(status contracts.ProposalStatus) string {
	return proposalStatusLabelAt(status, time.Time{}, time.Time{})
}

func proposalStatusLabelAt(status contracts.ProposalStatus, createdAt, now time.Time) string {
	switch status {
	case contracts.ProposalPending:
		return "Ожидает"
	case contracts.ProposalPublishing:
		if !createdAt.IsZero() && !now.IsZero() && now.Sub(createdAt) > stalePublishingProposalThreshold {
			return "Публикация прервана"
		}
		return "Публикуется"
	case contracts.ProposalApproved:
		return "Утверждено"
	case contracts.ProposalRejected:
		return "Отклонено"
	default:
		if s := strings.TrimSpace(string(status)); s != "" {
			return s
		}
		return "Ожидает"
	}
}

func proposalKindLabel(kind contracts.ProposalKind) string {
	switch kind {
	case contracts.ProposalDecision:
		return "Решение"
	case contracts.ProposalNote:
		return "Заметка"
	case contracts.ProposalSpecDelta:
		return "Дельта спецификации"
	default:
		return strings.TrimSpace(string(kind))
	}
}

func normalizeProposalStatusFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending", "approved", "rejected":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "all"
	}
}

func matchesProposalStatusFilter(status contracts.ProposalStatus, filter string) bool {
	switch filter {
	case "pending":
		return status == contracts.ProposalPending || status == contracts.ProposalPublishing
	case "approved":
		return status == contracts.ProposalApproved
	case "rejected":
		return status == contracts.ProposalRejected
	default:
		return true
	}
}

func buildProposalsURL(status, query string) string {
	return buildListFilterURL("/proposals", status, query)
}

func buildProposalsEmptyState(totalCount int, status, query, clearSearchURL string) (title, body, actionLabel, actionURL string) {
	if totalCount == 0 && status == "all" && query == "" {
		return "Предложений пока нет.", "", "", ""
	}
	if query != "" {
		return "Ничего не найдено",
			fmt.Sprintf("По запросу %q в выбранной категории предложений совпадений нет.", query),
			"Сбросить поиск",
			clearSearchURL
	}
	if status != "all" {
		return "Ничего не найдено",
			"В выбранной категории предложений пока нет.",
			"Показать все предложения",
			buildProposalsURL("all", "")
	}
	return "Предложений пока нет.", "", "", ""
}

func handleGetProposalsHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	statusFilter := normalizeProposalStatusFilter(req.URL.Query().Get("status"))
	query := strings.TrimSpace(req.URL.Query().Get("q"))
	needle := strings.ToLower(query)

	proposals, err := deps.Repo.ListProposals(ctx, "")
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	activeRepo := resolveActiveRepo(req)
	repoResolver := newRepoScopeResolver(ctx, deps.Repo)
	if activeRepo != "" {
		scoped := make([]store.ProposalRecord, 0, len(proposals))
		for _, pr := range proposals {
			if repoResolver.MatchesProposal(pr, activeRepo) {
				scoped = append(scoped, pr)
			}
		}
		proposals = scoped
	}
	pendingCount := 0
	for _, pr := range proposals {
		if pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing {
			pendingCount++
		}
	}
	openPages, _ := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:          store.ActionPageKindProposalApprove,
		Status:        store.ActionPageStatusOpen,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	})
	pageByProposalID := make(map[string]string, len(openPages))
	for _, p := range openPages {
		if p.TargetID != "" {
			pageByProposalID[p.TargetID] = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p)
		}
	}
	sort.Slice(proposals, func(i, j int) bool {
		if !proposals[i].CreatedAt.Equal(proposals[j].CreatedAt) {
			return proposals[i].CreatedAt.After(proposals[j].CreatedAt)
		}
		return proposals[i].ID > proposals[j].ID
	})
	actorNames := loadActorNames(ctx, deps.Repo)
	items := make([]views.ProposalOverviewItem, 0, len(proposals))
	var tabAllCount, tabPendingCount, tabApprovedCount, tabRejectedCount int
	for _, pr := range proposals {
		kindLabel := proposalKindLabel(pr.Kind)
		authorName := resolveActorName(actorNames, pr.AuthorActorID)
		reviewedByName := resolveActorName(actorNames, pr.ReviewedBy)
		if !matchesLiteralQuery(needle, pr.Title, pr.BodyText, string(pr.Kind), kindLabel, pr.BlobSHA256, pr.AuthorActorID, authorName, pr.ReviewedBy, reviewedByName) {
			continue
		}
		tabAllCount++
		switch pr.Status {
		case contracts.ProposalPending, contracts.ProposalPublishing:
			tabPendingCount++
		case contracts.ProposalApproved:
			tabApprovedCount++
		case contracts.ProposalRejected:
			tabRejectedCount++
		}
		if !matchesProposalStatusFilter(pr.Status, statusFilter) {
			continue
		}
		bodyHTML, _ := renderSafeMarkdown(pr.BodyText)
		isPending := pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing
		escapedID := url.PathEscape(pr.ID)
		detailPath := resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, &pr)
		decisionPagePath := pageByProposalID[pr.ID]
		primaryHref := detailPath
		if isPending {
			if decisionPagePath != "" {
				primaryHref = decisionPagePath
			} else {
				primaryHref = detailPath + "#decision"
			}
		}
		items = append(items, views.ProposalOverviewItem{
			ID:               pr.ID,
			Title:            pr.Title,
			Kind:             string(pr.Kind),
			KindLabel:        kindLabel,
			Status:           string(pr.Status),
			StatusLabel:      proposalStatusLabelAt(pr.Status, pr.CreatedAt, time.Now().UTC()),
			IsPending:        isPending,
			IsRejected:       pr.Status == contracts.ProposalRejected,
			AuthorActorID:    pr.AuthorActorID,
			AuthorName:       authorName,
			AuthorBadge:      formatExecutorBadge(pr.AuthorKind, pr.AuthorAgent),
			ReviewedBy:       pr.ReviewedBy,
			ReviewedByName:   reviewedByName,
			FullSHA:          pr.BlobSHA256,
			ShortSHA:         shortSHA(pr.BlobSHA256),
			Snippet:          truncateSnippet(stripMarkdownSnippetNoise(pr.BodyText), 180),
			BodyHTML:         string(bodyHTML),
			DecisionPagePath: decisionPagePath,
			OpenDecisionPath: "/proposals/" + escapedID + "/open-decision",
			PrimaryHref:      primaryHref,
			DetailPath:       detailPath,
			ApprovePath:      "/proposals/" + escapedID + "/approve",
			RejectPath:       "/proposals/" + escapedID + "/reject",
			CreatedAt:        pr.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		})
	}
	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	clearSearchURL := buildProposalsURL(statusFilter, "")
	emptyTitle, emptyBody, emptyActionLabel, emptyActionURL := buildProposalsEmptyState(len(proposals), statusFilter, query, clearSearchURL)
	pageData := views.ProposalsPageData{
		Shell:            toViewNavShell(buildNavShellForRequest(ctx, deps.Repo, res, req, navShellOpts{ProposalsCount: &pendingCount})),
		ActorID:          res.Actor.ID,
		ActorName:        actorName,
		CanOpen:          res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role != contracts.RoleViewer,
		CanApprove:       res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role == contracts.RoleAdmin,
		CSRFToken:        csrf,
		Status:           statusFilter,
		Query:            query,
		HasQuery:         query != "",
		AllURL:           buildProposalsURL("all", query),
		PendingURL:       buildProposalsURL("pending", query),
		ApprovedURL:      buildProposalsURL("approved", query),
		RejectedURL:      buildProposalsURL("rejected", query),
		AllCount:         tabAllCount,
		PendingCount:     tabPendingCount,
		ApprovedCount:    tabApprovedCount,
		RejectedCount:    tabRejectedCount,
		ClearSearchURL:   clearSearchURL,
		EmptyTitle:       emptyTitle,
		EmptyBody:        emptyBody,
		EmptyActionLabel: emptyActionLabel,
		EmptyActionURL:   emptyActionURL,
		Items:            items,
	}
	renderTempl(w, ctx, http.StatusOK, views.ProposalsPage(pageData, uiAssets.viewPaths()))
}

func handleGetProposalDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	req = req.WithContext(withResolvedRouteScope(req.Context(), resolvedRouteScope{Mode: routeScopeDirectEntity}))
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil {
		renderLoginPage(w, req.Context())
		return
	}
	ctx := req.Context()
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	if proposalID == "" {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}
	pr, err := deps.Repo.GetProposal(ctx, proposalID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено или было удалено.")
			return
		}
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}
	if pr == nil {
		renderErrorPage(w, req, deps, http.StatusNotFound, "Предложение не найдено.")
		return
	}
	if canonical, cErr := resolveProposalCanonicalURL(ctx, deps.Repo, pr); cErr == nil && canonical != "" {
		writeCanonicalRedirect(w, req, canonical)
		return
	}
	renderProposalDetailHTML(w, req, deps, res, pr)
}

func renderProposalDetailHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, pr *store.ProposalRecord) {
	ctx := req.Context()

	actorNames := loadActorNames(ctx, deps.Repo)
	authorName := resolveActorName(actorNames, pr.AuthorActorID)
	reviewedByName := resolveActorName(actorNames, pr.ReviewedBy)

	decisionPagePath := ""
	if pages, pErr := deps.Repo.ListActionPages(ctx, store.ActionPageFilter{
		Kind:          store.ActionPageKindProposalApprove,
		ViewerActorID: res.Actor.ID,
		ViewerIsAdmin: res.Actor.Role == contracts.RoleAdmin,
		EnforceACL:    true,
		Limit:         200,
	}); pErr == nil {
		for _, p := range pages {
			if p.TargetID != pr.ID {
				continue
			}
			if p.Status == store.ActionPageStatusOpen {
				decisionPagePath = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p)
				break
			}
			if decisionPagePath == "" {
				decisionPagePath = resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, p)
			}
		}
	}

	taskLabel := ""
	taskPath := ""
	if strings.TrimSpace(pr.TaskUUID) != "" {
		taskPath = resolveTaskIDCanonicalURLWithFallback(ctx, deps.Repo, pr.TaskUUID)
		taskLabel = shortSHA(pr.TaskUUID)
		if t, tErr := deps.Repo.GetTask(ctx, pr.TaskUUID); tErr == nil && t != nil {
			if k := strings.TrimSpace(t.TicketKey); k != "" {
				taskLabel = k
			} else if title := strings.TrimSpace(t.Title); title != "" {
				taskLabel = title
			}
		}
	}

	renderBody := stripDuplicateLeadingH1(pr.BodyText, pr.Title)
	bodyHTML, toc, err := renderEditorialMarkdown(renderBody)
	if err != nil {
		renderErrorPage(w, req, deps, http.StatusInternalServerError, "")
		return
	}

	shortID := pr.ID[:min(8, len(pr.ID))]
	statusLabel := proposalStatusLabelAt(pr.Status, pr.CreatedAt, time.Now().UTC())
	shell := buildNavShellForRequest(ctx, deps.Repo, res, req)
	shell.BreadcrumbTitle = shortID
	shell.BreadcrumbSubtitle = pr.Title
	shell.BreadcrumbStatus = statusLabel
	switch pr.Status {
	case contracts.ProposalApproved:
		shell.BreadcrumbTone = "ok"
	case contracts.ProposalPending, contracts.ProposalPublishing:
		shell.BreadcrumbTone = "warn"
	case contracts.ProposalRejected:
		shell.BreadcrumbTone = "danger"
	}

	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	canOpen := res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role != contracts.RoleViewer
	canApprove := res.AuthMode == "cookie" && res.Session != nil && res.Actor.Role == contracts.RoleAdmin
	escapedID := url.PathEscape(pr.ID)

	renderTempl(w, req.Context(), http.StatusOK, views.ProposalDetailPage(views.ProposalDetailPageData{
		Shell:            toViewNavShell(shell),
		TOC:              toc,
		ID:               pr.ID,
		ShortID:          shortID,
		Title:            pr.Title,
		Kind:             string(pr.Kind),
		KindLabel:        proposalKindLabel(pr.Kind),
		Status:           string(pr.Status),
		StatusLabel:      statusLabel,
		IsPending:        pr.Status == contracts.ProposalPending || pr.Status == contracts.ProposalPublishing,
		IsRejected:       pr.Status == contracts.ProposalRejected,
		AuthorActorID:    pr.AuthorActorID,
		AuthorName:       authorName,
		AuthorBadge:      formatExecutorBadge(pr.AuthorKind, pr.AuthorAgent),
		ReviewedBy:       pr.ReviewedBy,
		ReviewedByName:   reviewedByName,
		Reason:           strings.TrimSpace(pr.Reason),
		FullSHA:          pr.BlobSHA256,
		ShortSHA:         shortSHA(pr.BlobSHA256),
		TaskUUID:         pr.TaskUUID,
		TaskLabel:        taskLabel,
		TaskPath:         taskPath,
		CreatedAt:        pr.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
		BodyHTML:         string(bodyHTML),
		DecisionPagePath: decisionPagePath,
		OpenDecisionPath: "/proposals/" + escapedID + "/open-decision",
		ApprovePath:      "/proposals/" + escapedID + "/approve",
		RejectPath:       "/proposals/" + escapedID + "/reject",
		CanonicalPath:    resolveProposalCanonicalURLWithFallback(ctx, deps.Repo, pr),
		CanOpen:          canOpen,
		CanApprove:       canApprove,
		CSRFToken:        csrf,
	}, uiAssets.viewPaths()))
}

func handleOpenProposalDecisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	page, status, msg := openProposalDecisionPage(webCtx, deps, res.Actor, chi.URLParam(req, "id"))
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	http.Redirect(w, req, resolveActionPageCanonicalURLWithFallback(webCtx, deps.Repo, page), http.StatusSeeOther)
}

func sanitizeProposalReturnURL(raw, fallback string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.HasPrefix(v, "//") || strings.ContainsAny(v, "\r\n") {
		return fallback
	}
	if v == "/proposals" || strings.HasPrefix(v, "/proposals?") || strings.HasPrefix(v, "/proposals/") {
		return v
	}
	return fallback
}

func handleApproveProposalHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	expectedSHA := strings.TrimSpace(req.PostFormValue("blob_sha256"))
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	_, status, msg := approveProposalCore(webCtx, deps, res.Actor, proposalID, expectedSHA)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	fallback := "/proposals/" + url.PathEscape(proposalID)
	http.Redirect(w, req, sanitizeProposalReturnURL(req.PostFormValue("return_to"), fallback), http.StatusSeeOther)
}

func handleRejectProposalHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	proposalID := strings.TrimSpace(chi.URLParam(req, "id"))
	expectedSHA := strings.TrimSpace(req.PostFormValue("blob_sha256"))
	reason := req.PostFormValue("reason")
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	_, status, msg := rejectProposalCore(webCtx, deps, res.Actor, proposalID, expectedSHA, reason)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	fallback := "/proposals/" + url.PathEscape(proposalID)
	http.Redirect(w, req, sanitizeProposalReturnURL(req.PostFormValue("return_to"), fallback), http.StatusSeeOther)
}

func handleOpenSpecDecisionHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res.AuthMode != "cookie" || res.Session == nil {
		http.Error(w, "cookie session required", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if !constantTimeEqual(req.PostFormValue("csrf_token"), res.Session.CSRFToken) {
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return
	}
	rawSlug := chi.URLParam(req, "slug")
	if req.URL.RawPath != "" {
		if unescaped, uErr := url.PathUnescape(rawSlug); uErr == nil {
			rawSlug = unescaped
		}
	}
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	page, status, msg := openSpecDecisionPage(webCtx, deps, res.Actor, rawSlug)
	if status != http.StatusOK {
		http.Error(w, msg, status)
		return
	}
	http.Redirect(w, req, resolveActionPageCanonicalURLWithFallback(webCtx, deps.Repo, page), http.StatusSeeOther)
}
