package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

const testC3ManifestYAML = `schema_version: v1
repo_id: example/demo-c3
display_name: Demo C3
kind: service
stack: go
default_branch: main
c1:
  system: Demo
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

func writeTempC3GoModule(t *testing.T, root string, withViolation bool) {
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
	writeFile("go.mod", "module example.com/democ3\n\ngo 1.24\n")
	writeFile("internal/b/b.go", "package b\n\nfunc Value() int { return 42 }\n")
	if withViolation {
		writeFile("internal/a/a.go", "package a\n\nimport \"example.com/democ3/internal/b\"\n\nfunc Run() int { return b.Value() }\n")
	} else {
		writeFile("internal/a/a.go", "package a\n\nfunc Run() int { return 1 }\n")
	}
	writeFile("openspec/architecture.yaml", testC3ManifestYAML)
}

func TestRunChecksC3ArchFitness(t *testing.T) {
	t.Run("violation blocks fail-closed", func(t *testing.T) {
		root := t.TempDir()
		writeTempC3GoModule(t, root, true)

		results, passed := harness.RunChecks(context.Background(), root, nil)
		if passed {
			t.Fatalf("expected RunChecks to fail on C3 violation, got passed=true results=%+v", results)
		}
		if len(results) != 1 || results[0].Name != "arch_fitness" || results[0].Passed || results[0].ExitCode != 1 {
			t.Fatalf("unexpected arch_fitness result: %+v", results)
		}
		if !strings.Contains(results[0].Output, "comp-a -> internal/b") {
			t.Fatalf("expected violation output to contain component -> forbidden import, got: %s", results[0].Output)
		}
	})

	t.Run("clean module passes", func(t *testing.T) {
		root := t.TempDir()
		writeTempC3GoModule(t, root, false)

		results, passed := harness.RunChecks(context.Background(), root, nil)
		if !passed {
			t.Fatalf("expected RunChecks to pass on clean C3 module, got results=%+v", results)
		}
		if len(results) != 1 || results[0].Name != "arch_fitness" || !results[0].Passed {
			t.Fatalf("unexpected arch_fitness result: %+v", results)
		}
	})

	t.Run("missing architecture manifest skips cleanly", func(t *testing.T) {
		root := t.TempDir()

		results, passed := harness.RunChecks(context.Background(), root, nil)
		if !passed {
			t.Fatalf("expected RunChecks to pass when architecture.yaml is absent, got results=%+v", results)
		}
		if len(results) != 0 {
			t.Fatalf("expected 0 results when plan is nil and architecture.yaml is absent, got %+v", results)
		}
	})
}

func TestStopGateC3BoundariesInImplementPhase(t *testing.T) {
	t.Run("blocks stop on C3 violation", func(t *testing.T) {
		root := initTempGitRepo(t)
		writeTempC3GoModule(t, root, true)

		eng, err := harness.NewEngine(harness.EngineCallbacks{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		eng.RegisterSession(harness.SessionBinding{
			SessionID:      "sess-c3-fail",
			ActorID:        "dev-a",
			WorktreeRoot:   root,
			Phase:          contracts.PhaseImplement,
			SpecSlug:       "demo-c3",
			SpecSHA256:     "sha-demo",
			SpecApproved:   true,
			MaxStopRetries: 2,
		})

		resp := eng.Handle(context.Background(), hookwire.Request{
			Agent: hookwire.AgentCodex,
			Event: hookwire.EventStop,
			CWD:   root,
		})
		if resp.Decision != hookwire.DecisionContinue {
			t.Fatalf("expected DecisionContinue on C3 violation, got %+v", resp)
		}
		if !strings.Contains(resp.Reason, "arch_fitness") || !strings.Contains(resp.Reason, "comp-a -> internal/b") {
			t.Fatalf("expected stop reason to describe arch_fitness violation, got: %s", resp.Reason)
		}
	})

	t.Run("admits stop on clean C3 module", func(t *testing.T) {
		root := initTempGitRepo(t)
		writeTempC3GoModule(t, root, false)

		eng, err := harness.NewEngine(harness.EngineCallbacks{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		eng.RegisterSession(harness.SessionBinding{
			SessionID:      "sess-c3-pass",
			ActorID:        "dev-a",
			WorktreeRoot:   root,
			Phase:          contracts.PhaseImplement,
			SpecSlug:       "demo-c3",
			SpecSHA256:     "sha-demo",
			SpecApproved:   true,
			MaxStopRetries: 2,
		})

		resp := eng.Handle(context.Background(), hookwire.Request{
			Agent: hookwire.AgentCodex,
			Event: hookwire.EventStop,
			CWD:   root,
		})
		if resp.Decision != hookwire.DecisionAllow || resp.Status != "admitted" {
			t.Fatalf("expected admitted on clean C3 module, got %+v", resp)
		}
	})

	t.Run("skips C3 check gracefully when go is missing in PATH", func(t *testing.T) {
		root := initTempGitRepo(t)
		writeTempC3GoModule(t, root, true)

		gitBin, err := exec.LookPath("git")
		if err != nil {
			t.Fatalf("lookpath git: %v", err)
		}
		minBinDir := t.TempDir()
		if err := os.Symlink(gitBin, filepath.Join(minBinDir, "git")); err != nil {
			t.Fatalf("symlink git: %v", err)
		}
		t.Setenv("PATH", minBinDir)

		eng, err := harness.NewEngine(harness.EngineCallbacks{})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		eng.RegisterSession(harness.SessionBinding{
			SessionID:      "sess-c3-nogo",
			ActorID:        "dev-a",
			WorktreeRoot:   root,
			Phase:          contracts.PhaseImplement,
			SpecSlug:       "demo-c3",
			SpecSHA256:     "sha-demo",
			SpecApproved:   true,
			MaxStopRetries: 2,
		})

		resp := eng.Handle(context.Background(), hookwire.Request{
			Agent: hookwire.AgentCodex,
			Event: hookwire.EventStop,
			CWD:   root,
		})
		if resp.Decision != hookwire.DecisionAllow || resp.Status != "admitted" {
			t.Fatalf("expected graceful skip (admitted) when go is absent from PATH, got %+v", resp)
		}
	})
}
