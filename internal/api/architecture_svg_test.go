package api

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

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
		`<svg class="ctx-arch-svg"`,
		`Система и контейнеры (C1/C2)`,
		`developer`,
		`control-plane`,
		`postgres-17`,
		`href="/semyenov/sdd-harness/specs/action-pages"`,
		`x-data="sidebarNav"`,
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
		`<svg class="ctx-arch-svg"`,
		`Компоненты и зависимости (C3)`,
		`ctx-svg-comp`,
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
		`<svg class="ctx-arch-svg"`,
		`ctx-svg-edge is-drift`,
		`href="/semyenov/sdd-harness/specs/payments-api"`,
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

func TestRenderC2SVGWrapsLongContainerDescription(t *testing.T) {
	repo := store.RepositoryRecord{
		RepoID:        "semyenov/sdd-harness",
		DisplayName:   "sdd-harness",
		DefaultBranch: "main",
		Kind:          "platform",
		Stack:         "go",
	}
	manifest := &archManifestDTO{
		RepoID:      repo.RepoID,
		DisplayName: repo.DisplayName,
		C1: &archC1DTO{
			System:          "sdd-harness",
			ExternalActors:  []string{"developer"},
			ExternalSystems: []string{"postgres-17"},
		},
		Containers: []archContainerDTO{
			{
				ID:          "control-plane",
				Kind:        "service",
				Stack:       "go",
				Description: "HTTP/Huma REST API server, SSR web UI, MCP server, River background workers, OpenViking governance sync, and installer hosting",
				Exposes:     []archExposeDTO{{Slug: "action-pages", Kind: "contract"}},
			},
			{
				ID:          "unbroken-token",
				Kind:        "worker",
				Stack:       "go",
				Description: strings.Repeat("a", 120),
			},
		},
	}

	svg := renderC2SVG(repo, manifest, []store.RepositoryRecord{repo})

	descRe := regexp.MustCompile(`<text class="ctx-svg-desc" x="\d+" y="(\d+)">(.*?)</text>`)
	tspanRe := regexp.MustCompile(`<tspan x="\d+" dy="(\d+)">(.*?)</tspan>`)
	pillRe := regexp.MustCompile(`<rect class="ctx-svg-contract-pill" x="\d+" y="(\d+)"`)

	descMatches := descRe.FindAllStringSubmatch(svg, -1)
	if len(descMatches) != 2 {
		t.Fatalf("expected 2 ctx-svg-desc elements, got %d", len(descMatches))
	}

	for idx, dm := range descMatches {
		tspans := tspanRe.FindAllStringSubmatch(dm[2], -1)
		if len(tspans) != 2 {
			t.Fatalf("container %d: expected 2 <tspan> lines for long description, got %d (%q)", idx, len(tspans), dm[2])
		}
		if tspans[0][1] != "0" || tspans[1][1] != "15" {
			t.Fatalf("container %d: unexpected tspan dy values: line0=%q line1=%q", idx, tspans[0][1], tspans[1][1])
		}
		for li, ts := range tspans {
			line := html.UnescapeString(ts[2])
			if n := utf8.RuneCountInString(line); n == 0 || n > 60 {
				t.Fatalf("container %d line %d: length %d out of bounds (1..60): %q", idx, li, n, line)
			}
		}
		if !strings.HasSuffix(html.UnescapeString(tspans[1][2]), "...") {
			t.Fatalf("container %d: expected truncated second line to end with ellipsis, got %q", idx, tspans[1][2])
		}
	}

	// Verify exposed contract pill for control-plane is positioned below line 2 of wrapped description.
	descY, err := strconv.Atoi(descMatches[0][1])
	if err != nil {
		t.Fatalf("parse descY: %v", err)
	}
	pillMatch := pillRe.FindStringSubmatch(svg)
	if len(pillMatch) < 2 {
		t.Fatalf("expected ctx-svg-contract-pill in C2 SVG")
	}
	pillY, err := strconv.Atoi(pillMatch[1])
	if err != nil {
		t.Fatalf("parse pillY: %v", err)
	}
	if pillY <= descY+15 {
		t.Fatalf("expected contract pill y (%d) to be below wrapped second line (%d)", pillY, descY+15)
	}
}
