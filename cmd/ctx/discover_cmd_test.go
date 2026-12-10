package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentDiscoverCmd_GenerateDraftsAndForce(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(root, "internal", "core")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "core.go"), []byte("package core\n\nfunc Hello() string { return \"hi\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	cli := &CLI{out: &out, errOut: &bytes.Buffer{}}
	cmd := &AgentDiscoverCmd{
		Dir:            root,
		GenerateDrafts: true,
		JSON:           true,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("AgentDiscoverCmd.Run(--generate-drafts --json): %v", err)
	}

	var parsed struct {
		Drafts struct {
			Written []string `json:"written"`
			Skipped []string `json:"skipped"`
		} `json:"drafts"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal json output: %v\noutput:\n%s", err, out.String())
	}
	if len(parsed.Drafts.Written) != 2 || len(parsed.Drafts.Skipped) != 0 {
		t.Fatalf("expected 2 written, 0 skipped, got %+v", parsed.Drafts)
	}

	// Second run without --force should skip existing files.
	out.Reset()
	cmd2 := &AgentDiscoverCmd{
		Dir:            root,
		GenerateDrafts: true,
	}
	if err := cmd2.Run(cli); err != nil {
		t.Fatalf("AgentDiscoverCmd.Run(second): %v", err)
	}
	if !strings.Contains(out.String(), "Пропущены существующие файлы") {
		t.Fatalf("expected skipped notice in markdown output, got:\n%s", out.String())
	}
}
