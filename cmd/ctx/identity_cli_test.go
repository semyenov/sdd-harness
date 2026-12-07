package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestCLIAgentAndTaintIdentityHeaders(t *testing.T) {
	wt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	sessRaw, _ := json.Marshal(harness.SessionBinding{
		SessionID:           "sess-local-1",
		AgentConversationID: "conv-42",
		WorktreeRoot:        wt,
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), sessRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	var gotExec, gotAgent, gotSession string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotExec = r.Header.Get("X-Executor-Kind")
		gotAgent = r.Header.Get("X-Agent-Kind")
		gotSession = r.Header.Get("X-Agent-Session")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"page":{"id":"11111111-1111-1111-1111-111111111111","content_sha256":"abc","status":"open"},"page_path":"/p/11111111-1111-1111-1111-111111111111"}`))
	}))
	defer srv.Close()

	// 1. ctx agent page create с SDD_AGENT_KIND=codex отправляет X-Executor-Kind=agent, X-Agent-Kind=codex, X-Agent-Session=conv-42.
	t.Setenv("SDD_AGENT_KIND", "codex")
	t.Setenv("SDD_SESSION_ID", "")
	var out, errOut bytes.Buffer
	err := runCLI([]string{
		"--url", srv.URL,
		"--token", "tok-1",
		"agent", "page", "create",
		"--dir", wt,
		"--title", "Check",
		"--body", "Plan",
		"--mode", "single",
		"--option", "A:OK",
	}, nil, &out, &errOut)
	if err != nil {
		t.Fatalf("ctx agent page create failed: %v (stderr=%s)", err, errOut.String())
	}
	if gotExec != "agent" || gotAgent != "codex" || gotSession != "conv-42" {
		t.Fatalf("unexpected agent headers: exec=%q agent=%q session=%q", gotExec, gotAgent, gotSession)
	}

	// 1b. Вызов из подкаталога worktree поднимается к корню и находит .ctx/session.json; при пустом SDD_AGENT_KIND ставит "agent".
	subDir := filepath.Join(wt, "internal", "api")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDD_AGENT_KIND", "")
	t.Setenv("SDD_SESSION_ID", "")
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "tok-1",
		"agent", "page", "create",
		"--dir", subDir,
		"--title", "Subdir Check",
		"--body", "Plan",
		"--mode", "single",
		"--option", "A:OK",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent from subdir failed: %v", err)
	}
	if gotExec != "agent" || gotAgent != "agent" || gotSession != "conv-42" {
		t.Fatalf("unexpected subdir agent headers: exec=%q agent=%q session=%q", gotExec, gotAgent, gotSession)
	}

	// 1c. Клиентская санитизация грязных/кириллических/CRLF значений SDD_AGENT_KIND и SDD_SESSION_ID (не падает на http.Client.Do).
	t.Setenv("SDD_AGENT_KIND", "агент\r\nплохой")
	t.Setenv("SDD_SESSION_ID", "сессия\nплохая")
	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{
		"--url", srv.URL,
		"--token", "tok-1",
		"agent", "page", "create",
		"--dir", wt,
		"--title", "Sanitized Check",
		"--body", "Plan",
		"--mode", "single",
		"--option", "A:OK",
	}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx agent with dirty env should sanitize cleanly, got err=%v", err)
	}
	if gotExec != "agent" || gotAgent != "agent" || gotSession != "conv-42" {
		t.Fatalf("expected sanitized fallback agent/conv-42, got exec=%q agent=%q session=%q", gotExec, gotAgent, gotSession)
	}

	// 1d. Приоритет валидного SDD_SESSION_ID над .ctx/session.json и передача заголовков в SSE ListEventsOnce.
	var sseExec, sseAgent, sseSession string
	sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sseExec = r.Header.Get("X-Executor-Kind")
		sseAgent = r.Header.Get("X-Agent-Kind")
		sseSession = r.Header.Get("X-Agent-Session")
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
	}))
	defer sseSrv.Close()
	t.Setenv("SDD_AGENT_KIND", "agy")
	t.Setenv("SDD_SESSION_ID", "env-sess-99")
	cliSSE := &CLI{URL: sseSrv.URL, Token: "tok-1"}
	cSSE := cliSSE.clientForDir(wt)
	if _, err := cSSE.ListEventsOnce(context.Background(), 0); err != nil {
		t.Fatalf("ListEventsOnce: %v", err)
	}
	if sseExec != "agent" || sseAgent != "agy" || sseSession != "env-sess-99" {
		t.Fatalf("unexpected SSE identity headers: exec=%q agent=%q session=%q", sseExec, sseAgent, sseSession)
	}

	// 1e. BuildAgentCommand пробрасывает SDD_AGENT_KIND в окружение запускаемого агента.
	t.Setenv("SDD_AGENT_KIND", "")
	t.Setenv("SDD_SESSION_ID", "")
	agentGitDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(agentGitDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		WorkDir:         agentGitDir,
		Agent:           "codex",
		ControlPlaneURL: "http://127.0.0.1:8799",
		Token:           "tok",
		NoAutoStart:     true,
	})
	if err != nil {
		t.Fatalf("BuildAgentCommand: %v", err)
	}
	foundEnvAgent := false
	for _, kv := range cmd.Env {
		if kv == "SDD_AGENT_KIND=codex" {
			foundEnvAgent = true
			break
		}
	}
	if !foundEnvAgent {
		t.Fatalf("expected SDD_AGENT_KIND=codex in BuildAgentCommand env")
	}

	// 2. Обычный человеческий вызов без SDD_AGENT_KIND и вне `ctx agent` не отправляет агентские заголовки.
	t.Setenv("SDD_AGENT_KIND", "")
	cli := &CLI{URL: srv.URL, Token: "tok-1"}
	cHuman := cli.clientForDir(wt)
	if cHuman.ExecutorKind != "" || cHuman.AgentKind != "" || cHuman.SessionID != "" {
		t.Fatalf("expected empty agent headers for human CLI, got %+v", cHuman)
	}

	// 3. Даже вне `ctx agent`, если задан SDD_AGENT_KIND (taint), клиент маркируется как agent.
	t.Setenv("SDD_AGENT_KIND", "agy")
	cTainted := cli.clientForDir(wt)
	if cTainted.ExecutorKind != "agent" || cTainted.AgentKind != "agy" || cTainted.SessionID != "conv-42" {
		t.Fatalf("expected tainted agent headers, got %+v", cTainted)
	}

	// 4. WriteWorktreeMCP пробрасывает X-Executor-Kind и X-Agent-Kind для agy, codex и pigo.
	gitDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gitDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"agy", "codex", "pigo"} {
		if err := ctxclient.WriteWorktreeMCP(gitDir, agent, "http://127.0.0.1:8799", "tok", "", ""); err != nil {
			t.Fatalf("WriteWorktreeMCP(%s): %v", agent, err)
		}
	}
	agyCfg, err := os.ReadFile(filepath.Join(gitDir, ".agents", "mcp_config.json"))
	if err != nil || !strings.Contains(string(agyCfg), `"X-Agent-Kind": "agy"`) || !strings.Contains(string(agyCfg), `"X-Executor-Kind": "agent"`) {
		t.Fatalf("expected agy MCP agent headers, err=%v body=%s", err, string(agyCfg))
	}
	codexCfg, err := os.ReadFile(filepath.Join(gitDir, ".codex", "config.toml"))
	if err != nil || !strings.Contains(string(codexCfg), `"X-Agent-Kind" = "codex"`) || !strings.Contains(string(codexCfg), `"X-Executor-Kind" = "agent"`) {
		t.Fatalf("expected codex MCP agent headers, err=%v body=%s", err, string(codexCfg))
	}
	pigoCfg, err := os.ReadFile(filepath.Join(gitDir, ".pi-go", "config.json"))
	if err != nil || !strings.Contains(string(pigoCfg), `"X-Agent-Kind": "pigo"`) || !strings.Contains(string(pigoCfg), `"X-Executor-Kind": "agent"`) {
		t.Fatalf("expected pigo MCP agent headers, err=%v body=%s", err, string(pigoCfg))
	}
}
