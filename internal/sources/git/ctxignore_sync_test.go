package gitsource

import (
	"context"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSyncRespectsCommittedCtxIgnore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fixtureGit(t, dir, "init")
	fixtureGit(t, dir, "config", "user.name", "Test")
	fixtureGit(t, dir, "config", "user.email", "test@example.com")

	fixtureFile(t, dir, "docs/guide.md", "# Guide\nActive documentation.\n")
	fixtureFile(t, dir, "docs/archive/old.md", "# Old\nArchived documentation.\n")
	fixtureFile(t, dir, ".ctxignore", "docs/archive/\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-m", "initial docs and ctxignore")

	// Uncommitted working-tree change to .ctxignore must NOT affect Sync at HEAD.
	fixtureFile(t, dir, ".ctxignore", "docs/archive/\ndocs/guide.md\n")

	repo := store.NewMemoryStore()
	if err := repo.UpsertSource(ctx, store.Source{ID: "src-ctxignore", Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	pub := &testPublisher{writes: make(map[string]string)}

	summary, err := Sync(ctx, repo, pub, scanner, "src-ctxignore", Config{
		RepoName:  "demo",
		LocalPath: dir,
		Branch:    "HEAD",
		Allowlist: []string{"docs/"},
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if summary.SyncedFiles != 1 {
		t.Fatalf("expected 1 synced file (docs/guide.md), got %d", summary.SyncedFiles)
	}
	if _, ok := pub.writes["viking://resources/git/demo/docs/guide.md"]; !ok {
		t.Fatalf("expected docs/guide.md to be published, writes=%v", pub.writes)
	}
	if _, ok := pub.writes["viking://resources/git/demo/docs/archive/old.md"]; ok {
		t.Fatalf("docs/archive/old.md must be excluded by .ctxignore")
	}
}
