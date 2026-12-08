package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestDistributionRoutesVersionInstallAndDownloads(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ctx-darwin-arm64"), []byte("fake-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(strings.Repeat("a", 64)+"  ctx-darwin-arm64\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	registerDistributionRoutes(r, dir)

	// 1. /api/v1/version
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/version", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/v1/version status=%d", rec.Code)
	}
	var ver struct {
		Version            string   `json:"version"`
		DownloadsAvailable bool     `json:"downloads_available"`
		Platforms          []string `json:"platforms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ver); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	if !ver.DownloadsAvailable || len(ver.Platforms) != 1 || ver.Platforms[0] != "darwin-arm64" {
		t.Fatalf("unexpected version response: %+v", ver)
	}

	// 2. /install.sh
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://ctx.team.internal/install.sh", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ctx.team.internal") {
		t.Fatalf("/install.sh failed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Valid /downloads/ctx-darwin-arm64
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/downloads/ctx-darwin-arm64", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "fake-binary" {
		t.Fatalf("/downloads/ctx-darwin-arm64 status=%d body=%q", rec.Code, rec.Body.String())
	}

	// 4. Path traversal / invalid name rejected
	for _, bad := range []string{"/downloads/..%2Fsecret", "/downloads/evil.sh"} {
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, bad, nil))
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Fatalf("expected 400/404 for %s, got %d", bad, rec.Code)
		}
	}
}
