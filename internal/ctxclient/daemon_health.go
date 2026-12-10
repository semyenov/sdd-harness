package ctxclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
)

// HookLatencyBudget задает бюджет латентности IPC-вызова хука согласно архитектуре проекта.
const HookLatencyBudget = 25 * time.Millisecond

// DaemonSSEHealth описывает состояние SSE-подключения демона к Control Plane.
type DaemonSSEHealth struct {
	State           string `json:"state"`
	Connected       bool   `json:"connected"`
	LastEventSeq    int64  `json:"last_event_seq"`
	LastConnectedAt string `json:"last_connected_at,omitempty"`
	LastError       string `json:"last_error,omitempty"`
}

// DaemonAuditSpoolHealth описывает read-only состояние буфера аудита демона.
type DaemonAuditSpoolHealth struct {
	ActiveMarkers int  `json:"active_markers"`
	PendingEvents int  `json:"pending_events"`
	Blocked       bool `json:"blocked"`
}

// DaemonWakeHealth описывает статистику доставки wake/уведомлений.
type DaemonWakeHealth struct {
	Attempted  int64  `json:"attempted"`
	Succeeded  int64  `json:"succeeded"`
	Failed     int64  `json:"failed"`
	Skipped    int64  `json:"skipped"`
	LastWakeAt string `json:"last_wake_at,omitempty"`
}

// DaemonHealthStatus описывает телеметрию локального ctx daemon из health RPC.
type DaemonHealthStatus struct {
	Version       string                 `json:"version"`
	PID           int                    `json:"pid"`
	StartedAt     string                 `json:"started_at"`
	UptimeSeconds int64                  `json:"uptime_seconds"`
	SSE           DaemonSSEHealth        `json:"sse"`
	AuditSpool    DaemonAuditSpoolHealth `json:"audit_spool"`
	Wake          DaemonWakeHealth       `json:"wake"`
}

type daemonHealthWireResponse struct {
	Decision string              `json:"decision"`
	Status   string              `json:"status,omitempty"`
	Health   *DaemonHealthStatus `json:"health,omitempty"`
}

