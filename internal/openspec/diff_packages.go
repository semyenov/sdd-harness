package openspec

import (
	"path"
	"slices"
	"strings"
)

// ResolveChangedGoPackages maps repository-relative changed file paths to a
// sorted, deduplicated list of Go package patterns (for example,
// "./internal/api", "./cmd/ctx").
//
// If go.mod, go.sum, or any file under internal/contracts/ is changed, it
// returns []string{"./..."} to trigger a full verification run.
// Documentation-only changes (docs/, README.md, openspec/) and non-Go files
// are ignored, returning an empty slice when no Go packages are affected.
func ResolveChangedGoPackages(changedFiles []string) []string {
	pkgSet := make(map[string]struct{})

	for _, raw := range changedFiles {
		clean := normalizeChangedPath(raw)
		if clean == "" {
			continue
		}

		if isFullRunTrigger(clean) {
			return []string{"./..."}
		}

		if isIgnoredDocPath(clean) {
			continue
		}

		if !strings.HasSuffix(clean, ".go") {
			continue
		}

		dir := path.Dir(clean)
		if dir == "." {
			pkgSet["."] = struct{}{}
		} else {
			pkgSet["./"+dir] = struct{}{}
		}
	}

	if len(pkgSet) == 0 {
		return []string{}
	}

	pkgs := make([]string, 0, len(pkgSet))
	for pkg := range pkgSet {
		pkgs = append(pkgs, pkg)
	}
	slices.Sort(pkgs)
	return pkgs
}

func normalizeChangedPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\\", "/")
	s = path.Clean(s)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	if s == "" || s == "." {
		return ""
	}
	return s
}

func isFullRunTrigger(cleanPath string) bool {
	if cleanPath == "go.mod" || cleanPath == "go.sum" {
		return true
	}
	return cleanPath == "internal/contracts" || strings.HasPrefix(cleanPath, "internal/contracts/")
}

func isIgnoredDocPath(cleanPath string) bool {
	if cleanPath == "README.md" {
		return true
	}
	if cleanPath == "docs" || strings.HasPrefix(cleanPath, "docs/") {
		return true
	}
	if cleanPath == "openspec" || strings.HasPrefix(cleanPath, "openspec/") {
		return true
	}
	return false
}
