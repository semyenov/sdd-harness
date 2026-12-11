package gitsource

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveGitSourceLocalPath(t *testing.T) {
	reposRoot := t.TempDir()
	mounted := filepath.Join(reposRoot, "sdd-harness")
	if err := os.MkdirAll(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_REPOS_DIR", reposRoot)

	// Missing host path falls back to SDD_REPOS_DIR/<basename>.
	got := resolveGitSourceLocalPath("/nonexistent/host/work/sdd-harness")
	if got != mounted {
		t.Fatalf("expected fallback %q, got %q", mounted, got)
	}

	// Existing direct path is returned unchanged.
	direct := t.TempDir()
	if got := resolveGitSourceLocalPath(direct); got != direct {
		t.Fatalf("expected direct path %q, got %q", direct, got)
	}

	// Missing path with no container mount preserves original path.
	missing := "/nonexistent/host/work/unknown-repo"
	if got := resolveGitSourceLocalPath(missing); got != missing {
		t.Fatalf("expected original path %q, got %q", missing, got)
	}
}
