package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestArchitectureInteractiveSVGAndDriftMarkers(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-svg",
		Name:      "SVG Reviewer",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-c4-interactive"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	manifest := archManifestDTO{
		RepoID:      "acme/payments-core",
		DisplayName: "Payments Core",
		Kind:        "service",
		Stack:       "go",
		C1: &archC1DTO{
			System:          "Payments Core",
			ExternalActors:  []string{"developer"},
			ExternalSystems: []string{"postgres-17"},
		},
		Containers: []archContainerDTO{
			{
				ID:          "payments-api",
				Kind:        "service",
				Stack:       "go",
				Description: "HTTP API for payments",
				Exposes: []archExposeDTO{
					{Slug: "payments-contract", Kind: "contract"},
				},
			},
		},
		Components: []archComponentDTO{
			{
				ID:          "contracts",
				Description: "Shared domain DTOs",
				Packages:    []string{"internal/contracts"},
				StdlibOnly:  true,
			},
			{
				ID:             "api",
				Description:    "HTTP handlers",
				Packages:       []string{"internal/api"},
				AllowedImports: []string{"contracts"},
			},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "acme/payments-core",
		DisplayName:      "Payments Core",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: rawManifest,
	}); err != nil {
		t.Fatalf("UpsertRepository provider: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-c4-interactive")
	getPage := func(path string) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, resp.Header, string(raw)
	}

	// 1. C1/C2 view: clickable contract badge, clickable C2 container -> #c3-components, anchor id="c3-components", strict CSP.
	code, hdr, c2Body := getPage("/architecture?view=c2")
	if code != http.StatusOK {
		t.Fatalf("GET /architecture?view=c2 status=%d", code)
	}
	if hdr.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected CSP header: %q", hdr.Get("Content-Security-Policy"))
	}
	for _, want := range []string{
		`<a href="/acme/payments-core/architecture?container=payments-api&amp;view=c3#c3-components" class="ctx-svg-link">`,
		`<title>Контейнер payments-api`,
		`<a href="/acme/payments-core/specs/payments-contract" class="ctx-svg-link">`,
		`id="c3-components"`,
	} {
		if !strings.Contains(c2Body, want) {
			t.Fatalf("GET /architecture?view=c2 missing %q", want)
		}
	}
	if strings.Contains(c2Body, `style="`) {
		t.Fatalf("GET /architecture?view=c2 must not contain inline style attributes")
	}

	// 2. Add drifted consumer dependency -> Landscape view must render ctx-svg-edge-drift, DRIFT label, and clickable /specs/... link.
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/checkout-web",
		DisplayName:   "Checkout Web",
		DefaultBranch: "main",
		Kind:          "web",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository consumer: %v", err)
	}
	if err := repo.ReplaceRepoDependencies(ctx, "acme/checkout-web", []store.RepoDependency{
		{
			ConsumerRepoID: "acme/checkout-web",
			ProviderRepoID: "acme/payments-core",
			ContractSlug:   "payments-contract",
			PinnedSHA256:   "oldsha123456",
			Drifted:        true,
		},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies: %v", err)
	}

	code, hdr, landBody := getPage("/architecture?view=landscape")
	if code != http.StatusOK {
		t.Fatalf("GET /architecture?view=landscape status=%d", code)
	}
	if hdr.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected CSP header on landscape: %q", hdr.Get("Content-Security-Policy"))
	}
	for _, want := range []string{
		`ctx-svg-edge-drift`,
		`DRIFT: payments-contract`,
		`<a href="/acme/payments-core/specs/payments-contract" class="ctx-svg-edge-link">`,
	} {
		if !strings.Contains(landBody, want) {
			t.Fatalf("GET /architecture?view=landscape missing %q", want)
		}
	}
	if strings.Contains(landBody, `style="`) {
		t.Fatalf("GET /architecture?view=landscape must not contain inline style attributes")
	}
}
