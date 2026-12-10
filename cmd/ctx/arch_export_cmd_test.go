package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testArchManifestYAML = `schema_version: v1
repo_id: org/demo
display_name: Demo
kind: service
stack: go
c1:
  system: Demo
  external_actors:
    - developer
  external_systems:
    - postgres-17
containers:
  - id: demo-cli
    kind: cli
    stack: go
    description: Demo CLI
    exposes:
      - slug: demo-api
        kind: api
`

func setupArchTestRepo(t *testing.T, withSpec bool, withExtraCmd bool) string {
	t.Helper()
	dir := t.TempDir()
	archPath := filepath.Join(dir, "openspec", "architecture.yaml")
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archPath, []byte(testArchManifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdMain := filepath.Join(dir, "cmd", "demo-cli", "main.go")
	if err := os.MkdirAll(filepath.Dir(cmdMain), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cmdMain, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if withSpec {
		specPath := filepath.Join(dir, "openspec", "specs", "demo-api", "spec.md")
		if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(specPath, []byte("# demo-api\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withExtraCmd {
		extraMain := filepath.Join(dir, "cmd", "rogue", "main.go")
		if err := os.MkdirAll(filepath.Dir(extraMain), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(extraMain, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestArchExportCmdStdoutMermaid(t *testing.T) {
	dir := setupArchTestRepo(t, true, false)
	var stdout, stderr bytes.Buffer
	cli := &CLI{out: &stdout, errOut: &stderr}
	cmd := &ArchExportCmd{Format: "mermaid", Dir: dir}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("ArchExportCmd.Run() error = %v", err)
	}
	out := stdout.String()
	if !strings.Contains(out, "C4Container") || !strings.Contains(out, "demo-cli") {
		t.Fatalf("unexpected mermaid stdout:\n%s", out)
	}
}

func TestArchExportCmdOutFileStructurizr(t *testing.T) {
	dir := setupArchTestRepo(t, true, false)
	outFile := filepath.Join(t.TempDir(), "nested", "arch.dsl")
	var stdout, stderr bytes.Buffer
	cli := &CLI{out: &stdout, errOut: &stderr}
	cmd := &ArchExportCmd{Format: "structurizr", Dir: dir, Out: outFile}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("ArchExportCmd.Run() error = %v", err)
	}
	raw, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read %s: %v", outFile, err)
	}
	if !strings.Contains(string(raw), `workspace "Demo" "org/demo"`) {
		t.Fatalf("unexpected structurizr file content:\n%s", string(raw))
	}
}

func TestRunC4DriftCheckPassAndFail(t *testing.T) {
	cleanDir := setupArchTestRepo(t, true, false)
	var out, errOut bytes.Buffer
	rep, err := RunC4DriftCheck(cleanDir, false, &out, &errOut)
	if err != nil {
		t.Fatalf("expected clean repo to pass drift check, got err=%v", err)
	}
	if rep.Status != "passed" || !strings.Contains(out.String(), "status=passed") {
		t.Fatalf("unexpected clean drift output: rep=%+v out=%q", rep, out.String())
	}

	driftDir := setupArchTestRepo(t, false, true)
	out.Reset()
	errOut.Reset()
	rep, err = RunC4DriftCheck(driftDir, false, &out, &errOut)
	if err == nil {
		t.Fatal("expected error for C1/C2 drift")
	}
	if rep.Status != "drift_detected" {
		t.Fatalf("expected drift_detected, got %q", rep.Status)
	}
	if !strings.Contains(errOut.String(), "undeclared_entrypoint") || !strings.Contains(errOut.String(), "missing_exposed_spec") {
		t.Fatalf("expected both drift rules in stderr, got:\n%s", errOut.String())
	}
}
