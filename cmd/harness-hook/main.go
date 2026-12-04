// Команда harness-hook -- это тонкая прослойка хуков только на stdlib (запуск <5 ms),
// которая нормализует payload хуков жизненного цикла pi-go, codex и agy, обращается к harnessd
// по локальному Unix-сокету и возвращает нативные ответы протокола.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/adapters/agy"
	"github.com/sdd-harness/sdd-harness/internal/adapters/codex"
	"github.com/sdd-harness/sdd-harness/internal/adapters/pigo"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func main() {
	agentFlag := flag.String("agent", "", "диалект агента: pigo, codex, agy")
	eventFlag := flag.String("event", "", "имя события жизненного цикла")
	sockFlag := flag.String("sock", envOrDefault("SDD_HARNESS_SOCK", "/run/harness/harnessd.sock"), "путь к Unix-сокету harnessd")
	cwdFlag := flag.String("cwd", "", "необязательное переопределение рабочей директории")
	timeoutFlag := flag.Duration("timeout", 25*time.Second, "таймаут IPC")
	flag.Parse()

	os.Exit(run(*agentFlag, *eventFlag, *sockFlag, *cwdFlag, *timeoutFlag, os.Stdin, os.Stdout, os.Stderr))
}

func run(agent, event, sockPath, cwd string, timeout time.Duration, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "harness-hook: read stdin: %v\n", err)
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
		_, _ = fmt.Fprintf(stderr, "harness-hook: unsupported agent %q (expected pigo, codex, or agy)\n", agent)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "harness-hook: %v\n", err)
		return 2
	}

	resp, err := callDaemon(sockPath, req, timeout)
	if err != nil {
		// Для критичных к безопасности хуков работаем в режиме fail-closed, если демон недоступен.
		if req.Event == hookwire.EventPreTool || req.Event == hookwire.EventBeforeTurn {
			resp = hookwire.Response{
				Decision: hookwire.DecisionDeny,
				Reason:   fmt.Sprintf("harnessd unavailable (fail-closed): %v", err),
			}
		} else {
			_, _ = fmt.Fprintf(stderr, "harness-hook: harnessd unavailable: %v\n", err)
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

func callDaemon(sockPath string, req hookwire.Request, timeout time.Duration) (hookwire.Response, error) {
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
	if err != nil {
		return hookwire.Response{}, err
	}
	var resp hookwire.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return hookwire.Response{}, err
	}
	return resp, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
