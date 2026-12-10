package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// memoryStoreTestAllowlist lists the legacy internal/store/*_test.go files that are still
// allowed to call NewMemoryStore() until Wave 2/3 completes. Adding new callers is forbidden.
var memoryStoreTestAllowlist = map[string]bool{
	"action_pages_test.go":                true,
	"actors_test.go":                      true,
	"agent_leases_delegation_test.go":     true,
	"agent_leases_test.go":                true,
	"handoffs_test.go":                    true,
	"memory_test.go":                      true,
	"multirepo_entity_scoping_pg_test.go": true,
	"multirepo_test.go":                   true,
	"schema_sync_test.go":                 true,
	"task_mail_addressing_test.go":        true,
	"task_mail_test.go":                   true,
	"tasks_sessions_test.go":              true,
}

const maxMemoryStoreProdFiles = 12

func checkMemoryStoreGuardrail(dir string, allowlist map[string]bool, maxProdFiles int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read dir %s: %w", dir, err)
	}

	var unauthorizedTests []string
	var prodMemoryFiles []string

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, "_test.go") {
			if name == "memory_store_guard_test.go" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return fmt.Errorf("read %s: %w", name, err)
			}
			if strings.Contains(string(data), "NewMemoryStore(") && !allowlist[name] {
				unauthorizedTests = append(unauthorizedTests, name)
			}
			continue
		}
		if strings.HasSuffix(name, ".go") && (name == "memory.go" || name == "memory_reliability.go" || strings.HasSuffix(name, "_memory.go")) {
			prodMemoryFiles = append(prodMemoryFiles, name)
		}
	}

	sort.Strings(unauthorizedTests)
	if len(unauthorizedTests) > 0 {
		return fmt.Errorf("unauthorized NewMemoryStore() usage in internal/store tests (use openIsolatedPostgresStore instead): %s", strings.Join(unauthorizedTests, ", "))
	}
	if len(prodMemoryFiles) > maxProdFiles {
		sort.Strings(prodMemoryFiles)
		return fmt.Errorf("too many MemoryStore production files (%d > %d): %s", len(prodMemoryFiles), maxProdFiles, strings.Join(prodMemoryFiles, ", "))
	}
	return nil
}

func TestMemoryStoreGuardrail(t *testing.T) {
	if err := checkMemoryStoreGuardrail(".", memoryStoreTestAllowlist, maxMemoryStoreProdFiles); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryStoreGuardrailRejectsUnauthorizedUsage(t *testing.T) {
	tmpDir := t.TempDir()
	badTest := filepath.Join(tmpDir, "new_feature_test.go")
	if err := os.WriteFile(badTest, []byte("package store\nfunc TestBad() { _ = NewMemoryStore() }\n"), 0o644); err != nil {
		t.Fatalf("write bad test: %v", err)
	}
	err := checkMemoryStoreGuardrail(tmpDir, memoryStoreTestAllowlist, maxMemoryStoreProdFiles)
	if err == nil {
		t.Fatalf("expected guardrail error for unauthorized NewMemoryStore() usage, got nil")
	}
	if !strings.Contains(err.Error(), "new_feature_test.go") {
		t.Fatalf("expected error to mention new_feature_test.go, got: %v", err)
	}
}
