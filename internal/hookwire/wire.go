// Package hookwire определяет протокол обмена только на стандартной библиотеке, используемый между
// cmd/harness-hook и cmd/harnessd через локальный Unix domain socket.
package hookwire

// AgentKind определяет, какой CLI-агент вызвал хук.
type AgentKind string

const (
	AgentPiGo  AgentKind = "pigo"
	AgentCodex AgentKind = "codex"
	AgentAgy   AgentKind = "agy"
)

// EventKind -- нормализованное событие жизненного цикла для всех поддерживаемых агентов.
type EventKind string

const (
	EventSessionStart EventKind = "session_start"
	EventBeforeTurn   EventKind = "before_turn"
	EventPreTool      EventKind = "pre_tool"
	EventPostTool     EventKind = "post_tool"
	EventStop         EventKind = "stop"
)

// DecisionKind -- нормализованный вердикт, возвращаемый harnessd.
type DecisionKind string

const (
	DecisionAllow            DecisionKind = "allow"
	DecisionDeny             DecisionKind = "deny"
	DecisionContinue         DecisionKind = "continue"
	DecisionAsk              DecisionKind = "ask"
	DecisionAuditUnavailable DecisionKind = "audit_unavailable"
)

// Request -- нормализованный JSON-конверт, отправляемый от harness-hook в harnessd.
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

// Response -- нормализованный JSON-вердикт, возвращаемый от harnessd в harness-hook.
type Response struct {
	Decision        DecisionKind   `json:"decision"`
	Reason          string         `json:"reason,omitempty"`
	InjectContext   string         `json:"inject_context,omitempty"`
	OverwriteArgs   map[string]any `json:"overwrite_args,omitempty"`
	OverwriteResult *string        `json:"overwrite_result,omitempty"`
	Status          string         `json:"status,omitempty"`
}
