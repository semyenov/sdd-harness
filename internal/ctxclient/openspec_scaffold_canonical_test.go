package ctxclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScaffoldOpenSpecChange_CanonicalCapabilityFallback(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "schema: spec-driven\ncanonical_capabilities:\n  - ctx-cli-and-home\n  - team-hub-and-auth\n"
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	changeDir, err := ScaffoldOpenSpecChange(root, "my-custom-fix", "", "", "fix canonical fallback")
	if err != nil {
		t.Fatalf("expected canonical fallback to succeed, got: %v", err)
	}
	specFile := filepath.Join(changeDir, "specs", "ctx-cli-and-home", "spec.md")
	if _, err := os.Stat(specFile); err != nil {
		t.Fatalf("expected scaffolded canonical spec at %s: %v", specFile, err)
	}
}
