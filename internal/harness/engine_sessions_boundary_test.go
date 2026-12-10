package harness

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindNearestSessionRoot_StopsAtGitBoundary(t *testing.T) {
	parent := t.TempDir()
	// Ancestor directory has a .ctx/session.json (simulating $HOME/.ctx/session.json).
	if err := os.MkdirAll(filepath.Join(parent, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, ".ctx", "session.json"), []byte(`{"phase":"spec"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Nested git worktree has a .git file and NO .ctx/session.json.
	wt := filepath.Join(parent, "worktrees", "subagent-1")
	sub := filepath.Join(wt, "internal", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: /tmp/fake\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := findNearestSessionRoot(sub); got != "" {
		t.Fatalf("expected empty session root across .git boundary, got %q", got)
	}

	// Once the worktree itself has .ctx/session.json, it should resolve to wt.
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), []byte(`{"phase":"implement"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findNearestSessionRoot(sub); got != canonicalDir(wt) {
		t.Fatalf("expected %q, got %q", canonicalDir(wt), got)
	}
}
