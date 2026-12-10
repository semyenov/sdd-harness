package openspec

import (
	"os"
	"path/filepath"
	"testing"
)

func writeDriftTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestCheckC4DriftCleanRepo(t *testing.T) {
	dir := t.TempDir()
	writeDriftTestFile(t, filepath.Join(dir, "cmd", "ctx", "main.go"), "package main\nfunc main() {}\n")
	writeDriftTestFile(t, filepath.Join(dir, "cmd", "ctx-serve", "main.go"), "package main\nfunc main() {}\n")
	writeDriftTestFile(t, filepath.Join(dir, "openspec", "specs", "action-pages", "spec.md"), "# Spec\n")

	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/repo",
		Kind:          "platform",
		Stack:         "go",
		C1:            C1Context{System: "CTX"},
		Containers: []C2Container{
			{
				ID:      "ctx",
				Kind:    "cli",
				Stack:   "go",
				Exposes: []ContractExpose{{Slug: "action-pages", Kind: "contract"}},
			},
		},
		Components: []C3Component{
			{ID: "cmd-ctx-serve", Packages: []string{"cmd/ctx-serve"}},
		},
	}

	rep, err := CheckC4Drift(dir, m)
	if err != nil {
		t.Fatalf("CheckC4Drift() error = %v", err)
	}
	if rep.Status != C4DriftStatusPassed {
		t.Fatalf("expected status %q, got %q (findings=%+v)", C4DriftStatusPassed, rep.Status, rep.Findings)
	}
	if rep.CheckedEntrypoints != 2 {
		t.Errorf("expected CheckedEntrypoints=2, got %d", rep.CheckedEntrypoints)
	}
	if rep.CheckedExposes != 1 {
		t.Errorf("expected CheckedExposes=1, got %d", rep.CheckedExposes)
	}
}

func TestCheckC4DriftUndeclaredEntrypoint(t *testing.T) {
	dir := t.TempDir()
	writeDriftTestFile(t, filepath.Join(dir, "cmd", "new-tool", "main.go"), "// comment\npackage main\nfunc main() {}\n")

	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/repo",
		Kind:          "service",
		Stack:         "go",
		C1:            C1Context{System: "App"},
	}

	rep, err := CheckC4Drift(dir, m)
	if err != nil {
		t.Fatalf("CheckC4Drift() error = %v", err)
	}
	if rep.Status != C4DriftStatusDetected {
		t.Fatalf("expected status %q, got %q", C4DriftStatusDetected, rep.Status)
	}
	if len(rep.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(rep.Findings), rep.Findings)
	}
	f := rep.Findings[0]
	if f.Rule != "undeclared_entrypoint" || f.Severity != DriftSeverityError || f.Subject != "cmd/new-tool" {
		t.Errorf("unexpected finding: %+v", f)
	}
}

func TestCheckC4DriftMissingExposedSpec(t *testing.T) {
	dir := t.TempDir()
	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/repo",
		Kind:          "service",
		Stack:         "go",
		C1:            C1Context{System: "App"},
		Containers: []C2Container{
			{
				ID:      "billing",
				Kind:    "service",
				Exposes: []ContractExpose{{Slug: "billing-api", Kind: "api"}},
			},
		},
	}

	rep, err := CheckC4Drift(dir, m)
	if err != nil {
		t.Fatalf("CheckC4Drift() error = %v", err)
	}
	if rep.Status != C4DriftStatusDetected {
		t.Fatalf("expected status %q, got %q", C4DriftStatusDetected, rep.Status)
	}
	if len(rep.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(rep.Findings), rep.Findings)
	}
	f := rep.Findings[0]
	if f.Rule != "missing_exposed_spec" || f.Severity != DriftSeverityError || f.Subject != "billing-api" {
		t.Errorf("unexpected finding: %+v", f)
	}
}

func TestCheckC4DriftMissingC1SystemWarning(t *testing.T) {
	dir := t.TempDir()
	m := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "org/repo",
		Kind:          "service",
		Stack:         "go",
		Containers: []C2Container{
			{ID: "svc", Kind: "service"},
		},
	}

	rep, err := CheckC4Drift(dir, m)
	if err != nil {
		t.Fatalf("CheckC4Drift() error = %v", err)
	}
	if rep.Status != C4DriftStatusWarning {
		t.Fatalf("expected status %q, got %q", C4DriftStatusWarning, rep.Status)
	}
	if len(rep.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(rep.Findings), rep.Findings)
	}
	f := rep.Findings[0]
	if f.Rule != "missing_c1_system" || f.Severity != DriftSeverityWarning {
		t.Errorf("unexpected finding: %+v", f)
	}
}
