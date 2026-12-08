package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/adapters/agy"
	"github.com/sdd-harness/sdd-harness/internal/adapters/codex"
	"github.com/sdd-harness/sdd-harness/internal/adapters/pigo"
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
	if s := strings.TrimSpace(os.Getenv("SDD_HARNESS_SOCK")); s != "" {
		return s
	}
	if _, err := os.Stat("/run/harness/harnessd.sock"); err == nil {
		return "/run/harness/harnessd.sock"
	}
	return "/tmp/sdd-harnessd.sock"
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
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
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
	if err != nil && err != io.EOF {
		return hookwire.Response{}, err
	}
	var resp hookwire.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return hookwire.Response{}, fmt.Errorf("invalid daemon response: %w", err)
	}
	return resp, nil
}
