package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTopNavAndCmdkPolish(t *testing.T) {
	t.Parallel()

	cssRaw, err := os.ReadFile(filepath.Join("templates", "styles.css"))
	if err != nil {
		t.Fatalf("read styles.css: %v", err)
	}
	css := string(cssRaw)
	for _, want := range []string{
		".tg-topnav .tg-brand::after",
		".tg-nav-more-btn,\n.tg-prefs-btn",
		"background: var(--accent-soft);",
		"flex-shrink: 0;",
		"text-overflow: ellipsis;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing expected TopNav/Cmd+K polish rule %q", want)
		}
	}
	if strings.Contains(css, "box-shadow: inset 2px 0 0 var(--accent);") {
		t.Errorf("styles.css should not use curved left inset shadow on .tg-cmdk-item.is-active")
	}

	jsRaw, err := os.ReadFile(filepath.Join("templates", "ui_enhance.js"))
	if err != nil {
		t.Fatalf("read ui_enhance.js: %v", err)
	}
	if !strings.Contains(string(jsRaw), `el.textContent = "\u2318K";`) {
		t.Errorf("ui_enhance.js should display ⌘K shortcut on macOS")
	}
}
