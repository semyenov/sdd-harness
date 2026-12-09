package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExportOpenAPI30(t *testing.T) {
	raw, err := ExportOpenAPI30("0.1.0")
	if err != nil {
		t.Fatalf("ExportOpenAPI30: %v", err)
	}

	var doc struct {
		OpenAPI string                     `json:"openapi"`
		Info    struct{ Title string }     `json:"info"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal exported openapi: %v", err)
	}
	if doc.OpenAPI != "3.0.3" {
		t.Fatalf("openapi version = %q, want 3.0.3", doc.OpenAPI)
	}
	if doc.Info.Title != "CTX Hub API" {
		t.Fatalf("info.title = %q, want CTX Hub API", doc.Info.Title)
	}

	requiredPaths := []string{
		"/health",
		"/api/v1/me",
		"/api/v1/leases/heartbeat",
		"/api/v1/leases",
		"/api/v1/admissions",
		"/api/v1/search",
		"/api/v1/specs",
		"/api/v1/proposals",
		"/api/v1/context/pack",
	}
	for _, p := range requiredPaths {
		if _, ok := doc.Paths[p]; !ok {
			t.Errorf("exported openapi missing required path %q", p)
		}
	}

	// Verify deterministic export: second call must match byte-for-byte.
	raw2, err := ExportOpenAPI30("0.1.0")
	if err != nil {
		t.Fatalf("ExportOpenAPI30 second call: %v", err)
	}
	if !bytes.Equal(raw, raw2) {
		t.Fatalf("ExportOpenAPI30 output is not deterministic")
	}

	// Verify committed api/openapi.json matches exported OpenAPI 3.0.3 without drift.
	committedPath := filepath.Join("..", "..", "api", "openapi.json")
	committed, err := os.ReadFile(committedPath)
	if err != nil {
		t.Fatalf("read %s: %v", committedPath, err)
	}
	if !bytes.Equal(bytes.TrimSpace(raw), bytes.TrimSpace(committed)) {
		t.Fatalf("api/openapi.json is out of date; run `make gen-hubclient`")
	}
}
