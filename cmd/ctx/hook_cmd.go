package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/adapters/agy"
	"github.com/sdd-harness/sdd-harness/internal/adapters/codex"
	"github.com/sdd-harness/sdd-harness/internal/adapters/pigo"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// HookCmd документирует подкоманду `ctx hook` в --help; фактический запуск перехватывается
// быстрым fast-path в main() до инициализации Kong.
type HookCmd struct {
	Agent   string        `help:"Диалект агента: pigo, codex, agy"`
	Event   string        `help:"Имя события жизненного цикла"`
	Sock    string        `help:"Путь к Unix-сокету ctx daemon"`
	Cwd     string        `help:"Необязательное переопределение рабочей директории"`
	Timeout time.Duration `default:"25s" help:"Таймаут IPC"`
}

func (c *HookCmd) Run(_ *CLI) error {
	code := runHook(c.Agent, c.Event, defaultHookSock(c.Sock), c.Cwd, c.Timeout, os.Stdin, os.Stdout, os.Stderr)
	if code != 0 {
		os.Exit(code)
	}
	return nil
}

func defaultHookSock(raw string) string {
	if s := strings.TrimSpace(raw); s != "" {
		return s
	}
	return ctxpaths.DialSocketPath()
}

func defaultStateDir(raw string) string {
	if s := strings.TrimSpace(raw); s != "" {
		return s
	}
	return ctxpaths.StateDir()
}

// runHookArgs выполняет fast-path разбор аргументов `ctx hook ...` или `harness-hook ...`
// без инициализации Kong для минимальной задержки вызова хуков.
func runHookArgs(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ctx hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	agentFlag := fs.String("agent", "", "диалект агента: pigo, codex, agy")
	eventFlag := fs.String("event", "", "имя события жизненного цикла")
	sockFlag := fs.String("sock", defaultHookSock(""), "путь к Unix-сокету ctx daemon")
	cwdFlag := fs.String("cwd", "", "необязательное переопределение рабочей директории")
	timeoutFlag := fs.Duration("timeout", 25*time.Second, "таймаут IPC")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	return runHook(*agentFlag, *eventFlag, *sockFlag, *cwdFlag, *timeoutFlag, stdin, stdout, stderr)
}

func runHook(agent, event, sockPath, cwd string, timeout time.Duration, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ctx hook: read stdin: %v\n", err)
		return 2
	}

	var req hookwire.Request
	switch hookwire.AgentKind(agent) {
	case hookwire.AgentPiGo:
		req, err = pigo.ParseRequest(raw, event, cwd)
	case hookwire.AgentCodex:
		req, err = codex.ParseRequest(raw, event, cwd)
	case hookwire.AgentAgy:
		req, err = agy.ParseRequest(raw, event, cwd)
	default:
		_, _ = fmt.Fprintf(stderr, "ctx hook: unsupported agent %q (expected pigo, codex, or agy)\n", agent)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ctx hook: %v\n", err)
		return 2
	}

	resp, err := callDaemonSock(sockPath, req, timeout)
	if err != nil && tryAutoStartDaemonForHook(sockPath) {
		resp, err = callDaemonSock(sockPath, req, timeout)
	}
	if err != nil {
		if req.Event == hookwire.EventPreTool || req.Event == hookwire.EventBeforeTurn {
			resp = hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("ctx daemon unavailable (fail-closed): %v", err),
			}
		} else {
			_, _ = fmt.Fprintf(stderr, "ctx hook: daemon unavailable: %v\n", err)
			resp = hookwire.Response{Decision: hookwire.DecisionAllow}
		}
	}

	var out []byte
	var errMsg string
	var code int
	switch req.Agent {
	case hookwire.AgentPiGo:
		out, errMsg, code = pigo.FormatResponse(resp)
	case hookwire.AgentCodex:
		out, errMsg, code = codex.FormatResponse(req.Event, resp)
	case hookwire.AgentAgy:
		out, errMsg, code = agy.FormatResponse(req.Event, resp)
	}
	if len(out) > 0 {
		_, _ = stdout.Write(out)
	}
	if errMsg != "" {
		_, _ = fmt.Fprintln(stderr, errMsg)
	}
	return code
}

func callDaemonSock(sockPath string, req hookwire.Request, timeout time.Duration) (hookwire.Response, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(context.Background(), "unix", sockPath)
	if err != nil {
		return hookwire.Response{}, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	encoded, err := json.Marshal(req)
	if err != nil {
		return hookwire.Response{}, err
	}
	encoded = append(encoded, '\n')
	if _, err := conn.Write(encoded); err != nil {
		return hookwire.Response{}, err
	}

	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return hookwire.Response{}, err
	}
	var resp hookwire.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return hookwire.Response{}, fmt.Errorf("invalid daemon response: %w", err)
	}
	return resp, nil
}

