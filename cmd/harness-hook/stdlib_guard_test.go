package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestHarnessHookUsesStdlibOnly enforces the OpenSpec architecture invariant
// that cmd/harness-hook imports only Go standard library packages and stdlib-only
// internal packages (internal/hookwire, internal/adapters/*).
func TestHarnessHookUsesStdlibOnly(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", "{{join .Deps \"\\n\"}}", ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, string(out))
	}

	const modulePrefix = "github.com/sdd-harness/sdd-harness/"
	for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			continue
		}
		if strings.HasPrefix(dep, modulePrefix) {
			continue
		}
		// Standard library packages do not contain a dot in their first path segment.
		firstSeg := strings.Split(dep, "/")[0]
		if strings.Contains(firstSeg, ".") {
			t.Errorf("forbidden non-stdlib dependency in cmd/harness-hook: %s", dep)
		}
	}
}
