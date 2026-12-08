package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
	} {
		if _, stderr, err := Run(ctx, dir, args...); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, stderr)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, true, nil, "init"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir
}

func TestGitOpsCoreAndMergeLock(t *testing.T) {
	dir := initTestRepo(t)
	ctx := context.Background()

	br, err := CurrentBranch(ctx, dir)
	if err != nil || br != "main" {
		t.Fatalf("CurrentBranch = %q, %v", br, err)
	}
	sha, err := HeadSHA(ctx, dir)
	if err != nil || len(sha) != 40 {
		t.Fatalf("HeadSHA = %q, %v", sha, err)
	}
	if got := FormatRefDisplay(sha); got != sha[:12] {
		t.Fatalf("FormatRefDisplay(sha) = %q, want %q", got, sha[:12])
	}
	if got := FormatRefDisplay("origin/main"); got != "origin/main" {
		t.Fatalf("FormatRefDisplay(ref) = %q", got)
	}
	if _, err := ValidateGitBaseRef(ctx, dir, "-bad"); err == nil {
		t.Fatal("expected error for leading dash ref")
	}
	if _, err := ValidateGitBaseRef(ctx, dir, "HEAD"); err != nil {
		t.Fatalf("ValidateGitBaseRef(HEAD): %v", err)
	}
	if !IsAncestor(ctx, dir, "HEAD", "HEAD") {
		t.Fatal("expected HEAD to be ancestor of HEAD")
	}

	lock, err := AcquireRepoMergeLock(ctx, dir, "main", 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireRepoMergeLock: %v", err)
	}
	if !strings.HasSuffix(lock.Path(), "sdd-merge.lock") {
		t.Fatalf("unexpected lock path %q", lock.Path())
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
}
