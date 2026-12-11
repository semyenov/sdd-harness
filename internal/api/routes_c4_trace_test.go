package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initHermeticAPIC4GitRepo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"openspec/architecture.yaml": `schema_version: v1
repo_id: semyenov/sdd-harness
display_name: CTX
kind: platform
stack: go
default_branch: main
c1:
  system: CTX
containers:
  - id: ctx-hub
    kind: service
    stack: go
    description: CTX Hub -- HTTP server
  - id: ctx
    kind: cli
    stack: go
    description: Unified CLI (cmd/ctx)
components:
  - id: store
    description: Persistence layer
    packages:
      - internal/store
    specs:
      - data-model
  - id: api
    description: HTTP API and SSR pages
    packages:
      - internal/api
    specs:
      - c4-architecture-and-multirepo
    allowed_imports:
      - store
  - id: cmd-ctx-serve
    description: Server binary (CTX Hub API)
    packages:
      - cmd/ctx-serve
    allowed_imports:
      - api
      - store
  - id: cmd-ctx
    description: Unified CLI binary
    packages:
      - cmd/ctx
    allowed_imports:
      - store
`,
		"go.mod": "module example.com/demo\n\ngo 1.26\n",
		"internal/store/interface.go": `package store

import "context"

type SpecRecord struct {
	Slug string
}

type SpecProposalStore interface {
	GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error)
}

type Repository interface {
	SpecProposalStore
}
`,
		"internal/store/multirepo_postgres.go": `package store

import "context"

type PGStore struct{}

func NewPGStore() *PGStore { return &PGStore{} }

func (s *PGStore) GetSpecByRepoSlug(ctx context.Context, repoName, slug string) (*SpecRecord, error) {
	return &SpecRecord{Slug: slug}, nil
}
`,
		"internal/api/server.go": `package api

import "example.com/demo/internal/store"

type Dependencies struct {
	Repo store.Repository
}

type Router interface {
	Get(pattern string, fn func())
}

func NewRouter(deps Dependencies) Router { return nil }
`,
		"internal/api/inbox_page.go": `package api

func registerInboxAndThreadHTMLRoutes(r Router, deps Dependencies) {
	r.Get("/specs/{slug}", func() {
		handleGetSpecHTML(deps)
	})
}
`,
		"internal/api/specs_page.go": `package api

import "context"

func handleGetSpecHTML(deps Dependencies) {
	_, _ = deps.Repo.GetSpecByRepoSlug(context.Background(), "semyenov/sdd-harness", "c4-architecture-and-multirepo")
}
`,
		"cmd/ctx-serve/main.go": `package main

import (
	"example.com/demo/internal/api"
	"example.com/demo/internal/store"
)

func main() {
	pgStore := store.NewPGStore()
	_ = api.NewRouter(api.Dependencies{Repo: pgStore})
}
`,
		"cmd/ctx/main.go": `package main

import "example.com/demo/internal/store"

func main() {
	_ = store.NewPGStore()
}
`,
	}

	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	runGit := func(args ...string) string {
		t.Helper()
		base := append([]string{
			"-c", "commit.gpgsign=false",
			"-c", "tag.gpgsign=false",
			"-c", "user.name=Test Engineer",
			"-c", "user.email=test@example.com",
		}, args...)
		cmd := exec.Command("git", base...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "init fixture")
	return dir, runGit("rev-parse", "HEAD")
}

