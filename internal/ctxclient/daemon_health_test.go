package ctxclient

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func shortSockPath(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ctx-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, name)
}

func startTestDaemon(t *testing.T, version string) (string, string, context.CancelFunc) {
	t.Helper()
	tmpDir := t.TempDir()
	sockPath := shortSockPath(t, "d.sock")
	stateDir := filepath.Join(tmpDir, "state")

	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
		Version:    version,
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		_ = d.Start(ctx)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if IsHarnessDaemonReachable(sockPath) {
			return sockPath, stateDir, cancel
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	t.Fatalf("test daemon socket %s did not become ready", sockPath)
	return "", "", nil
}

func TestDoctorHarnessDaemonVersionMismatch(t *testing.T) {
	sockPath, _, cancel := startTestDaemon(t, "v1.0.0")
	defer cancel()

	// Совпадающая версия -> ok.
	okCheck := checkHarnessDaemon(context.Background(), sockPath, "v1.0.0")
	if okCheck.Status != DoctorStatusOK {
		t.Fatalf("expected ok status, got %+v", okCheck)
	}
	if !strings.Contains(okCheck.Summary, "v=v1.0.0") || !strings.Contains(okCheck.Summary, "sse=disabled") {
		t.Fatalf("unexpected summary: %s", okCheck.Summary)
	}

	// Расхождение версий -> warn с подсказкой ctx doctor --fix.
	warnCheck := checkHarnessDaemon(context.Background(), sockPath, "v2.0.0")
	if warnCheck.Status != DoctorStatusWarn {
		t.Fatalf("expected warn status on version mismatch, got %+v", warnCheck)
	}
	if !strings.Contains(warnCheck.Summary, "daemon=v1.0.0, cli=v2.0.0") {
		t.Fatalf("expected version mismatch details in summary, got %s", warnCheck.Summary)
	}
	if !strings.Contains(warnCheck.Hint, "ctx doctor --fix") {
		t.Fatalf("expected ctx doctor --fix hint, got %s", warnCheck.Hint)
	}
}

func TestDoctorHooksDryRun(t *testing.T) {
	t.Run("all dialects ok under 25ms", func(t *testing.T) {
		sockPath, _, cancel := startTestDaemon(t, "v1.0.0")
		defer cancel()

		ch := checkHooksDryRun(context.Background(), sockPath, t.TempDir(), nil)
		if ch.Status != DoctorStatusOK {
			t.Fatalf("expected ok status, got %+v", ch)
		}
		for _, agent := range []string{"agy=", "codex=", "pigo="} {
			if !strings.Contains(ch.Summary, agent) {
				t.Fatalf("expected %s in summary %q", agent, ch.Summary)
			}
		}
	})

	t.Run("slow daemon exceeds 25ms budget -> warn", func(t *testing.T) {
		sockPath := shortSockPath(t, "slow.sock")
		ln, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		defer func() { _ = ln.Close() }()

		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer func() { _ = c.Close() }()
					_, _ = bufio.NewReader(c).ReadBytes('\n')
					time.Sleep(35 * time.Millisecond)
					raw, _ := json.Marshal(map[string]any{"decision": "allow", "status": "dry_run_ok"})
					_, _ = c.Write(append(raw, '\n'))
				}(conn)
			}
		}()

		ch := checkHooksDryRun(context.Background(), sockPath, t.TempDir(), nil)
		if ch.Status != DoctorStatusWarn {
			t.Fatalf("expected warn status on >25ms latency, got %+v", ch)
		}
		if !strings.Contains(ch.Summary, "25ms") {
			t.Fatalf("expected budget mention in summary, got %q", ch.Summary)
		}
	})

	t.Run("broken daemon response -> fail", func(t *testing.T) {
		sockPath := shortSockPath(t, "bad.sock")
		ln, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		defer func() { _ = ln.Close() }()

		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer func() { _ = c.Close() }()
					_, _ = bufio.NewReader(c).ReadBytes('\n')
					_, _ = c.Write([]byte("not-json\n"))
				}(conn)
			}
		}()

		ch := checkHooksDryRun(context.Background(), sockPath, t.TempDir(), nil)
		if ch.Status != DoctorStatusFail {
			t.Fatalf("expected fail status on broken IPC, got %+v", ch)
		}
	})
}

func TestRestartHarnessDaemonUnavailableAndVersionMismatch(t *testing.T) {
	t.Run("starts unavailable daemon", func(t *testing.T) {
		tmpDir := t.TempDir()
		t.Setenv("CTX_HOME", tmpDir)
		sockPath := shortSockPath(t, "r.sock")
		stateDir := filepath.Join(tmpDir, "state")

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		origStart := startDetachedDaemonFn
		t.Cleanup(func() { startDetachedDaemonFn = origStart })
		startDetachedDaemonFn = func(_, sp, sd, _, _ string) error {
			d, err := harness.NewDaemon(harness.DaemonConfig{
				SocketPath: sp,
				StateDir:   sd,
				Version:    "v2.0.0",
			}, nil)
			if err != nil {
				return err
			}
			go func() { _ = d.Start(ctx) }()
			return nil
		}

		res, err := RestartHarnessDaemon(context.Background(), DaemonRestartOptions{
			SockPath:        sockPath,
			StateDir:        stateDir,
			ExpectedVersion: "v2.0.0",
			DaemonBin:       "/fake/ctx",
			UseServiceMgr:   false,
		})
		if err != nil {
			t.Fatalf("RestartHarnessDaemon: %v", err)
		}
		if !res.Restarted || res.Reason != "daemon_unavailable" {
			t.Fatalf("expected restart due to daemon_unavailable, got %+v", res)
		}
		if res.Health == nil || res.Health.Version != "v2.0.0" {
			t.Fatalf("expected new daemon v2.0.0, got %+v", res.Health)
		}
	})

	t.Run("restarts daemon on version mismatch", func(t *testing.T) {
		sockPath, stateDir, cancelOld := startTestDaemon(t, "v1.0.0")
		defer cancelOld()

		ctxNew, cancelNew := context.WithCancel(context.Background())
		defer cancelNew()

		origStart := startDetachedDaemonFn
		t.Cleanup(func() { startDetachedDaemonFn = origStart })
		startDetachedDaemonFn = func(_, sp, sd, _, _ string) error {
			cancelOld()
			time.Sleep(20 * time.Millisecond)
			d, err := harness.NewDaemon(harness.DaemonConfig{
				SocketPath: sp,
				StateDir:   sd,
				Version:    "v2.0.0",
			}, nil)
			if err != nil {
				return err
			}
			go func() { _ = d.Start(ctxNew) }()
			return nil
		}

		res, err := RestartHarnessDaemon(context.Background(), DaemonRestartOptions{
			SockPath:        sockPath,
			StateDir:        stateDir,
			ExpectedVersion: "v2.0.0",
			DaemonBin:       "/fake/ctx",
			UseServiceMgr:   false,
		})
		if err != nil {
			t.Fatalf("RestartHarnessDaemon: %v", err)
		}
		if !res.Restarted || !strings.Contains(res.Reason, "version_mismatch") {
			t.Fatalf("expected restart due to version_mismatch, got %+v", res)
		}
		if res.Health == nil || res.Health.Version != "v2.0.0" {
			t.Fatalf("expected new daemon v2.0.0, got %+v", res.Health)
		}
	})
}
