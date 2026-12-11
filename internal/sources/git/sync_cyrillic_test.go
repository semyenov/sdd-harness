package gitsource

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
)

func TestDryRun_IndexesCyrillicPaths(t *testing.T) {
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")

	adrDir := filepath.Join(dir, "adr")
	if err := os.MkdirAll(adrDir, 0o755); err != nil {
		t.Fatal(err)
	}
	relPath := "adr/001 ADR Тестовое решение.md"
	if err := os.WriteFile(filepath.Join(dir, relPath), []byte("# 001 ADR Тестовое решение\n\nКонтекст.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "add cyrillic adr")

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	res, err := DryRun(context.Background(), scanner, Config{
		RepoName:  "architecture",
		LocalPath: dir,
		Branch:    "main",
		Allowlist: []string{"adr/"},
	})
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	found := false
	for _, f := range res.Included {
		if f.Path == relPath {
			found = true
			if f.VikingURI == "" || f.VikingURI == "viking://resources/git/architecture/"+relPath {
				t.Fatalf("expected escaped VikingURI without raw spaces, got %q", f.VikingURI)
			}
			break
		}
	}
	if !found {
		t.Fatalf("expected %q in Included, got %+v", relPath, res.Included)
	}
}
