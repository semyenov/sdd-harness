package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestInitCLIDryRunAndApplyJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CTX_HOME", filepath.Join(home, ".ctx"))

	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# CLI Test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "README.md"},
		{"commit", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}

	// 1. --dry-run --json
	var outDry bytes.Buffer
	cliDry := &CLI{out: &outDry, errOut: &bytes.Buffer{}}
	dryCmd := &InitCmd{Dir: repo, Arch: true, Gitignore: true, DryRun: true, JSON: true}
	if err := dryCmd.Run(cliDry); err != nil {
		t.Fatalf("ctx init --dry-run --json: %v", err)
	}
	var dryRes ctxclient.InitRepoResult
	if err := json.Unmarshal(outDry.Bytes(), &dryRes); err != nil {
		t.Fatalf("unmarshal dry-run json: %v\n%s", err, outDry.String())
	}
	if !dryRes.DryRun || dryRes.BaseBranch != "main" {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	// 2. Реальный запуск (текстовый вывод) с --no-arch --no-gitignore.
	var outText bytes.Buffer
	cliText := &CLI{out: &outText, errOut: &bytes.Buffer{}}
	applyCmd := &InitCmd{Dir: repo, Arch: false, Gitignore: false}
	if err := applyCmd.Run(cliText); err != nil {
		t.Fatalf("ctx init: %v", err)
	}
	if !strings.Contains(outText.String(), "base_branch=main") || !strings.Contains(outText.String(), "Pre-flight аудит") {
		t.Fatalf("unexpected text output:\n%s", outText.String())
	}
}
