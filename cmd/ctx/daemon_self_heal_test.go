package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func shortTestSockDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ctx-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDaemonStatusCommandHealthRPC(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("CTX_HOME", tmpDir)
	sockPath := filepath.Join(shortTestSockDir(t), "d.sock")
	stateDir := filepath.Join(tmpDir, "state")

	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
		Version:    "v9.9.9",
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = d.Start(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var out bytes.Buffer
		cli := &CLI{out: &out}
		cmd := &DaemonStatusCmd{Sock: sockPath}
		if err := cmd.Run(cli); err == nil {
			text := out.String()
			if !strings.Contains(text, "v9.9.9") || !strings.Contains(text, "SSE:") || !strings.Contains(text, "Audit spool:") || !strings.Contains(text, "Wake:") {
				t.Fatalf("unexpected status text output:\n%s", text)
			}
			// Проверяем также --json.
			var jsonOut bytes.Buffer
			cliJSON := &CLI{out: &jsonOut}
			cmdJSON := &DaemonStatusCmd{Sock: sockPath, JSON: true}
			if err := cmdJSON.Run(cliJSON); err != nil {
				t.Fatalf("DaemonStatusCmd --json: %v", err)
			}
			var health hookwire.HealthStatus
			if err := json.Unmarshal(jsonOut.Bytes(), &health); err != nil {
				t.Fatalf("invalid json output: %v\n%s", err, jsonOut.String())
			}
			if health.Version != "v9.9.9" {
				t.Fatalf("expected version v9.9.9, got %q", health.Version)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("daemon did not become ready for status command")
}

func TestHookAutoStartSuccessWithin500ms(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("CTX_HOME", tmpDir)
	sockPath := filepath.Join(shortTestSockDir(t), "d.sock")
	stateDir := filepath.Join(tmpDir, "state")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	origStart := startHookDaemonFn
	origWait := hookAutostartWait
	t.Cleanup(func() {
		startHookDaemonFn = origStart
		hookAutostartWait = origWait
	})
	hookAutostartWait = 500 * time.Millisecond
	startHookDaemonFn = func(sp string) error {
		attempts.Add(1)
		d, err := harness.NewDaemon(harness.DaemonConfig{
			SocketPath: sp,
			StateDir:   stateDir,
			Version:    "v1.0.0",
		}, nil)
		if err != nil {
			return err
		}
		go func() { _ = d.Start(ctx) }()
		return nil
	}

	payload := `{"session_id":"s-auto","hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"path":"README.md"}}`
	var stdout, stderr bytes.Buffer
	code := runHook("codex", "PreToolUse", sockPath, tmpDir, 2*time.Second, strings.NewReader(payload), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 after autostart, got %d (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected exactly 1 autostart attempt, got %d", attempts.Load())
	}
}

func TestHookAutoStartTimeoutFailClosed(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("CTX_HOME", tmpDir)
	sockPath := filepath.Join(shortTestSockDir(t), "m.sock")

	var attempts atomic.Int32
	origStart := startHookDaemonFn
	origWait := hookAutostartWait
	t.Cleanup(func() {
		startHookDaemonFn = origStart
		hookAutostartWait = origWait
	})
	hookAutostartWait = 80 * time.Millisecond
	startHookDaemonFn = func(string) error {
		attempts.Add(1)
		// Имитируем запуск, при котором сокет не поднимается.
		return nil
	}

	payload := `{"session_id":"s-fail","event":"pre_tool","tool_name":"read","tool_args":{"path":"README.md"}}`
	var stdout, stderr bytes.Buffer
	code := runHook("pigo", "pre_tool", sockPath, tmpDir, 2*time.Second, strings.NewReader(payload), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero fail-closed exit code, got 0 (stdout=%q stderr=%q)", stdout.String(), stderr.String())
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected exactly 1 autostart attempt, got %d", attempts.Load())
	}
	combined := stdout.String() + stderr.String()
	if !strings.Contains(combined, "fail-closed") {
		t.Fatalf("expected fail-closed reason, got %q", combined)
	}
}
