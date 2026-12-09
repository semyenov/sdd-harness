package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestProposalDetailPageSSRAndAuth(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	admin := store.Actor{
		ID:        "actor-admin-prop",
		Name:      "Admin User",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-prop-token"),
		Active:    true,
	}
	if err := repo.UpsertActor(ctx, admin); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Linked Proposal Task",
		CreatedBy: admin.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	pr, err := repo.CreateProposal(
		ctx,
		"",
		admin.ID,
		contracts.ProposalDecision,
		"Adopt Unified Proposal Detail Layout",
		"# Adopt Unified Proposal Detail Layout\n\n## Context\n\nUse the 2-column layout with Passport sidebar.\n\n## Decision\n\nShip `/proposals/{id}`.",
		task.ID,
	)
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})

	// 1. Unauthenticated request renders login page.
	unauthReq := httptest.NewRequest(http.MethodGet, "/proposals/"+pr.ID, nil)
	unauthRec := httptest.NewRecorder()
	router.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusOK {
		t.Fatalf("unauthenticated GET /proposals/{id} status = %d, want 200 (login page)", unauthRec.Code)
	}
	if !strings.Contains(unauthRec.Body.String(), "/api/v1/auth/session") {
		t.Fatalf("expected login page for unauthenticated request")
	}

	// 2. Authenticated request for unknown proposal returns 404.
	notFoundReq := httptest.NewRequest(http.MethodGet, "/proposals/nonexistent-proposal-id", nil)
	notFoundReq.Header.Set("Authorization", "Bearer admin-prop-token")
	notFoundRec := httptest.NewRecorder()
	router.ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("GET /proposals/nonexistent status = %d, want 404", notFoundRec.Code)
	}

	// 3. Authenticated request for existing proposal returns 200 HTML with title, Passport sidebar, breadcrumbs, and task link.
	req := httptest.NewRequest(http.MethodGet, "/proposals/"+pr.ID, nil)
	req.Header.Set("Authorization", "Bearer admin-prop-token")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /proposals/%s status = %d, want 200; body=%s", pr.ID, rec.Code, rec.Body.String())
	}
	html := rec.Body.String()
	for _, want := range []string{
		`hx-ext="morph"`,
		`data-proposal-layout="true"`,
		"Adopt Unified Proposal Detail Layout",
		"Паспорт предложения",
		"Решение",
		"Admin User",
		shortSHA(pr.BlobSHA256),
		pr.ID[:min(8, len(pr.ID))],
		"/tasks/" + task.ID,
		"Скопировать ссылку",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("proposal detail HTML missing %q", want)
		}
	}

	// 4. Proposals list page links to /proposals/{id}.
	listReq := httptest.NewRequest(http.MethodGet, "/proposals", nil)
	listReq.Header.Set("Authorization", "Bearer admin-prop-token")
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /proposals status = %d, want 200", listRec.Code)
	}
	if !strings.Contains(listRec.Body.String(), `href="/proposals/`+pr.ID+`"`) {
		t.Errorf("GET /proposals HTML missing link to /proposals/%s", pr.ID)
	}
}

