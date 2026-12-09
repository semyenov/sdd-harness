package api

import (
	"context"
	"net/http"
	"net/http/httptest"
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
