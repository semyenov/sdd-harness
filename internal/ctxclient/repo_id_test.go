package ctxclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initRepoIDTestGit(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	cmd := exec.CommandContext(context.Background(), "git", "init", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v (%s)", dir, err, string(out))
	}
}

func TestResolveRepoIDPriority(t *testing.T) {
	root := t.TempDir()
	repoDir := filepath.Join(root, "payments-api")
	initRepoIDTestGit(t, repoDir)

	subDir := filepath.Join(repoDir, "cmd", "server")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	// 4. Fallback на корень git-репозитория.
	if got := ResolveRepoID(subDir, ""); got != "payments-api" {
		t.Fatalf("git root fallback: got %q, want %q", got, "payments-api")
	}

	// 3. Fallback на .ctx/session.json.
	if err := os.MkdirAll(filepath.Join(repoDir, ".ctx"), 0o755); err != nil {
		t.Fatalf("mkdir .ctx: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".ctx", "session.json"), []byte(`{"repo_id":"session-repo"}`), 0o644); err != nil {
		t.Fatalf("write session.json: %v", err)
	}
	if got := ResolveRepoID(subDir, ""); got != "session-repo" {
		t.Fatalf("session.json priority: got %q, want %q", got, "session-repo")
	}

	// 2. Приоритет openspec/architecture.yaml над .ctx/session.json и git-корнем.
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "architecture.yaml"), []byte("repo_id: arch-repo\n"), 0o644); err != nil {
		t.Fatalf("write architecture.yaml: %v", err)
	}
	if got := ResolveRepoID(subDir, ""); got != "arch-repo" {
		t.Fatalf("architecture.yaml priority: got %q, want %q", got, "arch-repo")
	}

	// 1. Приоритет явного explicit (--repo) над всеми файлами.
	if got := ResolveRepoID(subDir, "explicit-repo"); got != "explicit-repo" {
		t.Fatalf("explicit priority: got %q, want %q", got, "explicit-repo")
	}
}

func TestResolveRepoIDEmptyOutsideGit(t *testing.T) {
	dir := t.TempDir()
	if got := ResolveRepoID(dir, ""); got != "" {
		t.Fatalf("outside git without manifests: got %q, want empty", got)
	}
}

func TestClientRepoIDHeader(t *testing.T) {
	var gotHeader string
	var hasHeader bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get(HeaderRepoID)
		_, hasHeader = r.Header[http.CanonicalHeaderKey(HeaderRepoID)]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cl := New(srv.URL, "")
	cl.RepoID = "service-a"
	if _, err := cl.DoJSON(context.Background(), http.MethodGet, "/api/v1/test", nil); err != nil {
		t.Fatalf("DoJSON with RepoID: %v", err)
	}
	if !hasHeader || gotHeader != "service-a" {
		t.Fatalf("expected header %s=service-a, got present=%v value=%q", HeaderRepoID, hasHeader, gotHeader)
	}

	cl.RepoID = ""
	if _, err := cl.DoJSON(context.Background(), http.MethodGet, "/api/v1/test", nil); err != nil {
		t.Fatalf("DoJSON without RepoID: %v", err)
	}
	if hasHeader {
		t.Fatalf("expected header %s to be omitted when RepoID is empty, got %q", HeaderRepoID, gotHeader)
	}
}