func TestProposalsFastTriageDirectClickAndInlineDecisions(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	admin := store.Actor{
		ID:        "actor-admin-triage",
		Name:      "Triage Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-triage-token"),
		Active:    true,
	}
	if err := repo.UpsertActor(ctx, admin); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	// 1. Pending proposal without open decision page -> title links to /proposals/{id}#decision.
	prNoPage, err := repo.CreateProposal(ctx, "", admin.ID, contracts.ProposalNote, "Pending Without Page", "Body without page", "")
	if err != nil {
		t.Fatalf("CreateProposal prNoPage: %v", err)
	}

	// 2. Pending proposal with open decision page -> title links to /pages/{page_id}.
	prWithPage, err := repo.CreateProposal(ctx, "", admin.ID, contracts.ProposalDecision, "Pending With Page", "Body with page", "")
	if err != nil {
		t.Fatalf("CreateProposal prWithPage: %v", err)
	}

	// 3. Rejected proposal -> title links to /proposals/{id}.
	prRejected, err := repo.CreateProposal(ctx, "", admin.ID, contracts.ProposalNote, "Already Rejected", "Body rejected", "")
	if err != nil {
		t.Fatalf("CreateProposal prRejected: %v", err)
	}
	if _, err := repo.RejectProposal(ctx, prRejected.ID, prRejected.BlobSHA256, admin.ID, "out of scope"); err != nil {
		t.Fatalf("RejectProposal: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	ov := &fakeACLPackOV{}
	deps := Dependencies{
		Repo:    repo,
		Scanner: scanner,
		OV:      ov,
	}
	page, status, msg := openProposalDecisionPage(ctx, deps, &admin, prWithPage.ID)
	if status != http.StatusOK || page.ID == "" {
		t.Fatalf("openProposalDecisionPage: status=%d msg=%q", status, msg)
	}
	router, _ := NewRouter(deps)
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookies := editorialLoginCookie(t, ts, "admin-triage-token")

	// Verify /proposals direct click hrefs and inline Approve button.
	code, _, listHTML := editorialGetHTML(t, ts, "/proposals", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /proposals status=%d, want 200", code)
	}
	for _, want := range []string{
		`href="/proposals/` + prNoPage.ID + `#decision"`,
		`href="/pages/` + page.ID + `"`,
		`href="/proposals/` + prRejected.ID + `"`,
		`action="/proposals/` + prNoPage.ID + `/approve"`,
		`name="blob_sha256" value="` + prNoPage.BlobSHA256 + `"`,
	} {
		if !strings.Contains(listHTML, want) {
			t.Errorf("GET /proposals missing %q", want)
		}
	}

	// Verify /proposals/{id} renders #decision with inline Approve and Reject forms.
	code, _, detailHTML := editorialGetHTML(t, ts, "/proposals/"+prNoPage.ID, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /proposals/%s status=%d, want 200", prNoPage.ID, code)
	}
	for _, want := range []string{
		`id="decision"`,
		`action="/proposals/` + prNoPage.ID + `/approve"`,
		`action="/proposals/` + prNoPage.ID + `/reject"`,
	} {
		if !strings.Contains(detailHTML, want) {
			t.Errorf("GET /proposals/%s missing %q", prNoPage.ID, want)
		}
	}

	// Extract CSRF token from detailHTML.
	const csrfPrefix = `name="csrf_token" value="`
	idx := strings.Index(detailHTML, csrfPrefix)
	if idx < 0 {
		t.Fatalf("csrf_token input not found in detailHTML")
	}
	rest := detailHTML[idx+len(csrfPrefix):]
	endIdx := strings.Index(rest, `"`)
	if endIdx <= 0 {
		t.Fatalf("csrf_token value malformed")
	}
	csrfToken := rest[:endIdx]

	noRedirectClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	postForm := func(path string, vals url.Values) *http.Response {
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(vals.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := noRedirectClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Protection: invalid CSRF -> 403 Forbidden.
	respBadCSRF := postForm("/proposals/"+prNoPage.ID+"/approve", url.Values{
		"csrf_token":  {"wrong-csrf"},
		"blob_sha256": {prNoPage.BlobSHA256},
		"return_to":   {"/proposals"},
	})
	respBadCSRF.Body.Close()
	if respBadCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("approve with bad CSRF status=%d, want 403", respBadCSRF.StatusCode)
	}

	// Protection: mismatched blob_sha256 -> 409 Conflict.
	respBadSHA := postForm("/proposals/"+prNoPage.ID+"/approve", url.Values{
		"csrf_token":  {csrfToken},
		"blob_sha256": {"0000000000000000000000000000000000000000000000000000000000000000"},
		"return_to":   {"/proposals"},
	})
	respBadSHA.Body.Close()
	if respBadSHA.StatusCode != http.StatusConflict {
		t.Fatalf("approve with bad SHA status=%d, want 409", respBadSHA.StatusCode)
	}

	// Valid inline approve -> 303 See Other to /proposals and proposal becomes approved.
	respApprove := postForm("/proposals/"+prNoPage.ID+"/approve", url.Values{
		"csrf_token":  {csrfToken},
		"blob_sha256": {prNoPage.BlobSHA256},
		"return_to":   {"/proposals"},
	})
	respApprove.Body.Close()
	if respApprove.StatusCode != http.StatusSeeOther {
		t.Fatalf("inline approve status=%d, want 303", respApprove.StatusCode)
	}
	if gotLoc := respApprove.Header.Get("Location"); gotLoc != "/proposals" {
		t.Fatalf("inline approve Location=%q, want /proposals", gotLoc)
	}
	gotApproved, err := repo.GetProposal(ctx, prNoPage.ID)
	if err != nil || gotApproved.Status != contracts.ProposalApproved {
		t.Fatalf("proposal after inline approve: status=%v err=%v", gotApproved.Status, err)
	}

	// Valid inline reject -> 303 See Other to /proposals/{id} and proposal becomes rejected.
	respReject := postForm("/proposals/"+prWithPage.ID+"/reject", url.Values{
		"csrf_token":  {csrfToken},
		"blob_sha256": {prWithPage.BlobSHA256},
		"reason":      {"needs more details"},
		"return_to":   {"/proposals/" + prWithPage.ID},
	})
	respReject.Body.Close()
	if respReject.StatusCode != http.StatusSeeOther {
		t.Fatalf("inline reject status=%d, want 303", respReject.StatusCode)
	}
	if gotLoc := respReject.Header.Get("Location"); gotLoc != "/proposals/"+prWithPage.ID {
		t.Fatalf("inline reject Location=%q, want /proposals/%s", gotLoc, prWithPage.ID)
	}
	gotRejected, err := repo.GetProposal(ctx, prWithPage.ID)
	if err != nil || gotRejected.Status != contracts.ProposalRejected || gotRejected.Reason != "needs more details" {
		t.Fatalf("proposal after inline reject: status=%v reason=%q err=%v", gotRejected.Status, gotRejected.Reason, err)
	}
}
