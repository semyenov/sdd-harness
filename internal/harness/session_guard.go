package harness

import "github.com/sdd-harness/sdd-harness/internal/hookwire"

const (
	StatusSessionLeaseRequired = "session_lease_required"
	SessionLeaseRequiredReason = "Запись заблокирована: сессия агента не зарегистрирована. Выполните ctx agent start --task <SDD-XX> или ctx agent lease register."
)

// EvaluateSessionLeaseGuard блокирует мутирующие операции, если для worktree требуется
// зарегистрированный session lease, но текущая сессия не имеет активного lease.
// Read-only инструменты остаются разрешенными.
func EvaluateSessionLeaseGuard(in ToolCheckInput, isWrite bool) (hookwire.Response, bool) {
	if !in.RequireSessionLease || in.HasSessionLease || !isWrite {
		return hookwire.Response{}, false
	}
	return hookwire.Response{
		Decision: hookwire.DecisionDeny,
		Status:   StatusSessionLeaseRequired,
		Reason:   SessionLeaseRequiredReason,
	}, true
}
