package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

func setupBlastRadiusWorktree(t *testing.T, changeSlug, capSlug string) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	dir := t.TempDir()

	archYAML := `schema_version: v1
repo_id: acme/payments-core
display_name: Payments Core
kind: service
stack: go
default_branch: main
containers:
  - id: payments-api-svc
    kind: service
    stack: go
    description: Core payments service
    exposes:
      - slug: action-pages
        kind: contract
`
	if err := os.MkdirAll(filepath.Join(dir, "openspec", "changes", changeSlug, "specs", capSlug), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "architecture.yaml"), []byte(archYAML), 0o644); err != nil {
		t.Fatalf("write architecture.yaml: %v", err)
	}
	changeDir := filepath.Join(dir, "openspec", "changes", changeSlug)
	files := map[string]string{
		"proposal.md":                   "# Proposal: " + changeSlug + "\n\n## Why\nUpdate contract.\n",
		"design.md":                     "# Design: " + changeSlug + "\n\n## Architecture\nDetails.\n",
		"tasks.md":                      "# Tasks\n\n- [x] Implement\n",
		"specs/" + capSlug + "/spec.md": "# Capability: " + capSlug + "\n\n## ADDED Requirements\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(changeDir, rel), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return dir
}

func TestBuildCheckpointDocumentIncludesBlastRadiusC2(t *testing.T) {
	dir := setupBlastRadiusWorktree(t, "update-action-pages-v2", "action-pages")

	graphHits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/architecture/graph" {
			graphHits++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(ArchitectureGraphResponse{
				Nodes: []store.RepositoryRecord{
					{RepoID: "acme/payments-core"},
					{RepoID: "acme/checkout-web"},
					{RepoID: "acme/billing-worker"},
				},
				Edges: []store.RepoDependency{
					{
						ConsumerRepoID: "acme/checkout-web",
						ProviderRepoID: "acme/payments-core",
						ContractSlug:   "action-pages",
						PinnedSHA256:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
						Drifted:        false,
					},
					{
						ConsumerRepoID: "acme/billing-worker",
						ProviderRepoID: "acme/payments-core",
						ContractSlug:   "action-pages",
						PinnedSHA256:   "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
						Drifted:        true,
					},
					{
						ConsumerRepoID: "acme/unrelated-svc",
						ProviderRepoID: "acme/other-provider",
						ContractSlug:   "action-pages",
						PinnedSHA256:   "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok-test")
	doc, err := BuildCheckpointDocument(context.Background(), CheckpointBuildOptions{
		WorktreeDir: dir,
		Change:      "update-action-pages-v2",
		Stage:       CheckpointStagePlan,
		Client:      cl,
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument: %v", err)
	}
	if graphHits != 1 {
		t.Fatalf("expected 1 GET /api/v1/architecture/graph call, got %d", graphHits)
	}

	for _, want := range []string{
		"## Blast Radius (C2)",
		"CONTRACT DRIFT",
		"acme/checkout-web",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"acme/billing-worker",
		"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"[DRIFT]",
	} {
		if !strings.Contains(doc.BodyMarkdown, want) {
			t.Fatalf("checkpoint body_markdown missing %q:\n%s", want, doc.BodyMarkdown)
		}
	}
	if strings.Contains(doc.BodyMarkdown, "acme/unrelated-svc") {
		t.Fatalf("checkpoint body_markdown should not include consumer of another provider")
	}
}

func TestBuildCheckpointDocumentBlastRadiusHubFallback(t *testing.T) {
	dir := setupBlastRadiusWorktree(t, "update-action-pages-fallback", "action-pages")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "hub unavailable", http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok-test")
	doc, err := BuildCheckpointDocument(context.Background(), CheckpointBuildOptions{
		WorktreeDir: dir,
		Change:      "update-action-pages-fallback",
		Stage:       CheckpointStagePlan,
		Client:      cl,
	})
	if err != nil {
		t.Fatalf("expected graceful fallback when Hub fails, got error: %v", err)
	}
	if strings.Contains(doc.BodyMarkdown, "## Blast Radius (C2)") {
		t.Fatalf("unexpected Blast Radius section when Hub returned 503")
	}
}

func TestBuildCheckpointDocumentSkipsBlastRadiusForInternalChange(t *testing.T) {
	dir := setupBlastRadiusWorktree(t, "internal-refactor", "internal-cache")

	graphHits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		graphHits++
		http.NotFound(w, r)
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok-test")
	doc, err := BuildCheckpointDocument(context.Background(), CheckpointBuildOptions{
		WorktreeDir: dir,
		Change:      "internal-refactor",
		Stage:       CheckpointStagePlan,
		Client:      cl,
	})
	if err != nil {
		t.Fatalf("BuildCheckpointDocument: %v", err)
	}
	if graphHits != 0 {
		t.Fatalf("expected 0 graph calls for non-exposed capability, got %d", graphHits)
	}
	if strings.Contains(doc.BodyMarkdown, "## Blast Radius (C2)") {
		t.Fatalf("unexpected Blast Radius section for non-exposed capability")
	}
}
