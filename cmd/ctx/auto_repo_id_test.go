package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func setupIsolatedRepoDir(t *testing.T, repoID string) string {
	t.Helper()
	tmpHome := t.TempDir()
	t.Setenv("CTX_HOME", filepath.Join(tmpHome, ".ctx"))
	t.Setenv("HOME", tmpHome)

	repoDir := filepath.Join(t.TempDir(), "worktree-dir")
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "architecture.yaml"), []byte("repo_id: "+repoID+"\n"), 0o644); err != nil {
		t.Fatalf("write architecture.yaml: %v", err)
	}
	return repoDir
}

func TestCLIAutoRepoIDPackSearchProposePageTeamTask(t *testing.T) {
	repoDir := setupIsolatedRepoDir(t, "billing-svc")
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	type capturedReq struct {
		Method   string
		Path     string
		Query    string
		RepoHdr  string
		HasHdr   bool
		BodyJSON map[string]any
	}
	var last capturedReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, hasHdr := r.Header[http.CanonicalHeaderKey(ctxclient.HeaderRepoID)]
		last = capturedReq{
			Method:   r.Method,
			Path:     r.URL.Path,
			Query:    r.URL.RawQuery,
			RepoHdr:  r.Header.Get(ctxclient.HeaderRepoID),
			HasHdr:   hasHdr,
			BodyJSON: body,
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/context/pack":
			_, _ = w.Write([]byte(`{"materials":[],"total_bytes":0}`))
		case "/api/v1/search":
			_, _ = w.Write([]byte(`{"hits":[]}`))
		case "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"id":"prop-1","kind":"note","status":"pending","blob_sha256":"abc123","title":"t"}`))
		case "/api/v1/pages":
			_, _ = w.Write([]byte(`{"page":{"id":"page-1","gate_level":"L2","content_sha256":"def456","status":"open"},"page_path":"/pages/page-1"}`))
		default:
			_, _ = w.Write([]byte(`{"id":"11111111-1111-1111-1111-111111111111"}`))
		}
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{
		URL: srv.URL,
		out: &stdout,
	}

	// 1. ctx pack (auto repo_id)
	packCmd := &PackCmd{Query: "invoice", Limit: 5, MaxBytes: 4096}
	if err := packCmd.Run(cli); err != nil {
		t.Fatalf("PackCmd auto: %v", err)
	}
	if !last.HasHdr || last.RepoHdr != "billing-svc" {
		t.Fatalf("PackCmd header: got present=%v val=%q, want billing-svc", last.HasHdr, last.RepoHdr)
	}
	if got, _ := last.BodyJSON["repo_name"].(string); got != "billing-svc" {
		t.Fatalf("PackCmd body repo_name: got %q, want billing-svc", got)
	}

	// 2. ctx pack --all-repos (opt-out)
	packAll := &PackCmd{Query: "invoice", AllRepos: true, Limit: 5, MaxBytes: 4096}
	if err := packAll.Run(cli); err != nil {
		t.Fatalf("PackCmd --all-repos: %v", err)
	}
	if last.HasHdr {
		t.Fatalf("PackCmd --all-repos must omit %s header, got %q", ctxclient.HeaderRepoID, last.RepoHdr)
	}
	if got, _ := last.BodyJSON["repo_name"].(string); got != "" {
		t.Fatalf("PackCmd --all-repos body repo_name: got %q, want empty", got)
	}

	// 3. ctx search (auto, --repo override, --all-repos)
	searchAuto := &SearchCmd{Query: "invoice", Limit: 5}
	if err := searchAuto.Run(cli); err != nil {
		t.Fatalf("SearchCmd auto: %v", err)
	}
	if last.RepoHdr != "billing-svc" || last.Query != "limit=5&q=invoice&repo_name=billing-svc" {
		t.Fatalf("SearchCmd auto: hdr=%q query=%q", last.RepoHdr, last.Query)
	}

	searchOverride := &SearchCmd{Query: "invoice", Repo: "auth-svc", Limit: 5}
	if err := searchOverride.Run(cli); err != nil {
		t.Fatalf("SearchCmd --repo: %v", err)
	}
	if last.RepoHdr != "auth-svc" || last.Query != "limit=5&q=invoice&repo_name=auth-svc" {
		t.Fatalf("SearchCmd --repo: hdr=%q query=%q", last.RepoHdr, last.Query)
	}

	searchAll := &SearchCmd{Query: "invoice", AllRepos: true, Limit: 5}
	if err := searchAll.Run(cli); err != nil {
		t.Fatalf("SearchCmd --all-repos: %v", err)
	}
	if last.HasHdr || last.Query != "limit=5&q=invoice" {
		t.Fatalf("SearchCmd --all-repos: hasHdr=%v query=%q", last.HasHdr, last.Query)
	}

	// 4. ctx agent propose (auto repo_id)
	propCmd := &AgentProposeCmd{Title: "Decision", Kind: "decision", Body: "Use billing-svc", Dir: repoDir}
	if err := propCmd.Run(cli); err != nil {
		t.Fatalf("AgentProposeCmd: %v", err)
	}
	if last.RepoHdr != "billing-svc" {
		t.Fatalf("AgentProposeCmd header: got %q, want billing-svc", last.RepoHdr)
	}
	if got, _ := last.BodyJSON["repo_id"].(string); got != "billing-svc" {
		t.Fatalf("AgentProposeCmd body repo_id: got %q, want billing-svc", got)
	}

	// 5. ctx agent page create (auto repo_id)
	pageCmd := &AgentPageCreateCmd{
		Title:  "Checkpoint",
		Body:   "Body",
		Option: []string{"ok:Approve"},
		Dir:    repoDir,
	}
	if err := pageCmd.Run(cli); err != nil {
		t.Fatalf("AgentPageCreateCmd: %v", err)
	}
	if last.RepoHdr != "billing-svc" {
		t.Fatalf("AgentPageCreateCmd header: got %q, want billing-svc", last.RepoHdr)
	}

	// 6. ctx agent team-task ensure (auto repo_id)
	ensureCmd := &TeamEnsureCmd{
		TeamOpenCmd: TeamOpenCmd{Project: "demo", Ticket: "DEMO-1"},
		Title:       "Task title",
	}
	if err := ensureCmd.Run(cli); err != nil {
		t.Fatalf("TeamEnsureCmd: %v", err)
	}
	if last.RepoHdr != "billing-svc" {
		t.Fatalf("TeamEnsureCmd header: got %q, want billing-svc", last.RepoHdr)
	}
	if got, _ := last.BodyJSON["repo_id"].(string); got != "billing-svc" {
		t.Fatalf("TeamEnsureCmd body repo_id: got %q, want billing-svc", got)
	}
}