// QueryDaemonHealth запрашивает телеметрию работающего ctx daemon по Unix-сокету.
func QueryDaemonHealth(ctx context.Context, sockPath string) (*DaemonHealthStatus, error) {
	sockPath = strings.TrimSpace(sockPath)
	if sockPath == "" {
		return nil, errors.New("empty daemon socket path")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	deadline := time.Now().Add(1 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)

	if _, err := conn.Write([]byte("{\"event\":\"health\"}\n")); err != nil {
		return nil, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var resp daemonHealthWireResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("invalid daemon health response: %w", err)
	}
	if resp.Health == nil {
		return nil, errors.New("daemon health response missing health payload")
	}
	return resp.Health, nil
}

// DaemonVersionsMismatch возвращает true, если версии демона и CLI заданы (не dev) и различаются.
func DaemonVersionsMismatch(daemonVersion, cliVersion string) bool {
	dv := strings.TrimSpace(daemonVersion)
	cv := strings.TrimSpace(cliVersion)
	if dv == "" || cv == "" || dv == "dev" || cv == "dev" {
		return false
	}
	return dv != cv
}

// DaemonRestartOptions задает параметры перезапуска ctx daemon в ctx doctor --fix.
type DaemonRestartOptions struct {
	SockPath        string
	StateDir        string
	ControlPlaneURL string
	Token           string
	ExpectedVersion string
	DaemonBin       string // Путь к бинарнику ctx (по умолчанию os.Executable())
	UseServiceMgr   bool   // Пытаться использовать launchctl/systemctl при стандартном сокете
}

// DaemonRestartResult описывает результат попытки перезапуска ctx daemon.
type DaemonRestartResult struct {
	Restarted bool                `json:"restarted"`
	Reason    string              `json:"reason,omitempty"`
	Method    string              `json:"method,omitempty"`
	Health    *DaemonHealthStatus `json:"health,omitempty"`
}

// RestartHarnessDaemon проверяет состояние ctx daemon и перезапускает его, если сокет недоступен,
// health RPC не отвечает или версия демона расходится с текущей версией бинарника ctx.
func RestartHarnessDaemon(ctx context.Context, opts DaemonRestartOptions) (*DaemonRestartResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sockPath := strings.TrimSpace(opts.SockPath)
	if sockPath == "" {
		sockPath = ctxpaths.DialSocketPath()
	}
	stateDir := strings.TrimSpace(opts.StateDir)
	if stateDir == "" {
		stateDir = ctxpaths.StateDir()
	}

	curHealth, healthErr := QueryDaemonHealth(ctx, sockPath)
	reason := ""
	switch {
	case healthErr != nil:
		reason = "daemon_unavailable"
	case DaemonVersionsMismatch(curHealth.Version, opts.ExpectedVersion):
		reason = fmt.Sprintf("version_mismatch (%s != %s)", curHealth.Version, opts.ExpectedVersion)
	default:
		return &DaemonRestartResult{
			Restarted: false,
			Reason:    "healthy",
			Health:    curHealth,
		}, nil
	}

	method := "direct"
	if opts.UseServiceMgr && isDefaultDaemonSock(sockPath) {
		if restarted, mgrMethod := tryRestartManagedDaemonService(ctx); restarted {
			method = mgrMethod
			if h, err := waitForDaemonHealth(ctx, sockPath, 3*time.Second); err == nil {
				return &DaemonRestartResult{
					Restarted: true,
					Reason:    reason,
					Method:    method,
					Health:    h,
				}, nil
			}
		}
	}

	// Fallback: мягко останавливаем старый процесс по PID (если известен), чистим протухший сокет и запускаем новый.
	if curHealth != nil && curHealth.PID > 1 && curHealth.PID != os.Getpid() {
		stopProcessGracefully(curHealth.PID, 2*time.Second)
	}
	_ = os.Remove(sockPath)

	daemonBin := strings.TrimSpace(opts.DaemonBin)
	if daemonBin == "" {
		if exe, err := os.Executable(); err == nil {
			daemonBin = exe
		}
	}
	if daemonBin == "" {
		return nil, errors.New("не удалось определить путь к бинарнику ctx для перезапуска демона")
	}

	if err := startDetachedDaemonFn(daemonBin, sockPath, stateDir, opts.ControlPlaneURL, opts.Token); err != nil {
		return nil, fmt.Errorf("запуск ctx daemon: %w", err)
	}
	h, err := waitForDaemonHealth(ctx, sockPath, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("ctx daemon не ответил на health RPC после перезапуска: %w", err)
	}
	return &DaemonRestartResult{
		Restarted: true,
		Reason:    reason,
		Method:    method,
		Health:    h,
	}, nil
}

func isDefaultDaemonSock(sockPath string) bool {
	return filepath.Clean(sockPath) == filepath.Clean(ctxpaths.DaemonSocketPath())
}

func tryRestartManagedDaemonService(ctx context.Context) (bool, string) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false, ""
	}
	switch runtime.GOOS {
	case "darwin":
		plist := filepath.Join(home, "Library", "LaunchAgents", "io.ctx.daemon.plist")
		if _, err := os.Stat(plist); err != nil {
			return false, ""
		}
		uid := fmt.Sprintf("gui/%d", os.Getuid())
		if err := exec.CommandContext(ctx, "launchctl", "kickstart", "-k", uid+"/io.ctx.daemon").Run(); err == nil {
			return true, "launchctl"
		}
		_ = exec.CommandContext(ctx, "launchctl", "bootout", uid+"/io.ctx.daemon").Run()
		if err := exec.CommandContext(ctx, "launchctl", "bootstrap", uid, plist).Run(); err == nil {
			return true, "launchctl"
		}
		return false, ""
	case "linux":
		unit := filepath.Join(home, ".config", "systemd", "user", "ctx-daemon.service")
		if _, err := os.Stat(unit); err != nil {
			return false, ""
		}
		if err := exec.CommandContext(ctx, "systemctl", "--user", "restart", "ctx-daemon.service").Run(); err == nil {
			return true, "systemd"
		}
		return false, ""
	default:
		return false, ""
	}
}

