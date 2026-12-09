package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/web"
)

func TestTemplSSR_TopNavParityAndXSS(t *testing.T) {
	html := hubTopNavHTML("architecture", navShellView{
		ActorID:        "dev-1",
		ActorName:      "Alice Dev",
		CSRFToken:      "csrf-tok-123",
		InboxCount:     3,
		ProposalsCount: 2,
		AgentsCount:    4,
		AgentsState:    "waiting",
	})
	for _, want := range []string{
		`<header class="tg-topbar-wrap">`,
		`<nav class="tg-topnav" aria-label="Разделы">`,
		`></span>CTX</a>`,
		`<span class="tg-topnav-links" hx-boost="true">`,
		`id="tg-nav-inbox"`,
		`data-count="3"`,
		`id="tg-nav-agents"`,
		`data-count="4"`,
		`data-agents-state="waiting"`,
		`id="tg-nav-more-btn"`,
		`class="tg-nav-more-btn active"`,
		`popovertarget="tg-more-popover"`,
		`data-count="2"`,
		`id="tg-more-popover"`,
		`id="tg-prefs-popover"`,
		`data-logout`,
		`data-csrf-token="csrf-tok-123"`,
		`id="tg-htmx-bar"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("TopNav missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `style="`) {
		t.Fatalf("TopNav must not emit inline style attributes")
	}

	// XSS escaping check on untrusted shell fields.
	xss := hubTopNavHTML("inbox", navShellView{
		ActorID:     `id"<script>alert(1)</script>`,
		ActorName:   `<script>alert(2)</script>"'`,
		CSRFToken:   `tok" onclick="alert(3)`,
		AgentsCount: 1,
		AgentsState: `bad" onmouseover="alert(4)`,
	})
	for _, forbidden := range []string{`<script>alert(1)</script>`, `<script>alert(2)</script>`, `onclick="alert(3)`, `onmouseover="alert(4)`} {
		if strings.Contains(xss, forbidden) {
			t.Fatalf("TopNav failed to escape XSS payload %q:\n%s", forbidden, xss)
		}
	}
}

func TestTemplSSR_UIFooterParity(t *testing.T) {
	html := hubUIFooterHTML()
	for _, want := range []string{
		`<dialog id="tg-cmdk" class="tg-cmdk" aria-label="Быстрый переход">`,
		`id="tg-cmdk-input"`,
		`id="tg-cmdk-list"`,
		`<span class="tg-kbd">g</span>`,
		`<span class="tg-kbd">a</span>`,
		`id="tg-sse-toast"`,
		`<script src="` + uiAssets.htmx.path + `"></script>`,
		`htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;`,
		`<script src="` + uiAssets.uiEnhance.path + `"></script>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("UIFooter missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `style="`) {
		t.Fatalf("UIFooter must not emit inline style attributes")
	}
}

func TestTemplSSR_TOCMobileAndDesktop(t *testing.T) {
	if got := renderTOCMobileHTML(nil); got != "" {
		t.Fatalf("expected empty mobile TOC for empty items, got %q", got)
	}
	if got := renderTOCDesktopHTML(nil); got != "" {
		t.Fatalf("expected empty desktop TOC for empty items, got %q", got)
	}

	items := []web.TOCHeading{
		{ID: "overview", Text: "Overview", Level: 2},
		{ID: `sec"><script>alert(1)</script>`, Text: `<script>alert(2)</script> & Details`, Level: 3},
	}
	mob := renderTOCMobileHTML(items)
	desk := renderTOCDesktopHTML(items)

	for _, want := range []string{
		`<details class="tg-toc-mobile">`,
		`Оглавление (2)`,
		`<li class="tg-toc-l2"><a href="#overview">Overview</a></li>`,
		`<li class="tg-toc-l3">`,
	} {
		if !strings.Contains(mob, want) {
			t.Fatalf("TOCMobile missing %q:\n%s", want, mob)
		}
	}
	for _, want := range []string{
		`<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">`,
		`<h2 class="tg-aside-title">Оглавление</h2>`,
		`<li class="tg-toc-l2"><a href="#overview">Overview</a></li>`,
		`<li class="tg-toc-l3">`,
	} {
		if !strings.Contains(desk, want) {
			t.Fatalf("TOCDesktop missing %q:\n%s", want, desk)
		}
	}
	for _, out := range []string{mob, desk} {
		if strings.Contains(out, `<script>alert(`) {
			t.Fatalf("TOC failed to escape XSS payload:\n%s", out)
		}
		if strings.Contains(out, `style="`) {
			t.Fatalf("TOC must not emit inline style attributes")
		}
	}
}

