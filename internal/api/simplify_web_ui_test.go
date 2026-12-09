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

func newSimplifyWebUITestServer(t *testing.T) (*httptest.Server, *store.MemoryStore, string) {
	t.Helper()
	ctx := context.Background()
	repo := store.NewMemoryStore()
	adminToken := "tok-simplify-admin"
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken(adminToken),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo, adminToken
}

func TestSimplifyWebUI_TopNavMoreMenuAndCmdK(t *testing.T) {
	ts, _, adminToken := newSimplifyWebUITestServer(t)
	cookie, _ := actorLoginCookieSession(t, ts, adminToken)

	cookies := []*http.Cookie{cookie}

	for _, path := range []string{"/inbox", "/tasks", "/specs", "/architecture"} {
		code, _, body := editorialGetHTML(t, ts, path, cookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		start := strings.Index(body, `<header class="tg-topbar-wrap">`)
		end := strings.Index(body, `</header>`)
		if start < 0 || end <= start {
			t.Fatalf("GET %s missing topbar header", path)
		}
		header := body[start : end+len("</header>")]

		linksStart := strings.Index(header, `<span class="tg-topnav-links"`)
		moreStart := strings.Index(header, `id="tg-more-popover"`)
		if linksStart < 0 || moreStart < 0 || moreStart <= linksStart {
			t.Fatalf("GET %s missing primary links or tg-more-popover in header: %s", path, header)
		}
		if !strings.Contains(header, `popovertarget="tg-more-popover"`) {
			t.Fatalf("GET %s header missing popovertarget=\"tg-more-popover\"", path)
		}
		primaryHTML := header[linksStart:moreStart]
		moreHTML := header[moreStart:]

		for _, want := range []string{`href="/inbox"`, `href="/tasks"`, `href="/specs"`, `href="/agents"`} {
			if !strings.Contains(primaryHTML, want) {
				t.Fatalf("GET %s primary nav missing %s", path, want)
			}
		}
		for _, want := range []string{`href="/proposals"`, `href="/architecture"`, `href="/events"`, `href="/team"`} {
			if strings.Contains(primaryHTML, want) {
				t.Fatalf("GET %s secondary link %s must be inside tg-nav-more, not primary nav", path, want)
			}
			if !strings.Contains(moreHTML, want) {
				t.Fatalf("GET %s tg-nav-more missing %s", path, want)
			}
		}
	}

	// CSS: .tg-topnav must NOT have overflow: hidden (so dropdown is not clipped)
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET styles status=%d", cssCode)
	}
	idx := strings.Index(cssBody, "\n.tg-topnav {")
	if idx < 0 {
		t.Fatalf("styles.css missing .tg-topnav block")
	}
	closeIdx := strings.Index(cssBody[idx:], "}")
	topnavBlock := cssBody[idx : idx+closeIdx+1]
	if strings.Contains(topnavBlock, "overflow: hidden") {
		t.Fatalf(".tg-topnav must not contain overflow: hidden:\n%s", topnavBlock)
	}
	if !strings.Contains(cssBody, "anchor-name: --tg-nav-more") || !strings.Contains(cssBody, "position-anchor: --tg-nav-more") {
		t.Fatalf("styles.css must anchor .tg-popover.tg-nav-more-menu to .tg-nav-more-btn")
	}

	// JS: Command Palette includes /architecture and #tg-more-popover positions under #tg-nav-more-btn
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK {
		t.Fatalf("GET ui_enhance.js status=%d", jsCode)
	}
	if !strings.Contains(jsBody, `href: "/architecture"`) {
		t.Fatalf("ui_enhance.js Command Palette missing /architecture")
	}
	if !strings.Contains(jsBody, "positionNavMore") || !strings.Contains(jsBody, "getBoundingClientRect") {
		t.Fatalf("ui_enhance.js must compute #tg-more-popover position via positionNavMore and getBoundingClientRect")
	}
}

