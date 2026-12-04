// Пакет agy адаптирует camelCase-payload из hooks.json Antigravity CLI (agy) к формату hookwire.
package agy

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

type rawToolCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type rawPayload struct {
	ConversationID     string       `json:"conversationId"`
	WorkspacePaths     []string     `json:"workspacePaths"`
	HookEventName      string       `json:"hookEventName"`
	CWD                string       `json:"cwd"`
	LastUserInput      string       `json:"lastUserInput"`
	ToolCall           *rawToolCall `json:"toolCall"`
	Error              string       `json:"error"`
	ContinuationActive bool         `json:"continuationActive"`
	TerminationReason  string       `json:"terminationReason"`
}

// ParseRequest декодирует camelCase JSON из stdin agy в hookwire.Request.
func ParseRequest(raw []byte, eventFlag string, cwd string) (hookwire.Request, error) {
	var p rawPayload
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return hookwire.Request{}, fmt.Errorf("parse agy hook stdin: %w", err)
		}
	}
	effectiveCWD := p.CWD
	if effectiveCWD == "" && len(p.WorkspacePaths) > 0 {
		effectiveCWD = p.WorkspacePaths[0]
	}
	if effectiveCWD == "" {
		effectiveCWD = cwd
	}
	if effectiveCWD == "" {
		effectiveCWD, _ = os.Getwd()
	}

	req := hookwire.Request{
		Agent:              hookwire.AgentAgy,
		Event:              mapEvent(eventFlag, p.HookEventName),
		SessionID:          p.ConversationID,
		CWD:                effectiveCWD,
		Prompt:             p.LastUserInput,
		ToolError:          p.Error,
		ContinuationActive: p.ContinuationActive,
		TerminationReason:  p.TerminationReason,
	}
	if p.ToolCall != nil {
		req.ToolCallID = p.ToolCall.ID
		req.ToolName = p.ToolCall.Name
		req.ToolArgs = p.ToolCall.Args
	}
	return req, nil
}

func mapEvent(flagEv, bodyEv string) hookwire.EventKind {
	v := strings.ToLower(strings.TrimSpace(flagEv))
	if v == "" {
		v = strings.ToLower(strings.TrimSpace(bodyEv))
	}
	switch v {
	case "sessionstart", "session_start":
		return hookwire.EventSessionStart
	case "preinvocation", "before_turn":
		return hookwire.EventBeforeTurn
	case "pretooluse", "pre_tool":
		return hookwire.EventPreTool
	case "posttooluse", "post_tool":
		return hookwire.EventPostTool
	case "stop", "postinvocation":
		return hookwire.EventStop
	default:
		return hookwire.EventKind(v)
	}
}

// FormatResponse преобразует канонический вердикт в camelCase JSON для stdout agy (код возврата 0).
func FormatResponse(ev hookwire.EventKind, resp hookwire.Response) (stdout []byte, stderr string, exitCode int) {
	var payload map[string]any

	switch ev {
	case hookwire.EventPreTool:
		decision := "allow"
		switch resp.Decision {
		case hookwire.DecisionDeny, hookwire.DecisionAuditUnavailable:
			decision = "deny"
		case hookwire.DecisionAsk:
			decision = "ask"
		}
		payload = map[string]any{"decision": decision}
		if resp.Reason != "" {
			payload["reason"] = resp.Reason
		}
		if len(resp.OverwriteArgs) > 0 {
			payload["overwrite"] = resp.OverwriteArgs
		}

	case hookwire.EventPostTool:
		payload = map[string]any{}
		if resp.OverwriteResult != nil {
			payload["overwriteResult"] = *resp.OverwriteResult
		}
		if resp.Decision == hookwire.DecisionAuditUnavailable || resp.Status == "audit_unavailable" {
			msg := resp.Reason
			if msg == "" {
				msg = "audit_unavailable: post-action audit failed; action was not undone; subsequent gated actions blocked until reconciliation"
			}
			payload["status"] = "audit_unavailable"
			payload["reason"] = msg
			payload["injectSteps"] = []map[string]any{
				{"errorMessage": map[string]any{"userMessage": msg}},
			}
		}

	case hookwire.EventSessionStart:
		payload = map[string]any{}
		if resp.InjectContext != "" {
			payload["injectSteps"] = []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": resp.InjectContext}},
			}
		}

	case hookwire.EventBeforeTurn:
		payload = map[string]any{}
		if resp.Decision == hookwire.DecisionDeny {
			msg := resp.Reason
			if msg == "" {
				msg = "blocked by sdd-harness policy"
			}
			payload["terminationBehavior"] = "terminate"
			payload["injectSteps"] = []map[string]any{
				{"errorMessage": map[string]any{"userMessage": msg}},
			}
		} else if resp.InjectContext != "" {
			payload["injectSteps"] = []map[string]any{
				{"systemMessage": map[string]any{"systemMessage": resp.InjectContext}},
			}
		}

	case hookwire.EventStop:
		if resp.Decision == hookwire.DecisionContinue {
			payload = map[string]any{
				"decision": "continue",
				"reason":   resp.Reason,
			}
		} else {
			payload = map[string]any{"decision": "stop"}
		}

	default:
		payload = map[string]any{}
	}

	out, _ := json.Marshal(payload)
	return append(out, '\n'), "", 0
}
