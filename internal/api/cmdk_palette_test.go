package api_test

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
)

func TestCmdkPalette_LayoutHighlightAndFooter(t *testing.T) {
	cssBytes, err := os.ReadFile("templates/styles.css")
	if err != nil {
		t.Fatalf("read styles.css: %v", err)
	}
	css := string(cssBytes)
	for _, needle := range []string{
		".ctx-cmdk",
		".ctx-cmdk-item",
		".ctx-cmdk-meta",
		".ctx-cmdk-group",
	} {
		if !strings.Contains(css, needle) {
			t.Fatalf("styles.css missing expected rule %q", needle)
		}
	}

	js := api.UIEnhanceJS()
	for _, needle := range []string{
		"function appendHighlightedText(",
		`mark.className = "ctx-cmdk-mark"`,
		`sub.className = "ctx-cmdk-subtitle"`,
		`cmdkList.scrollTop = 0`,
		`el.addEventListener("mouseenter"`,
	} {
		if !strings.Contains(js, needle) {
			t.Fatalf("ui_enhance.js missing expected snippet %q", needle)
		}
	}

	srv, _, _, _ := setupTestServer(t)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/inbox", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /inbox: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	body := string(bodyBytes)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /inbox status = %d, want 200", resp.StatusCode)
	}
	for _, needle := range []string{
		`<dialog id="ctx-cmdk"`,
		`выбор`,
		`Enter</kbd> открыть`,
		`Esc</kbd> закрыть`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("/inbox HTML missing expected cmdk footer snippet %q", needle)
		}
	}
}
