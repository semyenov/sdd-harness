package openspec

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestFitnessNoOrphanModes(t *testing.T) {
	t.Run("warning_mode_reports_warning_not_violation", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
		writeTestFile(t, dir, "internal/a/a.go", "package a\n")
		writeTestFile(t, dir, "internal/orphan/o.go", "package orphan\n")
		writeTestFile(t, dir, "cmd/orphancli/main.go", "package main\nfunc main() {}\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
fitness:
  orphan_mode: warning
components:
  - id: a
    packages: [internal/a]
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.C3Status != C3StatusPassed {
			t.Fatalf("expected C3Status=%q in warning mode, got %q (violations=%+v)", C3StatusPassed, rep.C3Status, rep.Violations)
		}
		if len(rep.Violations) != 0 {
			t.Fatalf("expected 0 violations in warning mode, got %+v", rep.Violations)
		}
		var orphanCount int
		for _, w := range rep.Warnings {
			if w.Rule == "uncovered_package" {
				orphanCount++
			}
		}
		if orphanCount != 2 {
			t.Fatalf("expected 2 uncovered_package warnings (internal/orphan and cmd/orphancli), got %d: %+v", orphanCount, rep.Warnings)
		}
	})

	t.Run("off_mode_skips_orphan_check", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
		writeTestFile(t, dir, "internal/a/a.go", "package a\n")
		writeTestFile(t, dir, "internal/orphan/o.go", "package orphan\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
fitness:
  orphan_mode: off
components:
  - id: a
    packages: [internal/a]
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.C3Status != C3StatusPassed || len(rep.Violations) != 0 {
			t.Fatalf("expected passed with 0 violations, got status=%q violations=%+v", rep.C3Status, rep.Violations)
		}
		if hasWarningRule(rep.Warnings, "uncovered_package") {
			t.Fatalf("expected no uncovered_package warnings in off mode, got %+v", rep.Warnings)
		}
	})
}

func TestFitnessAgentLegibilityASTLineBudget(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.24\n")
	writeTestFile(t, dir, "internal/a/small.go", "package a\n\nfunc Small() int { return 1 }\n")

	var big strings.Builder
	big.WriteString("package a\n\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&big, "func fn%d() int { return %d }\n", i, i)
	}
	writeTestFile(t, dir, "internal/a/big.go", big.String())

	writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: service
stack: go
fitness:
  max_file_lines: 20
components:
  - id: a
    packages: [internal/a]
`)

	rep, err := CheckArchitecture(context.Background(), dir)
	if err != nil {
		t.Fatalf("CheckArchitecture: %v", err)
	}
	if rep.C3Status != C3StatusPassed {
		t.Fatalf("expected C3Status=%q, got %q (violations=%+v)", C3StatusPassed, rep.C3Status, rep.Violations)
	}
	if rep.Legibility == nil {
		t.Fatalf("expected non-nil Legibility report")
	}
	if rep.Legibility.CheckedFiles != 2 {
		t.Fatalf("expected 2 checked files, got %d", rep.Legibility.CheckedFiles)
	}
	if rep.Legibility.ThresholdLines != 20 {
		t.Fatalf("expected threshold 20, got %d", rep.Legibility.ThresholdLines)
	}
	if len(rep.Legibility.OversizedFiles) != 1 || rep.Legibility.OversizedFiles[0].Path != "internal/a/big.go" {
		t.Fatalf("expected internal/a/big.go in oversized files, got %+v", rep.Legibility.OversizedFiles)
	}
	if !hasWarningRule(rep.Warnings, "file_line_budget") {
		t.Fatalf("expected file_line_budget warning, got %+v", rep.Warnings)
	}
}

func TestFitnessAgentsMDDietLint(t *testing.T) {
	t.Run("within_budget", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "AGENTS.md", "# Rules\n\nKeep it short and clear.\n")
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: docs
stack: docs
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.AgentsMD == nil || !rep.AgentsMD.Present || !rep.AgentsMD.WithinBudget {
			t.Fatalf("expected present and within_budget AGENTS.md, got %+v", rep.AgentsMD)
		}
		if hasWarningRule(rep.Warnings, "agents_md_line_budget") || hasWarningRule(rep.Warnings, "agents_md_token_budget") {
			t.Fatalf("unexpected AGENTS.md warnings: %+v", rep.Warnings)
		}
	})

	t.Run("exceeds_lines_and_tokens", func(t *testing.T) {
		dir := t.TempDir()
		var content strings.Builder
		for i := 0; i < 160; i++ {
			content.WriteString("Rule line with enough characters to exceed the token budget easily.\n")
		}
		writeTestFile(t, dir, "AGENTS.md", content.String())
		writeTestFile(t, dir, ArchitectureManifestRelPath, `schema_version: v1
repo_id: example/demo
default_branch: main
kind: docs
stack: docs
`)
		rep, err := CheckArchitecture(context.Background(), dir)
		if err != nil {
			t.Fatalf("CheckArchitecture: %v", err)
		}
		if rep.AgentsMD == nil || !rep.AgentsMD.Present || rep.AgentsMD.WithinBudget {
			t.Fatalf("expected present and out-of-budget AGENTS.md, got %+v", rep.AgentsMD)
		}
		if rep.AgentsMD.Lines != 160 {
			t.Fatalf("expected 160 lines, got %d", rep.AgentsMD.Lines)
		}
		if !hasWarningRule(rep.Warnings, "agents_md_line_budget") {
			t.Fatalf("expected agents_md_line_budget warning, got %+v", rep.Warnings)
		}
		if !hasWarningRule(rep.Warnings, "agents_md_token_budget") {
			t.Fatalf("expected agents_md_token_budget warning, got %+v", rep.Warnings)
		}
	})

	t.Run("invalid_fitness_config", func(t *testing.T) {
		_, err := ParseArchitecture([]byte(`schema_version: v1
repo_id: example/demo
kind: service
stack: go
fitness:
  orphan_mode: strict
`))
		if err == nil || !strings.Contains(err.Error(), "orphan_mode") {
			t.Fatalf("expected orphan_mode validation error, got %v", err)
		}
	})
}

func hasWarningRule(ws []ArchitectureWarning, rule string) bool {
	for _, w := range ws {
		if w.Rule == rule {
			return true
		}
	}
	return false
}
