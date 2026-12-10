package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncRepoManifestIncludesSpecs(t *testing.T) {
	dir := t.TempDir()
	archPath := filepath.Join(dir, "openspec", "architecture.yaml")
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		t.Fatal(err)
	}
	archYAML := "schema_version: v1\nrepo_id: acme/demo-service\ndisplay_name: Demo Service\nkind: service\nstack: go\n"
	if err := os.WriteFile(archPath, []byte(archYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	spec1Dir := filepath.Join(dir, "openspec", "specs", "auth")
	spec2Dir := filepath.Join(dir, "openspec", "specs", "billing")
	if err := os.MkdirAll(spec1Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(spec2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spec1Dir, "spec.md"), []byte("# Auth Capability\n\nDetails.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spec2Dir, "spec.md"), []byte("No heading here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotReq RegisterRepoRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/register" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"repository":{"repo_id":"acme/demo-service"},"dependencies":[],"drifted_count":0}`))
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok")
	if _, err := SyncRepoManifest(context.Background(), cl, dir); err != nil {
		t.Fatalf("SyncRepoManifest: %v", err)
	}
	if len(gotReq.Specs) != 2 {
		t.Fatalf("expected 2 specs, got %d: %+v", len(gotReq.Specs), gotReq.Specs)
	}
	if gotReq.Specs[0].Slug != "auth" || gotReq.Specs[0].Title != "Auth Capability" {
		t.Fatalf("unexpected spec[0]: %+v", gotReq.Specs[0])
	}
	if gotReq.Specs[1].Slug != "billing" || gotReq.Specs[1].Title != "billing" {
		t.Fatalf("unexpected spec[1]: %+v", gotReq.Specs[1])
	}
}
