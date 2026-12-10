package harness

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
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
	slashed = strings.TrimPrefix(slashed, "./")
	slashed = strings.TrimPrefix(slashed, "/")
	if slashed == "..." {
		return "."
	}
	slashed = strings.TrimSuffix(slashed, "/...")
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

// ResolveC3WriteScope загружает openspec/architecture.yaml из worktreeRoot и вычисляет
// список разрешенных путей записи из C3Component.Packages.
// Если openspec/architecture.yaml отсутствует, возвращает nil, nil (режим обратной совместимости).
func ResolveC3WriteScope(worktreeRoot, pinnedSpecPath string, explicitComponents []string) ([]string, error) {
	root := strings.TrimSpace(worktreeRoot)
	if root == "" {
		return nil, nil
	}
	m, err := openspec.LoadArchitecture(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return ResolveC3WriteScopeFromManifest(m, pinnedSpecPath, explicitComponents), nil
}

// ResolveC3WriteScopeFromManifest вычисляет список разрешенных путей записи из C3Component.Packages
// по явному списку ID компонентов и/или совпадению slug из pinnedSpecPath с C3Component.Specs.
func ResolveC3WriteScopeFromManifest(m *openspec.ArchitectureManifest, pinnedSpecPath string, explicitComponents []string) []string {
	if m == nil || len(m.Components) == 0 {
		return nil
	}
	specSlug := extractSpecSlug(pinnedSpecPath)
	explicitSet := make(map[string]bool, len(explicitComponents))
	for _, id := range explicitComponents {
		if trimmed := strings.ToLower(strings.TrimSpace(id)); trimmed != "" {
			explicitSet[trimmed] = true
		}
	}
	if specSlug == "" && len(explicitSet) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var out []string
	for _, c3 := range m.Components {
		matched := explicitSet[strings.ToLower(strings.TrimSpace(c3.ID))]
		if !matched && specSlug != "" {
			for _, sp := range c3.Specs {
				if strings.EqualFold(strings.TrimSpace(sp), specSlug) {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		for _, pkg := range c3.Packages {
			np := normalizeScopePath(pkg)
			if np != "" && !seen[np] {
				seen[np] = true
				out = append(out, np)
			}
		}
	}
	sort.Strings(out)
	return out
}

func extractSpecSlug(pinnedSpecPath string) string {
	s := strings.TrimSpace(pinnedSpecPath)
	if s == "" {
		return ""
	}
	s = filepath.ToSlash(s)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	if !strings.Contains(s, "/") {
		return s
	}
	parts := strings.Split(s, "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "specs" && parts[i+2] == "spec.md" && parts[i+1] != "" {
			return parts[i+1]
		}
	}
	return ""
}
