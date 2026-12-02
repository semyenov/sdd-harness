package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initCLITestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("SDD_WORKTREE_PARENT_DIR", "")

	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")
	return dir
}

func TestCLINoArgsNonTTYPrintsConciseUsageAndUnifiedDefaultPort(t *testing.T) {
	_ = initCLITestRepo(t)

	// Default control-plane URL is unified to http://127.0.0.1:8799.
	var cli CLI
	if got := cli.effectiveURL(); got != "http://127.0.0.1:8799" {
		t.Fatalf("expected unified default URL http://127.0.0.1:8799, got %q", got)
	}

	// Non-TTY no-arg invocation prints concise usage cleanly without hanging.
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer rPipe.Close()
	defer wPipe.Close()

	var stdout, stderr bytes.Buffer
	if err := runCLI(nil, rPipe, &stdout, &stderr); err != nil {
		t.Fatalf("runCLI(no args non-TTY) returned error: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{"ctx start <slug>", "ctx next", "ctx go", "status, sync, search, spec, proposal, worktree, chat, tui"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in non-TTY concise usage:\n%s", want, out)
		}
	}
}

func TestCLIStartNextJSONAndRunAdvance(t *testing.T) {
	repo := initCLITestRepo(t)

	// 1. ctx start simplify-ux --why "Reduce workflow friction"
	var stdout, stderr bytes.Buffer
	err := runCLI([]string{"start", "simplify-ux", "--why", "Reduce workflow friction", "--repo", repo}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx start failed: %v\nstderr=%s", err, stderr.String())
	}
	wtDir := filepath.Join(repo, ".worktrees", "feat-simplify-ux")
	if !strings.Contains(stdout.String(), "feat-simplify-ux") || !strings.Contains(stdout.String(), "openspec/changes/simplify-ux") {
		t.Fatalf("unexpected ctx start output:\n%s", stdout.String())
	}
	if issues := openspec.ValidateChange(wtDir, "simplify-ux"); len(issues) > 0 {
		t.Fatalf("ctx start produced invalid OpenSpec: %v", issues)
	}

	// 2. ctx next --json outputs valid NextStep JSON (write_spec right after scaffold).
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"next", "--dir", wtDir, "--json"}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx next --json failed: %v", err)
	}
	var step ctxclient.NextStep
	if err := json.Unmarshal(stdout.Bytes(), &step); err != nil {
		t.Fatalf("invalid JSON from ctx next --json: %v\nraw=%s", err, stdout.String())
	}
	if step.ID != ctxclient.NextStepWriteSpec || step.ChangeName != "simplify-ux" || step.Phase != "spec" {
		t.Fatalf("unexpected NextStep JSON: %+v", step)
	}

	// 3. Author design.md, then ctx next --run advances phase spec -> implement.
	if err := os.WriteFile(filepath.Join(wtDir, "openspec", "changes", "simplify-ux", "design.md"), []byte("# Design: Simplify UX\n\nAuthored content.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"next", "--dir", wtDir, "--run"}, nil, &stdout, &stderr)
	if err != nil {
		t.Fatalf("ctx next --run failed: %v\nstderr=%s", err, stderr.String())
	}
	sess, err := ctxclient.LoadSessionBinding(wtDir)
	if err != nil || sess.Phase != contracts.PhaseImplement {
		t.Fatalf("expected phase=implement after ctx next --run, got %+v err=%v", sess, err)
	}

	// 4. Legacy subcommands remain operational (spec validate, worktree phase, go routing).
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"spec", "validate", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("legacy ctx spec validate failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "openspec validation OK") {
		t.Fatalf("unexpected spec validate output: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{"worktree", "phase", "review", "--dir", wtDir}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("legacy ctx worktree phase failed: %v", err)
	}
	sess2, _ := ctxclient.LoadSessionBinding(wtDir)
	if sess2 == nil || sess2.Phase != contracts.PhaseReview {
		t.Fatalf("expected review phase, got %+v", sess2)
	}

	// Verify ctx go routes to ChatCmd (fails cleanly with invalid agent override).
	stdout.Reset()
	stderr.Reset()
	err = runCLI([]string{"go", "--dir", wtDir, "--agent", "invalid-agent", "--no-auto-d"}, nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unsupported agent") {
		t.Fatalf("expected ctx go to validate agent via ChatCmd, got err=%v", err)
	}
}
