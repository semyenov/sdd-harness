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

	extractBlock := func(selector string) string {
		t.Helper()
		idx := strings.Index(cssBody, "\n"+selector)
		if idx >= 0 {
			idx++
		} else if strings.HasPrefix(cssBody, selector) {
			idx = 0
		}
		if idx < 0 {
			t.Fatalf("styles.css missing block %q", selector)
		}
		openIdx := strings.Index(cssBody[idx:], "{")
		if openIdx < 0 {
			t.Fatalf("styles.css block %q missing opening brace", selector)
		}
		depth := 0
		for i := idx + openIdx; i < len(cssBody); i++ {
			switch cssBody[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return cssBody[idx : i+1]
				}
			}
		}
		t.Fatalf("styles.css block %q has unbalanced braces", selector)
		return ""
	}

	// Wave 1: Compact chrome, universal cards, unified 32px toolbars, dashed empty-state cards.
	checks := []struct {
		selector string
		wants    []string
	}{
		{
			selector: ".tg-topnav {",
			wants:    []string{"padding: 6px 20px;", "font-size: 13px;", "gap: 10px;", "flex-wrap: nowrap;"},
		},
		{
			selector: ".tg-aside {",
			wants:    []string{"top: 56px;", "max-height: calc(100vh - 72px);"},
		},
		{
			selector: "main.tg-shell {",
			wants:    []string{"padding: var(--space-4) var(--space-5) 80px;"},
		},
		{
			selector: ".tg-page-head {",
			wants:    []string{"margin-bottom: var(--space-3);"},
		},
		{
			selector: ".tg-page-head h1.tg-title {",
			wants:    []string{"font-size: clamp(21px, 1.8vw, 24px);", "margin-bottom: 2px;"},
		},
		{
			selector: ".tg-page-head .tg-subtitle {",
			wants:    []string{"font-size: 13px;"},
		},
		{
			selector: ".tg-detail-head {",
			wants:    []string{"margin-bottom: 14px;"},
		},
		{
			selector: ".tg-ucard-head {",
			wants:    []string{"padding: 7px 16px;", "min-height: 32px;", "font-size: 12px;"},
		},
		{
			selector: ".tg-ucard-body {",
			wants:    []string{"padding: 12px 16px;", "gap: 8px;"},
		},
		{
			selector: ".tg-ucard-foot {",
			wants:    []string{"padding: 7px 16px;", "font-size: 12px;"},
		},
		{
			selector: ".tg-ucard.tg-ucard-compact .tg-ucard-head {",
			wants:    []string{"padding: 6px 14px;", "min-height: 28px;"},
		},
		{
			selector: ".tg-ucard.tg-ucard-compact .tg-ucard-body {",
			wants:    []string{"padding: 9px 14px;", "gap: 5px;"},
		},
		{
			selector: ".tg-ucard.tg-ucard-compact .tg-ucard-foot {",
			wants:    []string{"padding: 6px 14px;"},
		},
		{
			selector: ".tg-filters-stack {",
			wants:    []string{"gap: 6px;", "margin-bottom: var(--space-3);"},
		},
		{
			selector: ".tg-tabs {",
			wants:    []string{"min-height: 32px;", "padding: 2px;", "box-shadow: none;"},
		},
		{
			selector: ".tg-tab {",
			wants:    []string{"min-height: 26px;", "padding: 3px 10px;"},
		},
		{
			selector: ".tg-search-bar input.tg-input {",
			wants:    []string{"min-height: 32px;", "height: 32px;"},
		},
		{
			selector: ".tg-btn.tg-btn-search {",
			wants:    []string{"min-height: 32px;", "height: 32px;"},
		},
		{
			selector: ".tg-subfilter .tg-chip {",
			wants:    []string{"min-height: 26px;"},
		},
		{
			selector: ".tg-banner.neutral {",
			wants:    []string{"background: transparent;", "padding-inline: 0;"},
		},
		{
			selector: "#inbox-region > .tg-banner.neutral,",
			wants: []string{
				"#tasks-list-wrap > .tg-banner.neutral",
				"#agents-list-wrap > .tg-banner.neutral",
				"#proposals-region > .tg-banner.neutral",
				"#specs-region > .tg-banner.neutral",
				"#events-region > .tg-banner.neutral",
				"padding: 20px 22px;",
				"border: 1px dashed var(--border-strong);",
				"border-radius: var(--radius-lg);",
				"background: var(--card);",
			},
		},
		// Wave 2: Structured detail cards, sidebar cards, messages, doc tabs, options, team panel.
		{
			selector: ".tg-aside-card {",
			wants:    []string{"border: 1px solid var(--border);", "padding: 0;", "overflow: hidden;", "background: var(--card);", "box-shadow: none;"},
		},
		{
			selector: ".tg-aside-head {",
			wants:    []string{"padding: 8px 14px;", "border-bottom: 1px solid var(--border);", "background: var(--surface);"},
		},
		{
			selector: ".tg-aside-body {",
			wants:    []string{"padding: 12px 14px;"},
		},
		{
			selector: ".tg-aside-card:not(:has(> .tg-aside-head)) {",
			wants:    []string{"padding: 12px 14px;"},
		},
		{
			selector: ".tg-doc-card.tg-ucard {",
			wants:    []string{"padding: 0;", "overflow: hidden;", "border: 1px solid var(--border);", "box-shadow: none;"},
		},
		{
			selector: ".tg-msg {",
			wants:    []string{"padding: 0;", "overflow: hidden;", "border: 1px solid var(--border);", "background: var(--card);"},
		},
		{
			selector: ".tg-msg-head {",
			wants:    []string{"padding: 7px 14px;", "border-bottom: 1px solid var(--border);", "background: var(--surface);"},
		},
		{
			selector: ".tg-msg-body {",
			wants:    []string{"padding: 12px 14px;"},
		},
		{
			selector: ".tg-msg-foot {",
			wants:    []string{"padding: 7px 14px;", "border-top: 1px solid var(--border);", "background: var(--surface);"},
		},
		{
			selector: ".tg-doc-tabs {",
			wants:    []string{"padding: 3px;", "background: var(--surface);", "border: 1px solid var(--border);"},
		},
		{
			selector: "label.tg-option,",
			wants:    []string{".tg-opt", "border: 1px solid var(--border);"},
		},
		{
			selector: ".tg-team-add-panel.tg-ucard {",
			wants:    []string{"padding: 0;", "overflow: hidden;"},
		},
		{
			selector: ".tg-team-input,",
			wants:    []string{"height: 32px;"},
		},
	}

	for _, tc := range checks {
		block := extractBlock(tc.selector)
		for _, want := range tc.wants {
			if !strings.Contains(block, want) {
				t.Errorf("CSS block %q missing %q:\n%s", tc.selector, want, block)
			}
		}
	}

	// Soft-UI invariant: zero directional left accent stripes anywhere in styles.css.
	for _, line := range strings.Split(cssBody, "\n") {
		if strings.Contains(line, "border-left") && !strings.Contains(line, "solid transparent") {
			t.Errorf("unexpected directional border in styles.css: %s", line)
		}
	}

	// Empty /agents renders inside #agents-list-wrap with .tg-banner.neutral and zero inline style="".
	cookies := editorialLoginCookie(t, ts, "compact-admin-tok")
	code, hdr, agentsHTML := editorialGetHTML(t, ts, "/agents", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /agents status=%d", code)
	}
	if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /agents unexpected security headers csp=%q cc=%q", hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	for _, want := range []string{`id="agents-list-wrap"`, `class="tg-banner neutral"`} {
		if !strings.Contains(agentsHTML, want) {
			t.Fatalf("empty GET /agents missing %q", want)
		}
	}
	if strings.Contains(strings.ToLower(agentsHTML), `style="`) {
		t.Fatalf("empty GET /agents must not contain inline style attribute")
	}
}
