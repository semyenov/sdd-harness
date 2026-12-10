package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
)

func TestActiveScopeCookieParsing(t *testing.T) {
	reqProj := httptest.NewRequest(http.MethodGet, "/inbox", nil)
	reqProj.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "project:payments"})
	scProj := parseActiveScope(resolveActiveRepo(reqProj))
	if scProj.Kind != "project" || scProj.Value != "payments" {
		t.Fatalf("expected project:payments scope, got %+v", scProj)
	}

	reqRepo := httptest.NewRequest(http.MethodGet, "/inbox", nil)
	reqRepo.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "acme/payments-api"})
	scRepo := parseActiveScope(resolveActiveRepo(reqRepo))
	if scRepo.Kind != "repo" || scRepo.Value != "acme/payments-api" {
		t.Fatalf("expected repo acme/payments-api scope, got %+v", scRepo)
	}

	reqAll := httptest.NewRequest(http.MethodGet, "/inbox", nil)
	reqAll.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "all"})
	scAll := parseActiveScope(resolveActiveRepo(reqAll))
	if scAll.Kind != "" {
		t.Fatalf("expected all scope (empty Kind), got %+v", scAll)
	}
}

func TestSidebarRepoSwitcherGroupsByProjectID(t *testing.T) {
	shell := views.NavShell{
		ActiveRepo:  "project:payments",
		CurrentPath: "/inbox",
		RepoOptions: []views.RepoOption{
			{ProjectID: "payments", RepoID: "acme/payments-api", DisplayName: "acme/payments-api"},
			{ProjectID: "platform", RepoID: "acme/core-gateway", DisplayName: "acme/core-gateway"},
		},
	}

	var buf bytes.Buffer
	if err := views.SidebarRepoSwitcher(shell).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render SidebarRepoSwitcher: %v", err)
	}
	html := buf.String()
	for _, want := range []string{"project:payments", "project:platform", "acme/payments-api"} {
		if !strings.Contains(html, want) {
			t.Fatalf("expected rendered SidebarRepoSwitcher to contain %q", want)
		}
	}
	if strings.Contains(html, "acme/core-gateway") {
		t.Fatalf("expected repo from another project (acme/core-gateway) to be excluded when project:payments is active")
	}
}
