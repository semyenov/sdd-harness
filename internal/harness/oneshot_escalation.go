package harness

import (
	"slices"
	"strings"
)

const (
	// DefaultOneShotMaxComponents -- максимальное число уникальных верхнеуровневых пакетов
	// (cmd/<x>, internal/<x>) для режима One-Shot по умолчанию.
	DefaultOneShotMaxComponents = 2

	// ReasonOneShotCriticalPath -- причина эскалации при затрагивании критического пути.
	ReasonOneShotCriticalPath = "oneshot_critical_path"

	// ReasonOneShotScopeExceeded -- причина эскалации при превышении числа верхнеуровневых пакетов.
	ReasonOneShotScopeExceeded = "oneshot_scope_exceeded"
)

var criticalOneShotPrefixes = []string{
	"internal/store",
	"internal/store/migrations",
	"internal/security",
	"internal/harness",
}

// OneShotEscalationResult описывает результат детерминированной проверки эскалации One-Shot -> OpenSpec.
type OneShotEscalationResult struct {
	Escalate      bool
	Reason        string
	CriticalPaths []string
	Components    []string
	MaxComponents int
}

// CheckOneShotEscalation проверяет, требуется ли эскалация задачи из режима One-Shot в OpenSpec.
// Эскалация срабатывает, если затронут критический путь (internal/store/, internal/security/,
// internal/harness/, internal/store/migrations/) или число уникальных верхнеуровневых пакетов
// (cmd/<x>, internal/<x>) превышает maxComponents (по умолчанию 2 при maxComponents <= 0).
func CheckOneShotEscalation(touchedPaths []string, maxComponents int) OneShotEscalationResult {
	effectiveMax := maxComponents
	if effectiveMax <= 0 {
		effectiveMax = DefaultOneShotMaxComponents
	}

	criticalSet := make(map[string]struct{})
	componentSet := make(map[string]struct{})

	for _, rawPath := range touchedPaths {
		normPath := normalizeScopePath(strings.ReplaceAll(rawPath, `\`, "/"))
		if normPath == "" {
			continue
		}

		if isCriticalOneShotPath(normPath) {
			criticalSet[normPath] = struct{}{}
		}

		if comp, ok := extractTopLevelComponent(normPath); ok {
			componentSet[comp] = struct{}{}
		}
	}

	result := OneShotEscalationResult{
		MaxComponents: effectiveMax,
	}

	if len(criticalSet) > 0 {
		result.CriticalPaths = sortedKeys(criticalSet)
	}
	if len(componentSet) > 0 {
		result.Components = sortedKeys(componentSet)
	}

	if len(result.CriticalPaths) > 0 {
		result.Escalate = true
		result.Reason = ReasonOneShotCriticalPath
		return result
	}

	if len(result.Components) > effectiveMax {
		result.Escalate = true
		result.Reason = ReasonOneShotScopeExceeded
		return result
	}

	return result
}

func isCriticalOneShotPath(normPath string) bool {
	for _, prefix := range criticalOneShotPrefixes {
		if matchesScopePrefix(normPath, prefix) {
			return true
		}
	}
	return false
}

func extractTopLevelComponent(normPath string) (string, bool) {
	parts := strings.Split(normPath, "/")
	if len(parts) < 2 {
		return "", false
	}
	if parts[0] != "cmd" && parts[0] != "internal" {
		return "", false
	}
	if parts[1] == "" {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}

func sortedKeys(m map[string]struct{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
