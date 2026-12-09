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

func TestArchitectureSVGViewsAndSecurity(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-arch-svg"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	manifest := archManifestDTO{
		RepoID:      "semyenov/sdd-harness",
		DisplayName: "sdd-harness",
		Kind:        "platform",
		Stack:       "go",
		C1: &archC1DTO{
			System:          "sdd-harness",
			ExternalActors:  []string{"developer", "ai-agent"},
			ExternalSystems: []string{"postgres-17", "openviking"},
		},
		Containers: []archContainerDTO{
			{
				ID:          "control-plane",
				Kind:        "service",
				Stack:       "go",
				Description: "HTTP/Huma server & SSR UI",
				Exposes:     []archExposeDTO{{Slug: "action-pages", Kind: "contract"}},
			},
			{
				ID:          "ctx",
				Kind:        "cli",
				Stack:       "go",
				Description: "Developer CLI",
			},
		},
		Components: []archComponentDTO{
			{ID: "contracts", Packages: []string{"internal/contracts"}, StdlibOnly: true},
			{ID: "store", Packages: []string{"internal/store"}, AllowedImports: []string{"contracts"}},
			{ID: "api", Packages: []string{"internal/api"}, AllowedImports: []string{"contracts", "store"}},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "semyenov/sdd-harness",
		DisplayName:      "sdd-harness",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: rawManifest,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-arch-svg")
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

	// 1. Default view for single repo with C1/C2 manifest -> C1/C2 SVG diagram.
	code, hdr, body := getPage("/architecture")
	if code != http.StatusOK {
		t.Fatalf("GET /architecture status=%d", code)
	}
	if hdr.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected CSP header on /architecture: %q", hdr.Get("Content-Security-Policy"))
	}
	for _, want := range []string{
		`<svg class="tg-arch-svg"`,
		`Система и контейнеры (C1/C2)`,
		`developer`,
		`control-plane`,
		`postgres-17`,
		`href="/s/action-pages"`,
		`<details class="tg-ann-box tg-mt-24">`,
		`Экспорт диаграммы (Mermaid)`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET /architecture missing %q", want)
		}
	}
	if strings.Contains(body, `style="`) {
		t.Fatalf("GET /architecture must not contain inline style attributes")
	}

	// 2. C3 component DAG view.
	code, _, c3Body := getPage("/architecture?view=c3")
	if code != http.StatusOK {
		t.Fatalf("GET /architecture?view=c3 status=%d", code)
	}
	for _, want := range []string{
		`<svg class="tg-arch-svg"`,
		`Компоненты и зависимости (C3)`,
		`tg-svg-comp`,
		`contracts`,
		`stdlib`,
		`internal/api`,
	} {
		if !strings.Contains(c3Body, want) {
			t.Fatalf("GET /architecture?view=c3 missing %q", want)
		}
	}

	// 3. Landscape multi-repo view with drifted contract and XSS escaping.
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/billing-svc",
		DisplayName:   `billing <script>alert(1)</script>`,
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository billing: %v", err)
	}
	if err := repo.ReplaceRepoDependencies(ctx, "acme/billing-svc", []store.RepoDependency{
		{
			ConsumerRepoID: "acme/billing-svc",
			ProviderRepoID: "semyenov/sdd-harness",
			ContractSlug:   "payments-api",
			PinnedSHA256:   "sha-old",
			Drifted:        true,
		},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies: %v", err)
	}

	code, _, landBody := getPage("/architecture?view=landscape")
	if code != http.StatusOK {
		t.Fatalf("GET /architecture?view=landscape status=%d", code)
	}
	for _, want := range []string{
		`<svg class="tg-arch-svg"`,
		`tg-svg-edge is-drift`,
		`href="/s/payments-api"`,
		`DRIFT: payments-api`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	} {
		if !strings.Contains(landBody, want) {
			t.Fatalf("GET /architecture?view=landscape missing %q", want)
		}
	}
	if strings.Contains(landBody, `<script>alert(1)</script>`) {
		t.Fatalf("XSS payload was not escaped in /architecture SVG")
	}
}
