package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestRunChecksPreservesExecErrorWhenOutputEmpty(t *testing.T) {
	dir := t.TempDir()
	plan := &contracts.ChecksPlan{
		Steps: []contracts.CheckStep{
			{
				Name:           "missing-bin",
				Command:        []string{"definitely-nonexistent-sdd-binary-xyz"},
				TimeoutSeconds: 5,
			},
		},
	}

	results, allPassed := RunChecks(context.Background(), dir, plan)
	if allPassed {
		t.Fatalf("expected allPassed=false for missing binary")
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	r := results[0]
	if r.Passed || r.ExitCode != 1 {
		t.Fatalf("unexpected check result: %+v", r)
	}
	if strings.TrimSpace(r.Output) == "" {
		t.Fatalf("expected non-empty diagnostic Output when binary lookup fails, got empty string")
	}
}

func TestLaunchHarnessdLocalScriptExportsToolchainPath(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "launch-harnessd-local.sh")
	raw, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("read %s: %v", scriptPath, err)
	}
	content := string(raw)
	for _, want := range []string{"/opt/homebrew/bin", "/usr/local/go/bin", "export PATH"} {
		if !strings.Contains(content, want) {
			t.Fatalf("launch-harnessd-local.sh missing %q", want)
		}
	}
}
