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

func TestCompactChromeCSSAndEmptyAgentsState(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Lead",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("compact-admin-tok"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}

	// UI v2: Tailwind CSS v4 + core layout/interactive classes.
	for _, want := range []string{
		".ctx-sidebar",
		".ctx-shell",
		".ctx-body",
		".ctx-cmdk",
		".ctx-copyable",
		".ctx-code-wrap",
		".ctx-htmx-bar",
	} {
		if !strings.Contains(cssBody, want) {
			t.Errorf("styles.css missing expected class %q", want)
		}
	}

	// Empty /agents renders inside #agents-list-wrap with dashed empty state and zero inline style="".
	cookies := editorialLoginCookie(t, ts, "compact-admin-tok")
	code, hdr, agentsHTML := editorialGetHTML(t, ts, "/agents", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents status=%d", code)
	}
	if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /agents unexpected security headers csp=%q cc=%q", hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	for _, want := range []string{`id="agents-list-wrap"`, `rounded-xl border border-border bg-card`} {
		if !strings.Contains(agentsHTML, want) {
			t.Fatalf("empty GET /agents missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(agentsHTML), `style="`) {
		t.Fatalf("empty GET /agents must not contain inline style attribute")
	}
}
