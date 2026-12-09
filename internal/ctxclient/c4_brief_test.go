package ctxclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func initHermeticGitRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	ctx := context.Background()
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, stderr, err := runGit(ctx, repo, args...); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, stderr)
		}
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	run("config", "commit.gpgsign", "false")
	run("config", "tag.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
	return repo
}

func TestBuildBriefIncludesArchL0SummaryWhenManifestExists(t *testing.T) {
	repo := initHermeticGitRepo(t)

	manifest := `schema_version: v1
repo_id: org/demo-hub
display_name: Demo Hub
kind: platform
stack: go
c1:
  system: DemoSystem
  external_actors:
    - developer
  external_systems:
    - postgres-17
containers:
  - id: demo-api
    kind: service
    stack: go
    exposes:
      - slug: demo-contract
        kind: contract
`
	archPath := filepath.Join(repo, "openspec", "architecture.yaml")
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	brief, err := BuildBrief(context.Background(), nil, repo)
	if err != nil {
		t.Fatalf("BuildBrief: %v", err)
	}
	if brief.ArchL0Summary == "" {
		t.Fatal("expected ArchL0Summary to be populated when openspec/architecture.yaml exists")
	}
	for _, want := range []string{
		"C4 L0: DemoSystem (org/demo-hub, platform/go)",
		"Actors: developer",
		"External: postgres-17",
		"- demo-api (service/go) exposes: demo-contract (contract)",
	} {
		if !strings.Contains(brief.ArchL0Summary, want) {
			t.Errorf("ArchL0Summary missing %q\ngot:\n%s", want, brief.ArchL0Summary)
		}
	}

	// Verify JSON serialization contains arch_l0_summary.
	raw, err := json.Marshal(brief)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"arch_l0_summary"`) {
		t.Fatalf("expected arch_l0_summary in JSON output, got %s", string(raw))
	}

	// Verify plain-text formatting includes the C4 L0 section.
	textBlock := brief.FormatArchL0Text()
	if !strings.Contains(textBlock, "Architecture (C4 L0):") || !strings.Contains(textBlock, "DemoSystem") {
		t.Fatalf("unexpected FormatArchL0Text output:\n%s", textBlock)
	}
}

func TestBuildBriefSkipsArchL0SummaryWhenManifestAbsent(t *testing.T) {
	repo := initHermeticGitRepo(t)

	brief, err := BuildBrief(context.Background(), nil, repo)
	if err != nil {
		t.Fatalf("BuildBrief without architecture.yaml failed: %v", err)
	}
	if brief.ArchL0Summary != "" {
		t.Fatalf("expected empty ArchL0Summary when manifest is absent, got %q", brief.ArchL0Summary)
	}
	if got := brief.FormatArchL0Text(); got != "" {
		t.Fatalf("expected empty FormatArchL0Text when manifest is absent, got %q", got)
	}
}
