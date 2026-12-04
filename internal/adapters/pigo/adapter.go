// Пакет pigo адаптирует payload stdin/stdout shell-хуков dimetron/pi-go к формату hookwire.
// Проверено по dimetron/pi-go internal/extension/hooks.go.
package pigo

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type rawPayload struct {
	Tool  string         `json:"tool"`
	Event string         `json:"event"`
	Data  map[string]any `json:"data"`
}

// ParseRequest преобразует JSON из stdin pi-go вида {"tool","data"} или {"event","data"} в hookwire.Request.
func ParseRequest(raw []byte, eventFlag string, cwd string) (hookwire.Request, error) {
	var p rawPayload
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return hookwire.Request{}, fmt.Errorf("parse pigo hook stdin: %w", err)
		}
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	ev := mapEvent(eventFlag, p.Event)
	req := hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    ev,
		CWD:      cwd,
		ToolName: p.Tool,
		ToolArgs: p.Data,
	}
	if p.Data != nil {
		if s, ok := p.Data["session_id"].(string); ok {
			req.SessionID = s
		}
		if s, ok := p.Data["cwd"].(string); ok && s != "" {
			req.CWD = s
		}
		if s, ok := p.Data["prompt"].(string); ok {
			req.Prompt = s
		}
		if s, ok := p.Data["error"].(string); ok {
			req.ToolError = s
		}
	}
	return req, nil
}

func mapEvent(flagEv, bodyEv string) hookwire.EventKind {
	v := strings.ToLower(strings.TrimSpace(flagEv))
	if v == "" {
		v = strings.ToLower(strings.TrimSpace(bodyEv))
	}
	switch v {
	case "session_start", "start":
		return hookwire.EventSessionStart
	case "before_turn", "user_input_required", "prompt":
		return hookwire.EventBeforeTurn
	case "before_tool", "pre_tool", "pretooluse":
		return hookwire.EventPreTool
	case "after_tool", "post_tool", "posttooluse":
		return hookwire.EventPostTool
	case "turn_complete", "stop":
		return hookwire.EventStop
	default:
		return hookwire.EventKind(v)
	}
}

// FormatResponse преобразует канонический вердикт в stdout, stderr и код возврата pi-go.
func FormatResponse(resp hookwire.Response) (stdout []byte, stderr string, exitCode int) {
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
		if resp.InjectContext != "" {
			return []byte(resp.InjectContext + "\n"), "", 0
		}
		return []byte("{}\n"), "", 0
	}
}
