package openspec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLoadConfigAndDetectDefaultBranch(t *testing.T) {
	dir := t.TempDir()

	// Missing config.yaml returns empty Config without error.
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig missing: %v", err)
	}
	if cfg.BaseBranch != "" {
		t.Fatalf("expected empty BaseBranch, got %q", cfg.BaseBranch)
	}

	// Valid config.yaml with base_branch.
	if err := os.MkdirAll(filepath.Join(dir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\nbase_branch: develop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig valid: %v", err)
	}
	if cfg.BaseBranch != "develop" {
		t.Fatalf("expected base_branch=develop, got %q", cfg.BaseBranch)
	}
	if got := detectDefaultBranch(context.Background(), dir); got != "develop" {
		t.Fatalf("detectDefaultBranch with config.yaml: got %q, want develop", got)
	}

	// Invalid YAML returns error.
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte(":::bad_yaml:\n  - [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); err == nil {
		t.Fatalf("expected error for invalid YAML")
	}

	// Git repo with local develop branch and no main/master.
	gitDir := t.TempDir()
	runTestGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = gitDir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runTestGit("init", "-b", "develop")
	if err := os.WriteFile(filepath.Join(gitDir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit("add", ".")
	runTestGit("commit", "-m", "init")
	if got := detectDefaultBranch(context.Background(), gitDir); got != "develop" {
		t.Fatalf("detectDefaultBranch with develop branch: got %q, want develop", got)
	}
}

func TestDiscoverRepositoryRespectsCtxIgnoreAndSecurity(t *testing.T) {
	dir := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("internal/app/main.go", "package app\n\nfunc Hello() {}\n")
	writeFile("generated/proto/api.pb.go", "package proto\n\nfunc GeneratedSymbol() {}\n")
	writeFile("legacy/old.py", "def legacy():\n    pass\n")
	writeFile(".env", "SECRET_TOKEN=super-secret-value\n")
	writeFile(".ctxignore", "# ignore generated and python\ngenerated/\n**/*.py\n!.env\n")

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}

	// Only Go language with 1 file (internal/app/main.go).
	if len(rep.Languages) != 1 || rep.Languages[0].Language != "go" || rep.Languages[0].Files != 1 {
		t.Fatalf("unexpected languages: %+v", rep.Languages)
	}

	// SymbolGraph must not include generated/proto.
	for _, pkg := range rep.SymbolGraph {
		if pkg.Dir == "generated/proto" {
			t.Fatalf("generated/proto should be excluded from SymbolGraph")
		}
	}

	// .env must never appear in manifests or anywhere else despite !.env.
	for _, m := range rep.BuildManifests {
		if m == ".env" {
			t.Fatalf(".env must never be included")
		}
	}
}
