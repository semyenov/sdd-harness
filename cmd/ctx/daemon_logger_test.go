package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewDaemonLoggerSameFileNoDoubleWrite(t *testing.T) {
	ctxHome := t.TempDir()
	t.Setenv("CTX_HOME", ctxHome)
	logPath := filepath.Join(ctxHome, "daemon.log")

	stdoutFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open daemon.log as stdout: %v", err)
	}
	defer func() { _ = stdoutFile.Close() }()

	logger, closeLog := newDaemonLoggerFor(stdoutFile, logPath)
	if closeLog != nil {
		defer closeLog()
	}
	logger.Info("daemon started", "component", "test-same-file")
	if closeLog != nil {
		closeLog()
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read daemon.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 JSON log line when stdout targets daemon.log, got %d:\n%s", len(lines), string(raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &parsed); err != nil {
		t.Fatalf("expected valid JSON line, got %v: %q", err, lines[0])
	}
	if parsed["msg"] != "daemon started" {
		t.Fatalf("unexpected log msg: %v", parsed["msg"])
	}
}

func TestNewDaemonLoggerDistinctStdoutWritesBoth(t *testing.T) {
	ctxHome := t.TempDir()
	t.Setenv("CTX_HOME", ctxHome)
	logPath := filepath.Join(ctxHome, "daemon.log")
	otherStdoutPath := filepath.Join(t.TempDir(), "stdout.log")

	stdoutFile, err := os.OpenFile(otherStdoutPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open separate stdout file: %v", err)
	}
	defer func() { _ = stdoutFile.Close() }()

	logger, closeLog := newDaemonLoggerFor(stdoutFile, logPath)
	if closeLog != nil {
		defer closeLog()
	}
	logger.Info("foreground tick", "component", "test-distinct")
	if closeLog != nil {
		closeLog()
	}
	_ = stdoutFile.Close()

	for name, p := range map[string]string{"stdout": otherStdoutPath, "daemon.log": logPath} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != 1 {
			t.Fatalf("expected exactly 1 JSON line in %s, got %d:\n%s", name, len(lines), string(raw))
		}
		if !strings.Contains(lines[0], "foreground tick") {
			t.Fatalf("expected log message in %s, got %q", name, lines[0])
		}
	}

	// Also verify os.Pipe stdout with pre-existing daemon.log and trimmed logPath.
	pipeLogPath := filepath.Join(t.TempDir(), "daemon.log")
	if err := os.WriteFile(pipeLogPath, []byte(""), 0o600); err != nil {
		t.Fatalf("precreate daemon.log: %v", err)
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	pipeLogger, closePipeLog := newDaemonLoggerFor(pw, "  "+pipeLogPath+"  ")
	pipeLogger.Info("pipe tick", "component", "test-pipe")
	if closePipeLog != nil {
		closePipeLog()
	}
	_ = pw.Close()
	pipeOut, err := io.ReadAll(pr)
	_ = pr.Close()
	if err != nil {
		t.Fatalf("read pipe: %v", err)
	}
	if !strings.Contains(string(pipeOut), "pipe tick") {
		t.Fatalf("expected log message on pipe stdout, got %q", string(pipeOut))
	}
	diskOut, err := os.ReadFile(pipeLogPath)
	if err != nil {
		t.Fatalf("read pre-existing daemon.log: %v", err)
	}
	if !strings.Contains(string(diskOut), "pipe tick") {
		t.Fatalf("expected log message in pre-existing daemon.log, got %q", string(diskOut))
	}
}
