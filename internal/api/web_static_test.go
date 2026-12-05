package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebStaticSPAFallbackAndReservedBackendPaths(t *testing.T) {
	webFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body><div id='root'>SPA</div></body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('sdd-web');")},
	}
	ts, _ := setupWebAPITestServer(t, func(d *Dependencies) {
		d.WebUI = webFS
	})

	// 1. SPA маршрут отдает index.html + заголовки безопасности.
	resp, err := http.Get(ts.URL + "/tasks/1234-5678")
	if err != nil {
		t.Fatalf("GET /tasks/1234-5678: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "SPA") {
		t.Fatalf("expected SPA index.html, got status=%d body=%s", resp.StatusCode, string(body))
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security headers: %+v", resp.Header)
	}

	// 2. Статический ассет отдается с immutable cache.
	assetResp, err := http.Get(ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatalf("GET /assets/app.js: %v", err)
	}
	assetBody, _ := io.ReadAll(assetResp.Body)
	_ = assetResp.Body.Close()
	if assetResp.StatusCode != http.StatusOK || !strings.Contains(string(assetBody), "sdd-web") {
		t.Fatalf("expected JS asset, got status=%d body=%s", assetResp.StatusCode, string(assetBody))
	}
	if !strings.Contains(assetResp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable cache control for assets, got %q", assetResp.Header.Get("Cache-Control"))
	}

	// 3. Несуществующий /api/* и зарезервированные / неочищенные пути возвращают 404, а не index.html.
	for _, p := range []string{
		"/api/v1/does-not-exist",
		"//api/v1/unknown",
		"/x/../api/v1/unknown",
		"/schemas",
		"/docs/foo",
		"/health/foo",
		"/favicon.ico",
	} {
		rResp, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		rBody, _ := io.ReadAll(rResp.Body)
		_ = rResp.Body.Close()
		if rResp.StatusCode != http.StatusNotFound || strings.Contains(string(rBody), "<!doctype html>") {
			t.Fatalf("expected 404 without HTML for %q, got status=%d body=%s", p, rResp.StatusCode, string(rBody))
		}
	}

	// 4. /health продолжает работать как API.
	healthResp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", healthResp.StatusCode)
	}
}
