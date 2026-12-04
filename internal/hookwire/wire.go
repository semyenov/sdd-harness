// Package hookwire defines the stdlib-only wire protocol shared between
// cmd/harness-hook and cmd/harnessd over the local Unix domain socket.
package hookwire

// AgentKind identifies which CLI agent invoked the hook.
type AgentKind string

const (
	AgentPiGo  AgentKind = "pigo"
	AgentCodex AgentKind = "codex"
	AgentAgy   AgentKind = "agy"
)

// EventKind is the normalized lifecycle event across all supported agents.
type EventKind string

const (
	EventSessionStart EventKind = "session_start"
	EventBeforeTurn   EventKind = "before_turn"
	EventPreTool      EventKind = "pre_tool"
	EventPostTool     EventKind = "post_tool"
	EventStop         EventKind = "stop"
)

// DecisionKind is the normalized verdict returned by harnessd.
type DecisionKind string

const (
	DecisionAllow            DecisionKind = "allow"
	DecisionDeny             DecisionKind = "deny"
	DecisionContinue         DecisionKind = "continue"
	DecisionAsk              DecisionKind = "ask"
	DecisionAuditUnavailable DecisionKind = "audit_unavailable"
)

// Request is the normalized JSON envelope sent from harness-hook to harnessd.
type Request struct {
	Agent              AgentKind      `json:"agent"`
	Event              EventKind      `json:"event"`
	SessionID          string         `json:"session_id,omitempty"`
	CWD                string         `json:"cwd,omitempty"`
	Prompt             string         `json:"prompt,omitempty"`
	ToolName           string         `json:"tool_name,omitempty"`
	ToolCallID         string         `json:"tool_call_id,omitempty"`
	ToolArgs           map[string]any `json:"tool_args,omitempty"`
	ToolError          string         `json:"tool_error,omitempty"`
	ContinuationActive bool           `json:"continuation_active,omitempty"`
	TerminationReason  string         `json:"termination_reason,omitempty"`
}

// Response is the normalized JSON verdict returned from harnessd to harness-hook.
type Response struct {
	Decision        DecisionKind   `json:"decision"`
	Reason          string         `json:"reason,omitempty"`
	InjectContext   string         `json:"inject_context,omitempty"`
	OverwriteArgs   map[string]any `json:"overwrite_args,omitempty"`
	OverwriteResult *string        `json:"overwrite_result,omitempty"`
	Status          string         `json:"status,omitempty"`
}