func TestTemplSSR_BaseLayoutAndLoginIsolation(t *testing.T) {
	var loginBuf bytes.Buffer
	if err := views.LoginPage(uiAssets.viewPaths()).Render(context.Background(), &loginBuf); err != nil {
		t.Fatalf("render LoginPage: %v", err)
	}
	loginHTML := loginBuf.String()
	for _, want := range []string{
		`<!doctype html>`,
		`<title>Вход — CTX</title>`,
		`sdd_theme`,
		`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`,
		`id="login-form"`,
		`<label class="tg-field-label" for="token-input">`,
		`ctx setup`,
	} {
		if !strings.Contains(loginHTML, want) {
			t.Fatalf("LoginPage missing %q:\n%s", want, loginHTML)
		}
	}
	for _, forbidden := range []string{
		`data-stream-epoch`,
		`data-count=`,
		`data-agents-state=`,
		`data-logout`,
		`localStorage.setItem`,
		`sessionStorage`,
		`style="`,
	} {
		if strings.Contains(loginHTML, forbidden) {
			t.Fatalf("LoginPage must not contain %q", forbidden)
		}
	}

	var authBuf bytes.Buffer
	shell := views.NavShell{
		ActorID:      "admin-1",
		ActorName:    "Admin",
		StreamEpoch:  "epoch-42",
		StreamCursor: 99,
	}
	if err := views.BaseLayout(views.LayoutConfig{
		Title:          "Test — CTX",
		ActiveNav:      "team",
		Shell:          &shell,
		Assets:         uiAssets.viewPaths(),
		DisableHistory: true,
	}).Render(context.Background(), &authBuf); err != nil {
		t.Fatalf("render BaseLayout: %v", err)
	}
	authHTML := authBuf.String()
	for _, want := range []string{
		`<title>Test — CTX</title>`,
		`data-stream-epoch="epoch-42"`,
		`data-stream-cursor="99"`,
		`hx-history="false"`,
		`id="tg-cmdk"`,
	} {
		if !strings.Contains(authHTML, want) {
			t.Fatalf("BaseLayout missing %q:\n%s", want, authHTML)
		}
	}
	if strings.Contains(authHTML, `style="`) {
		t.Fatalf("BaseLayout must not emit inline style attributes")
	}
}

func TestTemplSSR_AgentsPageHTTPAndParity(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-templ-admin"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "wt-templ-1",
		RepoName:        "sdd-harness",
		Branch:          "feat/templ-pilot",
		ActorID:         "admin-1",
		AgentKind:       "codex",
		SessionID:       "sess-templ-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWaitingHuman,
		TaskProgress:    "3/6",
		ActivitySummary: "editing layout.templ",
		ConflictSummary: "internal/api/page_templates.go",
	}, 30*time.Minute, false, true); err != nil {
		t.Fatalf("AcquireOrHeartbeatAgentLease: %v", err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Unauthenticated GET /agents renders LoginPage with strict CSP and no-store.
	code, hdr, body := editorialGetHTML(t, ts, "/agents", nil)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("unauth /agents bad headers code=%d csp=%q cc=%q", code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	if !strings.Contains(body, `id="login-form"`) || strings.Contains(body, `feat/templ-pilot`) {
		t.Fatalf("unauth /agents did not isolate login page")
	}

	// Authenticated GET /agents?filter=waiting renders AgentsPage via BaseLayout.
	cookie, _ := actorLoginCookieSession(t, ts, "tok-templ-admin")
	code, hdr, body = editorialGetHTML(t, ts, "/agents?filter=waiting", []*http.Cookie{cookie})
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("auth /agents bad headers code=%d csp=%q cc=%q", code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	for _, want := range []string{
		`<title>Агенты — CTX</title>`,
		`data-stream-epoch=`,
		`id="agents-filter-tabs"`,
		`hx-select-oob="#agents-filter-tabs"`,
		`id="agents-list-wrap"`,
		`feat/templ-pilot`,
		`<progress class="tg-agent-progress-bar" value="3" max="6"`,
		`Конфликт файлов:`,
		`action="/leases/release"`,
		`<input type="hidden" name="return_to" value="/agents?filter=waiting">`,
		`id="tg-cmdk"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("auth /agents missing %q", want)
		}
	}
	if strings.Contains(body, `style="`) {
		t.Fatalf("auth /agents must not emit inline style attributes")
	}
}

func TestTemplSSR_NoManualBuilderHTMLOrDeadHelpers(t *testing.T) {
	raw, err := os.ReadFile("page_templates.go")
	if err != nil {
		t.Fatalf("read page_templates.go: %v", err)
	}
	src := string(raw)
	for _, forbidden := range []string{
		`htmxJS`,
		`"baseCSS":`,
		`loginPageTmpl`,
		`<header class="tg-topbar-wrap">`,
		`<dialog id="tg-cmdk"`,
	} {
		if strings.Contains(src, forbidden) {
			t.Fatalf("page_templates.go still contains removed/manual snippet %q", forbidden)
		}
	}
}