func stopProcessGracefully(pid int, wait time.Duration) {
	proc, err := os.FindProcess(pid)
	if err != nil || proc == nil {
		return
	}
	_ = proc.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var startDetachedDaemonFn = startDetachedDaemon

func startDetachedDaemon(daemonBin, sockPath, stateDir, cpURL, token string) error {
	logPath := ctxpaths.DaemonLogPath()
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	var args []string
	base := filepath.Base(daemonBin)
	if base != "harnessd" {
		args = []string{"daemon", "run", "--sock", sockPath, "--state-dir", stateDir}
	}
	cmd := exec.CommandContext(context.Background(), daemonBin, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"SDD_HARNESS_STATE_DIR="+stateDir,
	)
	if strings.TrimSpace(cpURL) != "" {
		cmd.Env = append(cmd.Env, "CONTROL_PLANE_URL="+cpURL)
	}
	if strings.TrimSpace(token) != "" {
		cmd.Env = append(cmd.Env, "CONTROL_PLANE_TOKEN="+token)
	}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	_ = logFile.Close()
	go func() { _ = cmd.Wait() }()
	return nil
}

func waitForDaemonHealth(ctx context.Context, sockPath string, timeout time.Duration) (*DaemonHealthStatus, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		h, err := QueryDaemonHealth(ctx, sockPath)
		if err == nil && h != nil {
			return h, nil
		}
		lastErr = err
		time.Sleep(50 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("timeout waiting for daemon health")
	}
	return nil, lastErr
}

// HookDryRunResult содержит результат dry-run проверки одного диалекта хука.
type HookDryRunResult struct {
	Agent      string  `json:"agent"`
	OK         bool    `json:"ok"`
	LatencyMs  float64 `json:"latency_ms"`
	OverBudget bool    `json:"over_budget"`
	Error      string  `json:"error,omitempty"`
}

// RunHooksDryRun выполняет dry-run проверку диалектов agy, codex и pigo через Unix-сокет демона
// с замером латентности относительно бюджета <25 ms без мутации состояния демона.
func RunHooksDryRun(ctx context.Context, sockPath, dir string) []HookDryRunResult {
	if ctx == nil {
		ctx = context.Background()
	}
	agents := []string{"agy", "codex", "pigo"}
	results := make([]HookDryRunResult, 0, len(agents))
	for _, agent := range agents {
		start := time.Now()
		res := HookDryRunResult{Agent: agent}
		reqPayload := map[string]any{
			"agent":      agent,
			"event":      "pre_tool",
			"session_id": "doctor-dry-run",
			"cwd":        dir,
			"tool_name":  "read",
			"dry_run":    true,
		}
		resp, err := callDaemonDryRunJSON(ctx, sockPath, reqPayload)
		elapsed := time.Since(start)
		res.LatencyMs = float64(elapsed.Microseconds()) / 1000.0
		res.OverBudget = elapsed >= HookLatencyBudget
		if err != nil {
			res.Error = "ipc: " + err.Error()
		} else if resp.Decision != "allow" {
			res.Error = "unexpected dry-run decision=" + resp.Decision
		} else {
			res.OK = true
		}
		results = append(results, res)
	}
	return results
}

func callDaemonDryRunJSON(ctx context.Context, sockPath string, payload map[string]any) (daemonHealthWireResponse, error) {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "unix", sockPath)
	if err != nil {
		return daemonHealthWireResponse{}, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(1 * time.Second))

	encoded, err := json.Marshal(payload)
	if err != nil {
		return daemonHealthWireResponse{}, err
	}
	if _, err := conn.Write(append(encoded, '\n')); err != nil {
		return daemonHealthWireResponse{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return daemonHealthWireResponse{}, err
	}
	var resp daemonHealthWireResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return daemonHealthWireResponse{}, fmt.Errorf("invalid daemon response: %w", err)
	}
	return resp, nil
}

// FormatDurationCompact форматирует аптайм в компактном виде (например, 12s, 4m30s, 2h15m).
func FormatDurationCompact(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	if seconds < 60 {
		return strconv.FormatInt(seconds, 10) + "s"
	}
	mins := seconds / 60
	secs := seconds % 60
	if mins < 60 {
		return fmt.Sprintf("%dm%ds", mins, secs)
	}
	hours := mins / 60
	remMins := mins % 60
	return fmt.Sprintf("%dh%dm", hours, remMins)
}