func TestSimplifyWebUI_StripProposalYAMLFrontmatter(t *testing.T) {
	fencedMD := strings.Join([]string{
		"# CHECKPOINT 1 (План): demo",
		"",
		"## Документ: proposal.md",
		"",
		"```yaml",
		"---",
		"wave: 2",
		"depends_on:",
		"  - base-wave",
		"owned_paths:",
		"  - internal/api/",
		"  - cmd/ctx/",
		"---",
		"```",
		"",
		"# Proposal: Demo Change",
		"",
		"Body text.",
		"",
		"## Документ: design.md",
		"",
		"# Design",
	}, "\n")

	_, sections, _, err := splitActionPageDocumentSections(fencedMD, "")
	if err != nil {
		t.Fatalf("splitActionPageDocumentSections error: %v", err)
	}
	if len(sections) != 2 {
		t.Fatalf("expected 2 sections, got %d", len(sections))
	}
	propHTML := string(sections[0].BodyHTML)
	if strings.Contains(propHTML, "owned_paths:") || strings.Contains(propHTML, "depends_on:") {
		t.Fatalf("rendered proposal HTML must not show raw YAML frontmatter:\n%s", propHTML)
	}
	for _, want := range []string{"tg-doc-meta-strip", "Волна 2", "base-wave", "Затрагивает путей: 2", "Proposal: Demo Change"} {
		if !strings.Contains(propHTML, want) {
			t.Fatalf("rendered proposal HTML missing %q:\n%s", want, propHTML)
		}
	}

	rawMD := "---\nwave: 1\nowned_paths:\n  - README.md\n---\n\n# Proposal: Raw"
	metaHTML, cleaned := stripProposalFrontmatterForDisplay(rawMD)
	if !strings.Contains(string(metaHTML), "Волна 1") {
		t.Fatalf("expected wave 1 in meta strip, got %q", metaHTML)
	}
	if strings.Contains(cleaned, "owned_paths:") || !strings.Contains(cleaned, "# Proposal: Raw") {
		t.Fatalf("unexpected cleaned markdown: %q", cleaned)
	}
}

func TestSimplifyWebUI_SpecsDetailArchitectureAndLogin(t *testing.T) {
	ts, repo, adminToken := newSimplifyWebUITestServer(t)
	ctx := context.Background()

	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/payments-api/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Payments API",
		BodyText:    "# Payments API\n\nContract body.",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}
	sp, _, err := repo.UpsertSpec(ctx, "payments-api", "Payments API", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatalf("UpsertSpec: %v", err)
	}
	if _, err := repo.ApproveSpec(ctx, sp.Slug, sp.CurrentSHA256, sp.Revision, "admin-1"); err != nil {
		t.Fatalf("ApproveSpec: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:             "billing-svc",
		DisplayName:        "Billing Service",
		Kind:               "service",
		Stack:              "go",
		DefaultBranch:      "main",
		ArchitectureSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "payments-svc",
		DisplayName:   "Payments Service",
		Kind:          "service",
		Stack:         "go",
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertRepository payments-svc: %v", err)
	}
	if err := repo.ReplaceRepoDependencies(ctx, "billing-svc", []store.RepoDependency{{
		ConsumerRepoID: "billing-svc",
		ProviderRepoID: "payments-svc",
		ContractSlug:   "payments-api",
		PinnedSHA256:   "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		Drifted:        true,
	}}); err != nil {
		t.Fatalf("ReplaceRepoDependencies: %v", err)
	}

	// Unauthenticated login hint
	code, _, loginBody := editorialGetHTML(t, ts, "/inbox", nil)
	if code != http.StatusOK || !strings.Contains(loginBody, "ctx setup") {
		t.Fatalf("login page missing ctx setup hint (status=%d)", code)
	}

	cookie, _ := actorLoginCookieSession(t, ts, adminToken)
	cookies := []*http.Cookie{cookie}

	// /specs: collapsed maintainers <details> and no ShortSHA copy button in list cards
	code, _, specsBody := editorialGetHTML(t, ts, "/specs", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /specs status=%d", code)
	}
	if !strings.Contains(specsBody, `<details class="tg-ann-box tg-maint-details">`) {
		t.Fatalf("/specs must collapse maintainers in <details>")
	}
	if strings.Contains(specsBody, `data-copy-text="`+sp.CurrentSHA256+`"`) {
		t.Fatalf("/specs list cards must not render ShortSHA copy button")
	}

	// /s/payments-api: Russian status label and no duplicate footer SHA-256
	code, _, detailBody := editorialGetHTML(t, ts, "/s/payments-api", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /s/payments-api status=%d", code)
	}
	if !strings.Contains(detailBody, "Утверждена") {
		t.Fatalf("/s/payments-api must show Russian status label Утверждена")
	}
	if strings.Contains(detailBody, "SHA-256 спецификации:") {
		t.Fatalf("/s/payments-api must not duplicate SHA-256 in footer")
	}

	// /architecture: clickable /s/<slug>, Mermaid in <details>, no Manifest SHA-256
	code, _, archBody := editorialGetHTML(t, ts, "/architecture", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /architecture status=%d", code)
	}
	for _, want := range []string{`href="/s/payments-api"`, `<details class="tg-ann-box tg-mt-24">`, "Экспорт диаграммы (Mermaid)", "Контракт устарел"} {
		if !strings.Contains(archBody, want) {
			t.Fatalf("/architecture missing %q", want)
		}
	}
	if strings.Contains(archBody, "Manifest SHA-256") {
		t.Fatalf("/architecture must not render Manifest SHA-256")
	}
}