func TestC4TraceRoutes_AuthValidationTraceReverseAndFragment(t *testing.T) {
	ctx := context.Background()
	repoRoot, rev := initHermeticAPIC4GitRepo(t)

	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "viewer-1",
		Name:      "Viewer",
		Role:      contracts.RoleViewer,
		TokenHash: store.HashToken("tok-viewer"),
		Active:    true,
	})
	_ = mem.UpsertSource(ctx, store.Source{
		Name:    "sdd-harness-git",
		Kind:    "git",
		Enabled: true,
		Config: map[string]any{
			"repo_name":  "semyenov/sdd-harness",
			"local_path": repoRoot,
		},
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	doGet := func(rawURL, token string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+rawURL, nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do request %s: %v", rawURL, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, body
	}

	// 1. Unauthenticated requests -> 401
	resp, _ := doGet("/api/v1/architecture/trace?route="+url.QueryEscape("GET /specs/{slug}"), "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth trace, got %d", resp.StatusCode)
	}
	resp, _ = doGet("/api/v1/architecture/reverse?symbol=handleGetSpecHTML", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth reverse, got %d", resp.StatusCode)
	}

	// 2. Invalid/unsafe inputs -> 422
	for _, badURL := range []string{
		"/api/v1/architecture/trace?repo=semyenov/sdd-harness",
		"/api/v1/architecture/trace?repo=semyenov/sdd-harness&route=GET+/specs/{slug}&rev=--exec=id",
		"/api/v1/architecture/reverse?repo=semyenov/sdd-harness",
		"/api/v1/architecture/reverse?repo=semyenov/sdd-harness&file=../secret.go",
	} {
		resp, body := doGet(badURL, "tok-viewer")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for %s, got %d (%s)", badURL, resp.StatusCode, string(body))
		}
	}

	// 3. Valid forward trace (viewer role allowed for read-only GET)
	q := url.Values{}
	q.Set("repo", "semyenov/sdd-harness")
	q.Set("route", "GET /specs/{slug}")
	q.Set("rev", rev)
	resp, body := doGet("/api/v1/architecture/trace?"+q.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for trace, got %d (%s)", resp.StatusCode, string(body))
	}
	var traceRes openspec.C4TraceResult
	if err := json.Unmarshal(body, &traceRes); err != nil {
		t.Fatalf("unmarshal trace response: %v", err)
	}
	if traceRes.Status != openspec.TraceStatusOK || traceRes.RepoID != "semyenov/sdd-harness" || traceRes.GitRev != rev {
		t.Fatalf("unexpected trace result: %+v", traceRes)
	}
	seenKinds := make(map[openspec.EdgeEvidenceKind]bool)
	for _, e := range traceRes.Edges {
		seenKinds[e.Evidence.Kind] = true
	}
	for _, want := range []openspec.EdgeEvidenceKind{
		openspec.EdgeEvidenceManifestDeclaration,
		openspec.EdgeEvidenceAllowedImport,
		openspec.EdgeEvidenceCodeSymbol,
		openspec.EdgeEvidenceDIWiring,
	} {
		if !seenKinds[want] {
			t.Fatalf("trace API missing evidence kind %q; seen=%+v", want, seenKinds)
		}
	}

	// 4. Valid reverse lookup
	rq := url.Values{}
	rq.Set("repo", "semyenov/sdd-harness")
	rq.Set("symbol", "handleGetSpecHTML")
	rq.Set("rev", rev)
	resp, body = doGet("/api/v1/architecture/reverse?"+rq.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for reverse, got %d (%s)", resp.StatusCode, string(body))
	}
	var revRes openspec.C4ReverseResult
	if err := json.Unmarshal(body, &revRes); err != nil {
		t.Fatalf("unmarshal reverse response: %v", err)
	}
	if revRes.Status != openspec.TraceStatusOK || revRes.Component == nil || revRes.Component.ID != "api" {
		t.Fatalf("unexpected reverse result: %+v", revRes)
	}

	// 5. Pure-Go escaped HTMX fragment
	resp, body = doGet("/api/v1/architecture/trace/fragment?"+q.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for fragment, got %d (%s)", resp.StatusCode, string(body))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("expected text/html Content-Type, got %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	htmlStr := string(body)
	if strings.Contains(strings.ToLower(htmlStr), "style=") {
		t.Fatalf("HTMX fragment must not contain inline style= attribute: %s", htmlStr)
	}
	for _, mustContain := range []string{"handleGetSpecHTML", "di_wiring", "allowed_import", "code_symbol", "manifest_declaration", openspec.UndeclaredOwnershipLabel} {
		if !strings.Contains(htmlStr, mustContain) {
			t.Fatalf("HTMX fragment missing %q:\n%s", mustContain, htmlStr)
		}
	}

	// 6. Escaping check for XSS in route parameter on fragment
	xq := url.Values{}
	xq.Set("repo", "semyenov/sdd-harness")
	xq.Set("route", "GET /<script>alert(1)</script>")
	xq.Set("rev", rev)
	resp, body = doGet("/api/v1/architecture/trace/fragment?"+xq.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with not_found diagnostic on fragment, got %d", resp.StatusCode)
	}
	if strings.Contains(string(body), "<script>") {
		t.Fatalf("unescaped script tag in HTMX fragment: %s", string(body))
	}

	// 7. Honest diagnostics for missing rev and unmapped repo
	badRevQ := url.Values{}
	badRevQ.Set("repo", "semyenov/sdd-harness")
	badRevQ.Set("route", "GET /specs/{slug}")
	badRevQ.Set("rev", "deadbeef0000")
	resp, body = doGet("/api/v1/architecture/trace?"+badRevQ.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with structured rev_unavailable, got %d", resp.StatusCode)
	}
	var badRevRes openspec.C4TraceResult
	_ = json.Unmarshal(body, &badRevRes)
	if badRevRes.Status != openspec.TraceStatusRevUnavailable || len(badRevRes.Edges) != 0 {
		t.Fatalf("expected rev_unavailable with 0 edges, got %+v", badRevRes)
	}

	badRepoQ := url.Values{}
	badRepoQ.Set("repo", "org/unmapped-repo")
	badRepoQ.Set("route", "GET /specs/{slug}")
	resp, body = doGet("/api/v1/architecture/trace?"+badRepoQ.Encode(), "tok-viewer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with structured repo_unavailable, got %d", resp.StatusCode)
	}
	var badRepoRes openspec.C4TraceResult
	_ = json.Unmarshal(body, &badRepoRes)
	if badRepoRes.Status != openspec.TraceStatusRepoUnavailable {
		t.Fatalf("expected repo_unavailable, got %+v", badRepoRes)
	}
}
