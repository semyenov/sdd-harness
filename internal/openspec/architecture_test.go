package openspec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeRemoteURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"git@git.example.local:riskint/ri-adapter-bki-formats.git", "riskint/ri-adapter-bki-formats"},
		{"https://git.example.local/riskint/ri-adapter-bki-formats.git", "riskint/ri-adapter-bki-formats"},
		{"https://git.example.local/RiskInt/RI-Adapter-BKI-Formats/", "riskint/ri-adapter-bki-formats"},
		{"ssh://git@git.example.local:7999/riskint/ri-adapter-bki-formats.git", "riskint/ri-adapter-bki-formats"},
		{"https://token@git.example.local/riskint/ri-adapter-bki-formats.git", "riskint/ri-adapter-bki-formats"},
		{"https://git.example.local/riskint/ri-adapter-bki-formats-deploy.git", "riskint/ri-adapter-bki-formats-deploy"},
	}
	for _, tc := range cases {
		got := NormalizeRemoteURL(tc.raw)
		if got != tc.want {
			t.Fatalf("NormalizeRemoteURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	// 7 clones of ri-adapter-bki-formats must map to the same canonical repo_id,
	// while ri-adapter-bki-formats-deploy must remain distinct.
	cloneURLs := []string{
		"https://git.example.local/riskint/ri-adapter-bki-formats.git",
		"git@git.example.local:riskint/ri-adapter-bki-formats.git",
		"ssh://git@git.example.local:22/riskint/ri-adapter-bki-formats.git",
		"https://git.example.local/RISKINT/ri-adapter-bki-formats",
		"https://user@git.example.local/riskint/ri-adapter-bki-formats.git",
		"https://git.example.local/riskint/ri-adapter-bki-formats/",
		"ssh://git@git.example.local/riskint/ri-adapter-bki-formats",
	}
	seen := map[string]struct{}{}
	for _, u := range cloneURLs {
		id := NormalizeRemoteURL(u)
		if id == "" {
			t.Fatalf("NormalizeRemoteURL(%q) returned empty", u)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 1 {
		t.Fatalf("expected all 7 clones to collapse to 1 canonical repo_id, got %d: %v", len(seen), seen)
	}
	deployID := NormalizeRemoteURL("https://git.example.local/riskint/ri-adapter-bki-formats-deploy.git")
	if _, same := seen[deployID]; same {
		t.Fatalf("deploy repo %q must not collapse into main service repo_id", deployID)
	}
}

func TestCanonicalArchitectureSHA256Deterministic(t *testing.T) {
	m1 := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "riskint/demo",
		DisplayName:   "Demo",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
		C1:            C1Context{System: "RiskInt"},
		Components: []C3Component{
			{ID: "b", Packages: []string{"internal/b"}, AllowedImports: []string{"a"}},
			{ID: "a", Packages: []string{"internal/a"}, StdlibOnly: true},
		},
	}
	m2 := &ArchitectureManifest{
		SchemaVersion: ArchitectureSchemaVersionV1,
		RepoID:        "riskint/demo",
		DisplayName:   "Demo",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
		C1:            C1Context{System: "RiskInt"},
		Components: []C3Component{
			{ID: "a", Packages: []string{"internal/a"}, StdlibOnly: true},
			{ID: "b", Packages: []string{"internal/b"}, AllowedImports: []string{"a"}},
		},
	}
	h1, err := CanonicalArchitectureSHA256(m1)
	if err != nil {
		t.Fatalf("CanonicalArchitectureSHA256(m1): %v", err)
	}
	h2, err := CanonicalArchitectureSHA256(m2)
	if err != nil {
		t.Fatalf("CanonicalArchitectureSHA256(m2): %v", err)
	}
	if h1 != h2 {
		t.Fatalf("canonical hash must be order-independent: %s != %s", h1, h2)
	}
	m2.Components[0].StdlibOnly = false
	h3, err := CanonicalArchitectureSHA256(m2)
	if err != nil {
		t.Fatalf("CanonicalArchitectureSHA256(m2 modified): %v", err)
	}
	if h1 == h3 {
		t.Fatalf("canonical hash must change when manifest semantics change")
	}
}

func TestCheckArchitectureSddHarness(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	rep, err := CheckArchitecture(context.Background(), repoRoot)
	if err != nil {
		t.Fatalf("CheckArchitecture(sdd-harness): %v", err)
	}
	if !rep.ManifestValid {
		t.Fatalf("expected valid manifest, got violations: %+v", rep.Violations)
	}
	if rep.C3Status != C3StatusPassed {
		t.Fatalf("expected C3Status=%q, got %q (violations=%+v)", C3StatusPassed, rep.C3Status, rep.Violations)
	}
	if rep.CheckedPackages == 0 {
		t.Fatalf("expected checked_packages > 0")
	}
	if len(rep.Violations) != 0 {
		t.Fatalf("expected 0 violations, got %+v", rep.Violations)
	}
	if len(rep.ArchitectureSHA256) != 64 {
		t.Fatalf("expected 64-char sha256, got %q", rep.ArchitectureSHA256)
	}
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestCheckArchitectureGoViolations(t *testing.T) {
	t.Run("forbidden_import", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
		writeTestFile(t, dir, "internal/a/a.go", "package a\nimport _ \"example.com/demo/internal/b\"\n")
		writeTestFile(t, dir, "internal/b/b.go", "package b\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
c1:
  system: Demo
components:
  - id: a
    packages: [internal/a]
    allowed_imports: []
  - id: b
    packages: [internal/b]
    allowed_imports: []
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if !rep.ManifestValid || rep.C3Status != C3StatusFailed {
			t.Fatalf("expected failed C3, got %+v", rep)
		}
		if !hasViolationRule(rep.Violations, "forbidden_import") {
			t.Fatalf("expected forbidden_import violation, got %+v", rep.Violations)
		}
	})

	t.Run("stdlib_only_transitive", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "thirdparty/go.mod", "module example.com/thirdparty\n\ngo 1.24\n")
		writeTestFile(t, dir, "thirdparty/tp.go", "package thirdparty\nfunc Heavy() {}\n")
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n\nrequire example.com/thirdparty v0.0.0\n\nreplace example.com/thirdparty => ./thirdparty\n")
		writeTestFile(t, dir, "cmd/hook/main.go", "package main\nimport \"example.com/demo/internal/helper\"\nfunc main() { helper.X() }\n")
		writeTestFile(t, dir, "internal/helper/h.go", "package helper\nimport \"example.com/thirdparty\"\nfunc X() { thirdparty.Heavy() }\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
c1:
  system: Demo
components:
  - id: hook
    packages: [cmd/hook]
    allowed_imports: [helper]
    stdlib_only: true
  - id: helper
    packages: [internal/helper]
    allowed_imports: []
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.C3Status != C3StatusFailed || !hasViolationRule(rep.Violations, "stdlib_only") {
			t.Fatalf("expected stdlib_only violation, got %+v", rep)
		}
	})

	t.Run("uncovered_package", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
		writeTestFile(t, dir, "internal/a/a.go", "package a\n")
		writeTestFile(t, dir, "internal/orphan/o.go", "package orphan\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
c1:
  system: Demo
components:
  - id: a
    packages: [internal/a]
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.C3Status != C3StatusFailed || !hasViolationRule(rep.Violations, "uncovered_package") {
			t.Fatalf("expected uncovered_package violation, got %+v", rep)
		}
	})

	t.Run("overlapping_component", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
		writeTestFile(t, dir, "internal/a/sub/s.go", "package sub\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
c1:
  system: Demo
components:
  - id: a
    packages: [internal/a/...]
  - id: sub
    packages: [internal/a/sub]
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.C3Status != C3StatusFailed || !hasViolationRule(rep.Violations, "overlapping_component") {
			t.Fatalf("expected overlapping_component violation, got %+v", rep.Violations)
		}
	})
}

func TestCheckArchitectureSkippedNonGo(t *testing.T) {
	for _, stack := range []string{"infra", "docs"} {
		t.Run(stack, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: riskint/ri-sample-`+stack+`
default_branch: develop
kind: service
stack: `+stack+`
c1:
  system: RiskInt
containers:
  - id: app
    kind: service
`)
			rep, err := CheckArchitecture(context.Background(), dir)
			if err != nil {
				t.Fatalf("CheckArchitecture(%s): %v", stack, err)
			}
			if !rep.ManifestValid {
				t.Fatalf("expected valid manifest for %s, got violations: %+v", stack, rep.Violations)
			}
			if rep.C3Status != C3StatusSkippedNonGo {
				t.Fatalf("expected %q, got %q", C3StatusSkippedNonGo, rep.C3Status)
			}
			if !strings.HasPrefix(rep.RepoID, "riskint/ri-sample-") {
				t.Fatalf("unexpected repo_id %q", rep.RepoID)
			}
		})
	}
}

func hasViolationRule(vs []ArchitectureViolation, rule string) bool {
	for _, v := range vs {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

func TestCheckArchitectureRootModuleForbiddenImport(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
	writeTestFile(t, dir, "root.go", "package demo\nfunc Root() {}\n")
	writeTestFile(t, dir, "internal/worker/worker.go", "package worker\nimport \"example.com/demo\"\nfunc Run() { demo.Root() }\n")
	writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
c1:
  system: Demo
components:
  - id: root
    packages: ["."]
    allowed_imports: []
  - id: worker
    packages: [internal/worker]
    allowed_imports: []
`)
	rep, err := CheckArchitecture(context.Background(), dir)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if !rep.ManifestValid || rep.C3Status != C3StatusFailed {
		t.Fatalf("expected failed C3 for forbidden root module import, got %+v", rep)
	}
	found := false
	for _, v := range rep.Violations {
		if v.Rule == "forbidden_import" && v.Component == "worker" && v.ForbiddenImport == "." {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected forbidden_import violation for root module package '.', got %+v", rep.Violations)
	}
}

func TestComponentMatchesPkgDotWildcard(t *testing.T) {
	comp := C3Component{
		ID:       "all",
		Packages: []string{"./..."},
	}
	for _, pkg := range []string{".", "cmd/ctx", "internal/openspec"} {
		if !componentMatchesPkg(comp, pkg) {
			t.Fatalf("expected ./... to match %q", pkg)
		}
	}
	if componentMatchesPkg(comp, "") {
		t.Fatalf("expected ./... not to match empty package path")
	}
}
