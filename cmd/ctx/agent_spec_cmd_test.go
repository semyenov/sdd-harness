package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func TestAgentSpecAuditCmd_JSONAndStrict(t *testing.T) {
	root := t.TempDir()

	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "openspec-governance"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "one-off-ticket"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\ncanonical_capabilities:\n  - openspec-governance\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	specMD := "# Capability\n\n## Requirements\n\n### Requirement: R1\nSystem SHALL work.\n\n#### Scenario: S1\n- **GIVEN** a\n- **WHEN** b\n- **THEN** c\n"
	if err := os.WriteFile(filepath.Join(root, "openspec", "specs", "openspec-governance", "spec.md"), []byte(specMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "specs", "one-off-ticket", "spec.md"), []byte(specMD), 0o644); err != nil {
		t.Fatal(err)
	}

	// JSON output without --strict succeeds.
	var out bytes.Buffer
	cli := &CLI{out: &out, errOut: &bytes.Buffer{}}
	cmd := &AgentSpecAuditCmd{Dir: root, JSON: true}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentSpecAuditCmd.Run(--json): %v", err)
	}
	var report openspec.SpecAuditReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal json: %v\noutput:\n%s", err, out.String())
	}
	if report.Summary.Total != 2 || report.Summary.Canonical != 1 || report.Summary.NonCanonical != 1 {
		t.Fatalf("unexpected report summary: %+v", report.Summary)
	}

	// Text output with --strict fails because non_canonical > 0.
	out.Reset()
	cmdStrict := &AgentSpecAuditCmd{Dir: root, Strict: true}
	err := cmdStrict.Run(cli)
	if err == nil {
		t.Fatalf("expected error in --strict mode when non_canonical > 0")
	}
	if !strings.Contains(out.String(), "one-off-ticket") {
		t.Fatalf("expected report output before strict error, got:\n%s", out.String())
	}

	// Removing non_canonical directory makes --strict succeed.
	if err := os.RemoveAll(filepath.Join(root, "openspec", "specs", "one-off-ticket")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := cmdStrict.Run(cli); err != nil {
		t.Fatalf("expected --strict to pass when all specs are canonical, got: %v", err)
	}
}
