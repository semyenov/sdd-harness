package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type stubWakeDriver struct {
	err error
}

func (s *stubWakeDriver) Name() string                      { return "stub" }
func (s *stubWakeDriver) Supports(WakeTarget) bool          { return true }
func (s *stubWakeDriver) Wake(context.Context, WakeTarget, WakeSignal) error {
	return s.err
}

func TestDaemonHealthRPCAndDryRun(t *testing.T) {
	tmpDir := t.TempDir()
	sockDir, err := os.MkdirTemp("/tmp", "ctx-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "d.sock")
	stateDir := filepath.Join(tmpDir, "state")

	d, err := NewDaemon(DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
		Version:    "v1.2.3",
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}

	// Подключаем stub WakeRouter для проверки статистики wake.
	wr := NewWakeRouter([]WakeDriver{&stubWakeDriver{}}, 10*time.Millisecond, time.Second, nil)
	d.mu.Lock()
	d.wakeRouter = wr
	d.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- d.Start(ctx)
	}()

	// Ждем готовности сокета.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := net.DialTimeout("unix", sockPath, 50*time.Millisecond); err == nil {
			_ = conn.Close()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Выполняем один wake-сигнал, чтобы проверить счетчики.
	wr.Dispatch([]WakeTarget{{WorktreeRoot: tmpDir, AgentKind: hookwire.AgentCodex, SessionID: "s1"}}, WakeSignal{
		EventSeq:  1,
		EventKind: contracts.EventKind("task.updated"),
		EntityID:  "e1",
	})
	wr.Wait()

	// 1. Запрос health RPC.
	healthResp := sendHookWire(t, sockPath, hookwire.Request{Event: hookwire.EventHealth})
	if healthResp.Decision != hookwire.DecisionAllow || healthResp.Status != "ok" {
		t.Fatalf("unexpected health response: %+v", healthResp)
	}
	if healthResp.Health == nil {
		t.Fatalf("expected non-nil Health payload")
	}
	if healthResp.Health.Version != "v1.2.3" {
		t.Fatalf("expected version v1.2.3, got %q", healthResp.Health.Version)
	}
	if healthResp.Health.PID != os.Getpid() {
		t.Fatalf("expected pid %d, got %d", os.Getpid(), healthResp.Health.PID)
	}
	if healthResp.Health.SSE.State != "disabled" {
		t.Fatalf("expected sse state disabled, got %q", healthResp.Health.SSE.State)
	}
	if healthResp.Health.Wake.Attempted != 1 || healthResp.Health.Wake.Succeeded != 1 {
		t.Fatalf("expected wake stats 1/1, got %+v", healthResp.Health.Wake)
	}

	// 2. Запрос dry_run не должен писать в audit_spool.
	dryResp := sendHookWire(t, sockPath, hookwire.Request{
		Agent:    hookwire.AgentCodex,
		Event:    hookwire.EventPreTool,
		ToolName: "Read",
		DryRun:   true,
	})
	if dryResp.Decision != hookwire.DecisionAllow || dryResp.Status != "dry_run_ok" {
		t.Fatalf("unexpected dry_run response: %+v", dryResp)
	}
	if d.AuditSpool().PendingCount() != 0 {
		t.Fatalf("expected 0 pending audit events after health and dry_run, got %d", d.AuditSpool().PendingCount())
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("daemon exit error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("daemon did not stop in time")
	}
}

func sendHookWire(t *testing.T, sockPath string, req hookwire.Request) hookwire.Response {
	t.Helper()
	conn, err := net.DialTimeout("unix", sockPath, time.Second)
	if err != nil {
		t.Fatalf("dial unix %s: %v", sockPath, err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(time.Second))

	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write: %v", err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var resp hookwire.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return resp
}
