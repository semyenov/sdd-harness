package harness

import (
	"fmt"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// StatusIFCTaintBlocked -- код отказа capability-ворот IFC для tainted-сессии без endorsement.
const StatusIFCTaintBlocked = "ifc_taint_blocked"

// PolicyDecision -- псевдоним вердикта политики PreToolUse.
type PolicyDecision = hookwire.Response

// IntegrityLevel описывает уровень доверия источника данных в модели IFC.
type IntegrityLevel string

const (
	IntegrityTrusted           IntegrityLevel = "trusted"
	IntegrityUntrustedExternal IntegrityLevel = "untrusted_external"
)

// ConfidentialityLevel описывает уровень конфиденциальности данных в модели IFC.
type ConfidentialityLevel string

const (
	ConfidentialityPublic     ConfidentialityLevel = "public"
	ConfidentialityInternal   ConfidentialityLevel = "internal"
	ConfidentialityRestricted ConfidentialityLevel = "restricted"
)

// TaintTag фиксирует IFC-метку данных, поступивших в контекст сессии из внешнего коннектора.
type TaintTag struct {
	Integrity       IntegrityLevel       `json:"integrity"`
	Confidentiality ConfidentialityLevel `json:"confidentiality"`
	Source          string               `json:"source"`
}

// SessionTaintState хранит текущее IFC taint-состояние агентной сессии.
type SessionTaintState struct {
	Tainted  bool     `json:"tainted"`
	Sources  []string `json:"sources,omitempty"`
	Endorsed bool     `json:"endorsed"`
}

// ApplyTag применяет IFC-метку к состоянию сессии: любой untrusted_external источник
// переводит сессию в состояние Tainted и регистрирует источник без дубликатов.
func (s *SessionTaintState) ApplyTag(tag TaintTag) {
	if s == nil || tag.Integrity != IntegrityUntrustedExternal {
		return
	}
	s.Tainted = true
	src := strings.TrimSpace(tag.Source)
	if src == "" {
		return
	}
	for _, existing := range s.Sources {
		if existing == src {
			return
		}
	}
	s.Sources = append(s.Sources, src)
}

// EvaluateIFCCapabilityGate проверяет capability-ворота IFC в fast-path PreToolUse.
// Если сессия помечена как tainted и не имеет явного подтверждения человека (Endorsed == false),
// все side-effect инструменты (запись файлов, shell-команды, внешние публикации и любые
// не-read-only вызовы в режиме fail-closed) блокируются с DecisionDeny и статусом ifc_taint_blocked.
// Строго read-only инструменты остаются разрешёнными.
func EvaluateIFCCapabilityGate(in ToolCheckInput) (PolicyDecision, bool) {
	if in.Taint == nil || !in.Taint.Tainted || in.Taint.Endorsed {
		return PolicyDecision{}, false
	}

	toolLower := strings.ToLower(strings.TrimSpace(in.ToolName))
	if isReadOnlyTool(toolLower) {
		return PolicyDecision{}, false
	}

	toolLabel := strings.TrimSpace(in.ToolName)
	if toolLabel == "" {
		toolLabel = "<unknown>"
	}

	sources := formatTaintSources(in.Taint.Sources)
	var reason string
	if sources != "" {
		reason = fmt.Sprintf(
			"вызов инструмента %q заблокирован IFC capability-воротами: сессия содержит недоверенные внешние данные (источники: %s); для выполнения side-effect операций требуется явное подтверждение человека (Endorsed: true)",
			toolLabel,
			sources,
		)
	} else {
		reason = fmt.Sprintf(
			"вызов инструмента %q заблокирован IFC capability-воротами: сессия содержит недоверенные внешние данные; для выполнения side-effect операций требуется явное подтверждение человека (Endorsed: true)",
			toolLabel,
		)
	}

	return PolicyDecision{
		Decision: hookwire.DecisionDeny,
		Status:   StatusIFCTaintBlocked,
		Reason:   reason,
	}, true
}

func formatTaintSources(sources []string) string {
	if len(sources) == 0 {
		return ""
	}
	cleaned := make([]string, 0, len(sources))
	for _, src := range sources {
		trimmed := strings.TrimSpace(src)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return strings.Join(cleaned, ", ")
}
