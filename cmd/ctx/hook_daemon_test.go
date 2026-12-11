package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRunHookArgsFailClosedWhenDaemonMissing(t *testing.T) {
	t.Setenv("CTX_HOOK_NO_AUTOSTART", "1")
	sock := filepath.Join(t.TempDir(), "missing.sock")
	var stdout, stderr bytes.Buffer
	in := strings.NewReader(`{"tool_name":"run_command","tool_input":{"command":"ls"}}`)

	_ = runHookArgs([]string{"--agent=agy", "--event=pre_tool", "--sock=" + sock}, in, &stdout, &stderr)
	out := stdout.String()
	if !strings.Contains(out, `"decision":"deny"`) || !strings.Contains(out, "fail-closed") {
		t.Fatalf("expected fail-closed deny JSON, got stdout=%q stderr=%q", out, stderr.String())
	}
}

func TestResolveHookDaemonCommandFollowsSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", dir, err)
	}

	ctxBin := filepath.Join(dir, "ctx")
	if err := os.WriteFile(ctxBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write ctx bin: %v", err)
	}
	hookLink := filepath.Join(dir, "harness-hook")
	if err := os.Symlink(ctxBin, hookLink); err != nil {
		t.Fatalf("symlink harness-hook -> ctx: %v", err)
	}

	sockPath := filepath.Join(dir, "daemon.sock")
	gotExe, gotArgs := resolveHookDaemonCommand(hookLink, sockPath)
	wantExe := filepath.Join(realDir, "ctx")
	if gotExe != wantExe {
		t.Fatalf("resolveHookDaemonCommand(harness-hook symlink) exe = %q, want %q", gotExe, wantExe)
	}
	wantArgs := []string{"daemon", "run", "--sock", sockPath}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("resolveHookDaemonCommand(harness-hook symlink) args = %v, want %v", gotArgs, wantArgs)
	}

	// Direct harnessd binary keeps empty args (argv[0] compat).
	harnessdBin := filepath.Join(dir, "harnessd")
	if err := os.WriteFile(harnessdBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write harnessd bin: %v", err)
	}
	gotHarnessdExe, gotHarnessdArgs := resolveHookDaemonCommand(harnessdBin, sockPath)
	if gotHarnessdExe != filepath.Join(realDir, "harnessd") {
		t.Fatalf("resolveHookDaemonCommand(harnessd) exe = %q, want %q", gotHarnessdExe, filepath.Join(realDir, "harnessd"))
	}
	if len(gotHarnessdArgs) != 0 {
		t.Fatalf("resolveHookDaemonCommand(harnessd) args = %v, want empty", gotHarnessdArgs)
	}

	// Missing path falls back safely without panicking.
	missingExe := filepath.Join(dir, "nonexistent-ctx")
	fallbackExe, fallbackArgs := resolveHookDaemonCommand(missingExe, sockPath)
	if fallbackExe != missingExe {
		t.Fatalf("resolveHookDaemonCommand(missing) exe = %q, want %q", fallbackExe, missingExe)
	}
	if !slices.Equal(fallbackArgs, wantArgs) {
		t.Fatalf("resolveHookDaemonCommand(missing) args = %v, want %v", fallbackArgs, wantArgs)
	}
}
