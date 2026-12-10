package api

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
)

func TestUITokenBridgeInInputCSS(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("ui", "input.css"))
	if err != nil {
		t.Fatalf("read ui/input.css: %v", err)
	}
	css := string(raw)
	requiredTokens := []string{
		"--color-primary:",
		"--color-primary-foreground:",
		"--color-secondary:",
		"--color-secondary-foreground:",
		"--color-muted:",
		"--color-muted-foreground:",
		"--color-destructive:",
		"--color-destructive-foreground:",
		"--color-popover:",
		"--color-popover-foreground:",
		"--color-background:",
		"--color-foreground:",
		"--color-input:",
		"--color-ring:",
	}
	for _, token := range requiredTokens {
		if !strings.Contains(css, token) {
			t.Errorf("ui/input.css missing semantic token %q", token)
		}
	}

	compiled, err := os.ReadFile(filepath.Join("templates", "styles.css"))
	if err != nil {
		t.Fatalf("read templates/styles.css: %v", err)
	}
	if len(compiled) == 0 {
		t.Fatalf("templates/styles.css is empty")
	}
}

func TestContentHeaderOmitsDuplicatePillsAndManualRefresh(t *testing.T) {
	var buf bytes.Buffer
	shell := views.NavShell{
		InboxCount:      3,
		AgentsCount:     2,
		BreadcrumbTitle: "T-42",
	}
	if err := views.ContentHeader("tasks", shell).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render ContentHeader: %v", err)
	}
	html := buf.String()

	for _, forbidden := range []string{
		"Входящие: 3",
		"Агенты: 2",
		`aria-label="Обновить страницу"`,
		`href=""`,
	} {
		if strings.Contains(html, forbidden) {
			t.Errorf("ContentHeader must not contain %q", forbidden)
		}
	}

	for _, required := range []string{
		"data-open-cmdk",
		`data-theme-cycle="true"`,
		`id="ctx-notif-center"`,
	} {
		if !strings.Contains(html, required) {
			t.Errorf("ContentHeader missing expected control %q", required)
		}
	}
}

func TestSSERefreshUsesMorphOuterHTMLAndSyncsSidebarBadge(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("templates", "ui", "30_sse_refresh.js"))
	if err != nil {
		t.Fatalf("read templates/ui/30_sse_refresh.js: %v", err)
	}
	js := string(raw)

	if !strings.Contains(js, `swap: "morph:outerHTML"`) {
		t.Errorf("30_sse_refresh.js softRefreshList must use swap: \"morph:outerHTML\"")
	}
	if !strings.Contains(js, "curEl.replaceChildren(...importedNavChildren)") {
		t.Errorf("30_sse_refresh.js syncNavCountersFromHTML must update visible sidebar badge children")
	}
}
