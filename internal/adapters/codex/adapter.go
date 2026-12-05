// Пакет codex адаптирует snake_case-payload из hooks.json OpenAI Codex CLI к формату hookwire.
package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type rawPayload struct {
	SessionID     string         `json:"session_id"`
	HookEventName string         `json:"hook_event_name"`
	CWD           string         `json:"cwd"`
	Prompt        string         `json:"prompt"`
	ToolName      string         `json:"tool_name"`
	ToolUseID     string         `json:"tool_use_id"`
	ToolInput     map[string]any `json:"tool_input"`
	ToolError     string         `json:"tool_error"`
	StopHookAct   bool           `json:"stop_hook_active"`
}

// ParseRequest декодирует snake_case JSON из stdin Codex CLI в hookwire.Request.
func ParseRequest(raw []byte, eventFlag string, cwd string) (hookwire.Request, error) {
	var p rawPayload
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return hookwire.Request{}, fmt.Errorf("parse codex hook stdin: %w", err)
		}
	}
	effectiveCWD := p.CWD
	if effectiveCWD == "" {
		effectiveCWD = cwd
	}
	if effectiveCWD == "" {
		effectiveCWD, _ = os.Getwd()
	}
	return hookwire.Request{
		Agent:              hookwire.AgentCodex,
		Event:              mapEvent(eventFlag, p.HookEventName),
		SessionID:          p.SessionID,
		CWD:                effectiveCWD,
		Prompt:             p.Prompt,
		ToolName:           p.ToolName,
		ToolCallID:         p.ToolUseID,
		ToolArgs:           p.ToolInput,
		ToolError:          p.ToolError,
		ContinuationActive: p.StopHookAct,
	}, nil
}

func mapEvent(flagEv, bodyEv string) hookwire.EventKind {
	v := strings.ToLower(strings.TrimSpace(flagEv))
	if v == "" {
		v = strings.ToLower(strings.TrimSpace(bodyEv))
	}
	switch v {
	case "sessionstart", "session_start":
		return hookwire.EventSessionStart
	case "userpromptsubmit", "before_turn":
		return hookwire.EventBeforeTurn
	case "pretooluse", "pre_tool":
		return hookwire.EventPreTool
	case "posttooluse", "post_tool":
		return hookwire.EventPostTool
	case "stop":
		return hookwire.EventStop
	default:
		return hookwire.EventKind(v)
	}
}

func codexEventName(ev hookwire.EventKind) string {
	switch ev {
	case hookwire.EventSessionStart:
		return "SessionStart"
	case hookwire.EventBeforeTurn:
		return "UserPromptSubmit"
	case hookwire.EventPreTool:
		return "PreToolUse"
	case hookwire.EventPostTool:
		return "PostToolUse"
	case hookwire.EventStop:
		return "Stop"
	default:
		return string(ev)
	}
}

// FormatResponse преобразует канонический вердикт в stdout, stderr и код возврата Codex CLI.
func FormatResponse(ev hookwire.EventKind, resp hookwire.Response) (stdout []byte, stderr string, exitCode int) {
	switch resp.Decision {
	case hookwire.DecisionDeny, hookwire.DecisionContinue:
		reason := resp.Reason
		if reason == "" {
			reason = "blocked by sdd-harness policy"
		}
		return nil, reason, 2
	case hookwire.DecisionAuditUnavailable:
		reason := resp.Reason
		if reason == "" {
			reason = "audit_unavailable: durable audit failed"
		}
		return nil, "audit_unavailable: " + reason, 2
	default:
		if resp.InjectContext != "" && (ev == hookwire.EventSessionStart || ev == hookwire.EventBeforeTurn || ev == hookwire.EventPostTool) {
			out, _ := json.Marshal(map[string]any{
				"hookSpecificOutput": map[string]any{
					"hookEventName":     codexEventName(ev),
					"additionalContext": resp.InjectContext,
				},
			})
			return append(out, '\n'), "", 0
		}
		return []byte("{}\n"), "", 0
	}
}
