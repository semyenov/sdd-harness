package harness

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

// StatusC3WriteScopeViolation -- код отказа при нарушении C3 write-scope или заморозки контрактов.
const StatusC3WriteScopeViolation = "c3_write_scope_violation"

const frozenContractsPrefix = "openspec/specs"

// checkC3WriteScope проверяет, разрешена ли запись/удаление файла по правилам C3 write-scope
// и режима заморозки контрактов FreezeContracts.
// При пустом allowedPaths и freezeContracts == false сохраняется режим обратной совместимости.
func checkC3WriteScope(relPath string, allowedPaths []string, freezeContracts bool) (hookwire.Response, bool) {
	normPath := normalizeScopePath(relPath)
	if normPath == "" {
		return hookwire.Response{}, false
	}

	if freezeContracts && matchesScopePrefix(normPath, frozenContractsPrefix) {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   StatusC3WriteScopeViolation,
			Reason:   fmt.Sprintf("запись в замороженный контракт %q запрещена: активен режим FreezeContracts (openspec/specs/ только для чтения)", normPath),
		}, true
	}

	if len(allowedPaths) == 0 {
		return hookwire.Response{}, false
	}

	cleanedAllowed := make([]string, 0, len(allowedPaths))
	for _, p := range allowedPaths {
		np := normalizeScopePath(p)
		if np == "" {
			continue
		}
		cleanedAllowed = append(cleanedAllowed, np)
		if matchesScopePrefix(normPath, np) {
			return hookwire.Response{}, false
		}
	}

	if len(cleanedAllowed) == 0 {
		return hookwire.Response{
			Decision: hookwire.DecisionDeny,
			Status:   StatusC3WriteScopeViolation,
			Reason:   fmt.Sprintf("запись в %q запрещена: список разрешённых путей C3 write-scope не содержит валидных префиксов", normPath),
		}, true
	}

	return hookwire.Response{
		Decision: hookwire.DecisionDeny,
		Status:   StatusC3WriteScopeViolation,
		Reason:   fmt.Sprintf("запись в %q запрещена: путь выходит за пределы C3 write-scope (разрешены только: %s)", normPath, strings.Join(cleanedAllowed, ", ")),
	}, true
}

func normalizeScopePath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	slashed := filepath.ToSlash(trimmed)
	cleaned := path.Clean(slashed)
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimPrefix(cleaned, "/")
	cleaned = strings.TrimSuffix(cleaned, "/")
	if cleaned == "" {
		return ""
	}
	return cleaned
}

func matchesScopePrefix(relPath, prefix string) bool {
	if prefix == "." {
		return true
	}
	return relPath == prefix || strings.HasPrefix(relPath, prefix+"/")
}
