//go:build unix

package harness_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestDaemonSingleInstanceFlock(t *testing.T) {
	t.Parallel()

	// macOS ограничивает длину пути Unix-сокета 104 байтами, поэтому используем короткий путь в /tmp.
	tmp, err := os.MkdirTemp("", "ctxd-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	sockPath := filepath.Join(tmp, "d.sock")
	stateDir := filepath.Join(tmp, "st")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	d1, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
	}, logger)
	if err != nil {
		t.Fatalf("NewDaemon(1): %v", err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh1 := make(chan error, 1)
	go func() {
		errCh1 <- d1.Start(ctx1)
	}()

	// Дожидаемся готовности первого сокета.
	deadline := time.Now().Add(3 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		conn, dialErr := net.DialTimeout("unix", sockPath, 50*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			ready = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !ready {
		cancel1()
		t.Fatalf("first daemon socket %s did not become ready", sockPath)
	}

	// Второй демон на том же сокете должен сразу завершиться с ErrDaemonAlreadyRunning.
	d2, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
	}, logger)
	if err != nil {
		cancel1()
		t.Fatalf("NewDaemon(2): %v", err)
	}
	err2 := d2.Start(context.Background())
	if !errors.Is(err2, harness.ErrDaemonAlreadyRunning) {
		cancel1()
		t.Fatalf("expected ErrDaemonAlreadyRunning, got: %v", err2)
	}

	// Сокет первого демона должен остаться доступным.
	conn, err := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
	if err != nil {
		cancel1()
		t.Fatalf("first daemon socket disrupted after second Start attempt: %v", err)
	}
	_ = conn.Close()

	// После штатной остановки первого демона новый экземпляр должен запуститься успешно.
	cancel1()
	if err1 := <-errCh1; err1 != nil {
		t.Fatalf("first daemon shutdown error: %v", err1)
	}

	d3, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath: sockPath,
		StateDir:   stateDir,
	}, logger)
	if err != nil {
		t.Fatalf("NewDaemon(3): %v", err)
	}
	ctx3, cancel3 := context.WithCancel(context.Background())
	errCh3 := make(chan error, 1)
	go func() {
		errCh3 <- d3.Start(ctx3)
	}()

	deadline = time.Now().Add(3 * time.Second)
	ready = false
	for time.Now().Before(deadline) {
		c, dialErr := net.DialTimeout("unix", sockPath, 50*time.Millisecond)
		if dialErr == nil {
			_ = c.Close()
			ready = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cancel3()
	if !ready {
		t.Fatalf("restarted daemon socket %s did not become ready", sockPath)
	}
	if err3 := <-errCh3; err3 != nil {
		t.Fatalf("restarted daemon shutdown error: %v", err3)
	}
}
