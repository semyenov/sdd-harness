package ctxclient

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

const testClientC3ManifestYAML = `schema_version: v1
repo_id: example/client-c3
display_name: Client C3
kind: service
stack: go
default_branch: main
c1:
  system: ClientC3
  external_actors:
    - developer
containers:
  - id: app
    kind: service
    stack: go
    description: Demo Go service
components:
  - id: comp-a
    description: Component A
    packages:
      - internal/a
  - id: comp-b
    description: Component B
    packages:
      - internal/b
`

func writeActiveOpenSpecChangeForC3Test(t *testing.T, root, change string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "openspec"), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatalf("write openspec/config.yaml: %v", err)
	}
	base := filepath.Join(root, "openspec", "changes", change)
	files := map[string]string{
		"proposal.md": "# Proposal: " + change + "\n\n## Why\nTest C3 gates.\n\n## What Changes\n- Enforce C3 gates.\n",
		"design.md":   "# Design: " + change + "\n\nMinimal design.\n",
		"tasks.md":    "# Tasks\n\n- [x] Implement C3 gate test\n",
		filepath.Join("specs", change, "spec.md"): "# Capability: " + change + "\n\n## ADDED Requirements\n\n### Requirement: C3 test\nThe system SHALL check C3 boundaries.\n\n#### Scenario: Clean pass\n- **GIVEN** a clean module\n- **WHEN** checked\n- **THEN** it passes\n",
	}
	for rel, content := range files {
		full := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

func writeGoModuleForC3Test(t *testing.T, root string, withViolation bool) {
	t.Helper()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	writeFile("go.mod", "module example.com/clientc3\n\ngo 1.24\n")
	writeFile("internal/b/b.go", "package b\n\nfunc Value() int { return 7 }\n")
	if withViolation {
		writeFile("internal/a/a.go", "package a\n\nimport \"example.com/clientc3/internal/b\"\n\nfunc Run() int { return b.Value() }\n")
	} else {
		writeFile("internal/a/a.go", "package a\n\nfunc Run() int { return 1 }\n")
	}
	writeFile("openspec/architecture.yaml", testClientC3ManifestYAML)
}

func TestRunChecksAndFinishChangeBlockOnC3Violation(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	root := t.TempDir()
	change := "demo-c3-block"
	writeGoModuleForC3Test(t, root, true)
	writeActiveOpenSpecChangeForC3Test(t, root, change)

	results, passed := harness.RunChecks(context.Background(), root, nil)
	if passed {
		t.Fatalf("expected harness.RunChecks to fail on C3 violation, got passed=true results=%+v", results)
	}
	if len(results) != 1 || results[0].Name != "arch_fitness" || !strings.Contains(results[0].Output, "comp-a -> internal/b") {
		t.Fatalf("unexpected RunChecks results: %+v", results)
	}

	res, err := FinishChange(context.Background(), nil, FinishChangeOptions{
		WorktreeDir: root,
		ChangeName:  change,
		NoSync:      true,
		NoLog:       true,
	})
	if err == nil {
		t.Fatalf("expected FinishChange to fail on C3 violation, got res=%+v", res)
	}
	if !strings.Contains(err.Error(), "comp-a -> internal/b") {
		t.Fatalf("expected FinishChange error to list violation, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "openspec", "changes", change)); statErr != nil {
		t.Fatalf("expected active change to remain unarchived after pre-flight C3 failure: %v", statErr)
	}
}

func TestRunChecksAndFinishChangePassOnCleanGoModule(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	root := t.TempDir()
	change := "demo-c3-pass"
	writeGoModuleForC3Test(t, root, false)
	writeActiveOpenSpecChangeForC3Test(t, root, change)

	results, passed := harness.RunChecks(context.Background(), root, nil)
	if !passed {
		t.Fatalf("expected harness.RunChecks to pass on clean Go module, got results=%+v", results)
	}
	if len(results) != 1 || results[0].Name != "arch_fitness" || !results[0].Passed {
		t.Fatalf("unexpected RunChecks results: %+v", results)
	}

	res, err := FinishChange(context.Background(), nil, FinishChangeOptions{
		WorktreeDir: root,
		ChangeName:  change,
		NoSync:      true,
		NoLog:       true,
	})
	if err != nil {
		t.Fatalf("expected FinishChange to succeed on clean Go module, got error: %v", err)
	}
	if res == nil || res.ArchiveDir == "" {
		t.Fatalf("expected archived change result, got %+v", res)
	}
}

func TestFinishChangeSkipsC3WhenManifestAbsent(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	root := t.TempDir()
	change := "demo-no-manifest"
	writeActiveOpenSpecChangeForC3Test(t, root, change)

	res, err := FinishChange(context.Background(), nil, FinishChangeOptions{
		WorktreeDir: root,
		ChangeName:  change,
		NoSync:      true,
		NoLog:       true,
	})
	if err != nil {
		t.Fatalf("expected FinishChange to succeed when architecture.yaml is absent, got error: %v", err)
	}
	if res == nil || res.ArchiveDir == "" {
		t.Fatalf("expected archived change result, got %+v", res)
	}
}