// hookAutostartWait ограничивает максимальное время ожидания готовности сокета после 1 попытки запуска демона.
var hookAutostartWait = 500 * time.Millisecond

// startHookDaemonFn запускает локальный ctx daemon в фоне; переопределяется в unit-тестах.
var startHookDaemonFn = defaultStartHookDaemon

func tryAutoStartDaemonForHook(sockPath string) bool {
	if strings.TrimSpace(sockPath) == "" || os.Getenv("CTX_HOOK_NO_AUTOSTART") == "1" {
		return false
	}
	if err := startHookDaemonFn(sockPath); err != nil {
		return false
	}
	deadline := time.Now().Add(hookAutostartWait)
	for time.Now().Before(deadline) {
		d := net.Dialer{Timeout: 25 * time.Millisecond}
		conn, err := d.DialContext(context.Background(), "unix", sockPath)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func resolveHookDaemonCommand(rawExe, sockPath string) (string, []string) {
	exe := strings.TrimSpace(rawExe)
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && strings.TrimSpace(resolved) != "" {
		exe = resolved
	}
	var args []string
	if filepath.Base(exe) != "harnessd" {
		args = []string{"daemon", "run", "--sock", sockPath}
	}
	return exe, args
}

func defaultStartHookDaemon(sockPath string) error {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return fmt.Errorf("resolve executable: %w", err)
	}
	resolvedExe, args := resolveHookDaemonCommand(exe, sockPath)
	logPath := ctxpaths.DaemonLogPath()
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(context.Background(), resolvedExe, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"SDD_HARNESS_SOCK="+sockPath,
		"SDD_HARNESS_STATE_DIR="+ctxpaths.StateDir(),
	)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	_ = logFile.Close()
	return nil
}

// runHooksDryRunWithAdapters прогоняет полный цикл ParseRequest -> Unix IPC (dry_run) -> FormatResponse
// для всех трех адаптеров (agy, codex, pigo) с замером латентности относительно бюджета <25ms.
func runHooksDryRunWithAdapters(_ context.Context, sockPath, dir string) []ctxclient.HookDryRunResult {
	type probe struct {
		agent   hookwire.AgentKind
		event   string
		payload []byte
	}
	probes := []probe{
		{
			agent:   hookwire.AgentAgy,
			event:   "pre_read_code",
			payload: []byte(`{"agent_action_name":"pre_read_code","trajectory_id":"doctor-dry-run","tool_info":{"file_path":"README.md"}}`),
		},
		{
			agent:   hookwire.AgentCodex,
			event:   "PreToolUse",
			payload: []byte(`{"session_id":"doctor-dry-run","hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"path":"README.md"}}`),
		},
		{
			agent:   hookwire.AgentPiGo,
			event:   "pre_tool",
			payload: []byte(`{"session_id":"doctor-dry-run","event":"pre_tool","tool_name":"read","tool_args":{"path":"README.md"}}`),
		},
	}

	results := make([]ctxclient.HookDryRunResult, 0, len(probes))
	for _, p := range probes {
		start := time.Now()
		res := ctxclient.HookDryRunResult{Agent: string(p.agent)}

		var req hookwire.Request
		var err error
		switch p.agent {
		case hookwire.AgentAgy:
			req, err = agy.ParseRequest(p.payload, p.event, dir)
		case hookwire.AgentCodex:
			req, err = codex.ParseRequest(p.payload, p.event, dir)
		case hookwire.AgentPiGo:
			req, err = pigo.ParseRequest(p.payload, p.event, dir)
		}
		if err != nil {
			res.Error = "parse: " + err.Error()
			res.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
			results = append(results, res)
			continue
		}
		req.DryRun = true

		resp, err := callDaemonSock(sockPath, req, 1*time.Second)
		if err != nil {
			res.Error = "ipc: " + err.Error()
			res.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
			results = append(results, res)
			continue
		}

		var code int
		switch p.agent {
		case hookwire.AgentAgy:
			_, _, code = agy.FormatResponse(req.Event, resp)
		case hookwire.AgentCodex:
			_, _, code = codex.FormatResponse(req.Event, resp)
		case hookwire.AgentPiGo:
			_, _, code = pigo.FormatResponse(resp)
		}
		elapsed := time.Since(start)
		res.LatencyMs = float64(elapsed.Microseconds()) / 1000.0
		res.OverBudget = elapsed >= ctxclient.HookLatencyBudget
		if resp.Decision != hookwire.DecisionAllow || code != 0 {
			res.Error = fmt.Sprintf("unexpected dry-run decision=%s exit=%d", resp.Decision, code)
		} else {
			res.OK = true
		}
		results = append(results, res)
	}
	return results
}
