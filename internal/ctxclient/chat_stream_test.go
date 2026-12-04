package ctxclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildAgentTurnArgs(t *testing.T) {
	tests := []struct {
		agent  string
		prompt string
		convID string
		want   []string
	}{
		{"agy", "hello", "", []string{"--output-format", "stream-json", "--mode", "accept-edits", "--print=hello"}},
		{"agy", "follow up", "conv-123", []string{"--output-format", "stream-json", "--mode", "accept-edits", "--conversation", "conv-123", "--print=follow up"}},
		{"codex", "implement x", "", []string{"exec", "-c", `sandbox_mode="workspace-write"`, "--json", "implement x"}},
		{"codex", "continue", "thr-9", []string{"exec", "resume", "-c", `sandbox_mode="workspace-write"`, "--json", "thr-9", "continue"}},
		{"pigo", "check tests", "", []string{"--mode", "json", "--json-deltas", "full", "check tests"}},
		{"pigo", "check tests", "sess-5", []string{"--mode", "json", "--json-deltas", "full", "--session", "sess-5", "check tests"}},
	}
	for _, tc := range tests {
		got, err := BuildAgentTurnArgs(tc.agent, tc.prompt, tc.convID)
		if err != nil {
			t.Fatalf("BuildAgentTurnArgs(%s): %v", tc.agent, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("BuildAgentTurnArgs(%s, %q, %q) = %v, want %v", tc.agent, tc.prompt, tc.convID, got, tc.want)
		}
	}
}

func TestParseAgentStreamLineFormats(t *testing.T) {
	// События agy stream-json: init + delta + tool
	evs := ParseAgentStreamLine("agy", `{"type":"system","conversation_id":"conv-abc-1"}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventSession || evs[0].ConversationID != "conv-abc-1" {
		t.Fatalf("unexpected agy session event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"type":"content_block_delta","delta":{"text":"Hello world"}}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventAssistantDelta || evs[0].Text != "Hello world" {
		t.Fatalf("unexpected agy delta event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"type":"tool_use","name":"read_file","status":"opening spec.md"}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventToolStart || evs[0].ToolName != "read_file" {
		t.Fatalf("unexpected agy tool_use event: %+v", evs)
	}
	// Реальные NDJSON-события agy 1.5+ stream-json (init, step_update tool/agent_response, вложенный result)
	evs = ParseAgentStreamLine("agy", `{"event":"init","conversation_id":"conv-real-1"}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventSession || evs[0].ConversationID != "conv-real-1" {
		t.Fatalf("unexpected real agy init event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"event":"step_update","step_update":{"conversation_id":"conv-real-1","step_type":"tool","state":"ACTIVE","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."}}}}`)
	if len(evs) < 2 || evs[1].Kind != AgentEventToolStart || evs[1].ToolName != "run_command" || evs[1].ToolStatus != "go test ./..." {
		t.Fatalf("unexpected real agy tool start event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"event":"step_update","step_update":{"conversation_id":"conv-real-1","step_type":"tool","state":"DONE","tool_name":"run_command"}}`)
	if len(evs) < 2 || evs[1].Kind != AgentEventToolEnd || evs[1].ToolName != "run_command" {
		t.Fatalf("unexpected real agy tool end event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"event":"step_update","step_update":{"conversation_id":"conv-real-1","step_type":"agent_response","state":"ACTIVE","text_delta":"Hello "}}`)
	if len(evs) < 2 || evs[1].Kind != AgentEventAssistantDelta || evs[1].Text != "Hello " {
		t.Fatalf("unexpected real agy delta event: %+v", evs)
	}
	evs = ParseAgentStreamLine("agy", `{"event":"result","result":{"conversation_id":"conv-real-1","status":"SUCCESS","response":"Hello world\n"}}`)
	if len(evs) < 2 || evs[1].Kind != AgentEventAssistantDelta || !evs[1].finalFallback || evs[1].Text != "Hello world\n" {
		t.Fatalf("unexpected real agy result fallback event: %+v", evs)
	}

	// События codex exec --json
	evs = ParseAgentStreamLine("codex", `{"type":"thread.started","thread_id":"thr-42"}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventSession || evs[0].ConversationID != "thr-42" {
		t.Fatalf("unexpected codex thread.started event: %+v", evs)
	}
	evs = ParseAgentStreamLine("codex", `{"type":"item.started","item":{"type":"command_execution","command":"go test ./..."}}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventToolStart || evs[0].ToolStatus != "go test ./..." {
		t.Fatalf("unexpected codex item.started event: %+v", evs)
	}
	evs = ParseAgentStreamLine("codex", `{"type":"item.completed","item":{"type":"command_execution","id":"cmd-1","status":"completed","exit_code":1,"aggregated_output":"test failed"}}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventToolEnd || evs[0].ToolID != "cmd-1" || !evs[0].ToolFailed || evs[0].ToolOutput != "test failed" {
		t.Fatalf("unexpected Codex tool result: %+v", evs)
	}
	evs = ParseAgentStreamLine("codex", `{"type":"item.completed","item":{"type":"agent_message","text":"All tests passed."}}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventAssistantDelta || !strings.Contains(evs[0].Text, "All tests passed.") {
		t.Fatalf("unexpected codex item.completed event: %+v", evs)
	}

	// JSON-события Pi Go, включая дельты из одних пробелов, необходимые для полного стриминга.
	evs = ParseAgentStreamLine("pigo", `{"type":"message_start","role":"model","session_id":"pi-1"}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventSession || evs[0].ConversationID != "pi-1" {
		t.Fatalf("unexpected Pi Go session event: %+v", evs)
	}
	evs = ParseAgentStreamLine("pigo", `{"type":"text_delta","delta":" "}`)
	if len(evs) != 1 || evs[0].Kind != AgentEventAssistantDelta || evs[0].Text != " " {
		t.Fatalf("unexpected Pi Go delta: %+v", evs)
	}
	if evs := ParseAgentStreamLine("pigo", `{"type":"thinking_delta","delta":"thinking"}`); len(evs) != 0 {
		t.Fatalf("unexpected Pi Go thinking event: %+v", evs)
	}

	// Откат на обычную текстовую строку для диагностики адаптера.
	evs = ParseAgentStreamLine("pigo", "Plain streaming line from pi-go")
	if len(evs) != 1 || evs[0].Kind != AgentEventAssistantDelta || !strings.Contains(evs[0].Text, "Plain streaming line") {
		t.Fatalf("unexpected pigo fallback event: %+v", evs)
	}
}

func TestStartAgentTurnStreamingRedactionPersistenceAndCancel(t *testing.T) {
	workDir := t.TempDir()
	initTestGitRepo(t, workDir)

	mockAgent := filepath.Join(t.TempDir(), "mock-agy.sh")
	script := `#!/bin/sh
echo '{"type":"system","conversation_id":"conv-persisted-77"}'
echo '{"type":"tool_use","name":"read_file","status":"reading .context/spec.md"}'
echo '{"type":"tool_result","name":"read_file","status":"ok"}'
echo '{"type":"content_block_delta","delta":{"text":"Working on spec with token secret-tok-999"}}'
`
	if err := os.WriteFile(mockAgent, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	stream, err := StartAgentTurn(context.Background(), AgentTurnOptions{
		Agent:           "agy",
		AgentBin:        mockAgent,
		WorkDir:         workDir,
		Prompt:          "implement task",
		ControlPlaneURL: "http://127.0.0.1:8799",
		Token:           "secret-tok-999",
		HookBin:         "/usr/local/bin/harness-hook",
		NoAutoStart:     true,
	})
	if err != nil {
		t.Fatalf("StartAgentTurn: %v", err)
	}

	var gotSession, gotToolStart, gotToolEnd, gotDone bool
	var fullText strings.Builder
	for ev := range stream.Events {
		switch ev.Kind {
		case AgentEventSession:
			gotSession = ev.ConversationID == "conv-persisted-77"
		case AgentEventToolStart:
			gotToolStart = ev.ToolName == "read_file"
		case AgentEventToolEnd:
			gotToolEnd = ev.ToolName == "read_file"
		case AgentEventAssistantDelta:
			fullText.WriteString(ev.Text)
		case AgentEventDone:
			gotDone = ev.Err == nil && ev.ExitCode == 0
		}
	}

	if !gotSession || !gotToolStart || !gotToolEnd || !gotDone {
		t.Fatalf("missing stream events: session=%v toolStart=%v toolEnd=%v done=%v", gotSession, gotToolStart, gotToolEnd, gotDone)
	}
	if strings.Contains(fullText.String(), "secret-tok-999") {
		t.Fatalf("secret token must be redacted from streamed text: %q", fullText.String())
	}
	if !strings.Contains(fullText.String(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in streamed text: %q", fullText.String())
	}

	// Конфиги хуков и MCP должны быть записаны в worktree.
	if _, err := os.Stat(filepath.Join(workDir, ".agents", "hooks.json")); err != nil {
		t.Fatalf("expected .agents/hooks.json configured: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".agents", "mcp_config.json")); err != nil {
		t.Fatalf("expected .agents/mcp_config.json configured: %v", err)
	}

	// Идентификатор диалога должен быть сохранен в .context/session.json.
	sess, err := LoadSessionBinding(workDir)
	if err != nil || sess.AgentConversationID != "conv-persisted-77" {
		t.Fatalf("expected persisted agent_conversation_id=conv-persisted-77, got %+v err=%v", sess, err)
	}

	// Тест отмены с мок-скриптом, выполняющим sleep.
	slowAgent := filepath.Join(t.TempDir(), "slow-agy.sh")
	slowScript := `#!/bin/sh
echo '{"type":"content_block_delta","delta":{"text":"starting..."}}'
sleep 15
`
	if err := os.WriteFile(slowAgent, []byte(slowScript), 0o755); err != nil {
		t.Fatal(err)
	}
	slowStream, err := StartAgentTurn(context.Background(), AgentTurnOptions{
		Agent:       "agy",
		AgentBin:    slowAgent,
		WorkDir:     workDir,
		Prompt:      "long task",
		HookBin:     "/usr/local/bin/harness-hook",
		NoAutoStart: true,
	})
	if err != nil {
		t.Fatalf("StartAgentTurn slow: %v", err)
	}

	// Читаем первое событие, затем немедленно отменяем и проверяем быстрое завершение.
	firstEv := <-slowStream.Events
	if firstEv.Kind != AgentEventAssistantDelta {
		t.Fatalf("expected initial delta before cancel, got %+v", firstEv)
	}
	startCancel := time.Now()
	slowStream.Cancel()
	var doneEv AgentStreamEvent
	for ev := range slowStream.Events {
		if ev.Kind == AgentEventDone {
			doneEv = ev
		}
	}
	if time.Since(startCancel) > 3*time.Second {
		t.Fatalf("cancellation took too long: %v", time.Since(startCancel))
	}
	if !errors.Is(doneEv.Err, context.Canceled) {
		t.Fatalf("expected context.Canceled on cancel, got %+v", doneEv)
	}
}
