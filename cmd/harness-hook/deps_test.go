package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestHarnessHookStdlibOnlyDeps(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{join .Deps "\n"}}`, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list deps failed: %v\n%s", err, string(out))
	}
	for _, dep := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			continue
		}
		if strings.HasPrefix(dep, "github.com/sdd-harness/sdd-harness/") || strings.HasPrefix(dep, "vendor/golang.org/x/") {
			continue
		}
		if strings.Contains(dep, ".") {
			t.Fatalf("cmd/harness-hook must remain stdlib-only; found external dependency %q", dep)
		}
	}
}
