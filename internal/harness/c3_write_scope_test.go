package harness

import (
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestC3WriteScope_EmptyAllowedPathsCompat(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	resp := eng.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: root,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"path": "internal/harness/example.go"},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow when AllowedWritePaths is empty, got %+v", resp)
	}
}

func TestC3WriteScope_AllowsInsidePrefixes(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	cases := []struct {
		name     string
		tool     string
		relPath  string
		allowed  []string
		phase    contracts.SDDPhase
		freeze   bool
		expected hookwire.DecisionKind
	}{
		{
			name:     "write inside trailing-slash dir prefix",
			tool:     "write_file",
			relPath:  "internal/harness/c3_write_scope.go",
			allowed:  []string{"internal/harness/"},
			phase:    contracts.PhaseImplement,
			expected: hookwire.DecisionAllow,
		},
		{
			name:     "edit exact allowed file",
			tool:     "edit_file",
			relPath:  "internal/harness/policy.go",
			allowed:  []string{"./internal/harness/policy.go"},
			phase:    contracts.PhaseImplement,
			expected: hookwire.DecisionAllow,
		},
		{
			name:     "delete inside allowed prefix",
			tool:     "delete_file",
			relPath:  "openspec/changes/c3-write-scope-guard/tasks.md",
			allowed:  []string{"internal/harness", "openspec/changes/c3-write-scope-guard"},
			phase:    contracts.PhaseImplement,
			freeze:   true,
			expected: hookwire.DecisionAllow,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := eng.Evaluate(ToolCheckInput{
				Phase:             tc.phase,
				WorktreeRoot:      root,
				ToolName:          tc.tool,
				ToolArgs:          map[string]any{"path": tc.relPath},
				AllowedWritePaths: tc.allowed,
				FreezeContracts:   tc.freeze,
			})
			if resp.Decision != tc.expected {
				t.Fatalf("expected %s, got %+v", tc.expected, resp)
			}
		})
	}
}

func TestC3WriteScope_DeniesOutsidePrefixesAndSiblingTrap(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	cases := []struct {
		name    string
		tool    string
		relPath string
		allowed []string
	}{
		{
			name:    "write outside allowed dir",
			tool:    "write_file",
			relPath: "internal/store/db.go",
			allowed: []string{"internal/harness"},
		},
		{
			name:    "delete sibling prefix trap",
			tool:    "delete_file",
			relPath: "internal/harness2/other.go",
			allowed: []string{"internal/harness"},
		},
		{
			name:    "whitespace-only allowed paths fails closed",
			tool:    "edit_file",
			relPath: "internal/harness/policy.go",
			allowed: []string{"   ", ""},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := eng.Evaluate(ToolCheckInput{
				Phase:             contracts.PhaseImplement,
				WorktreeRoot:      root,
				ToolName:          tc.tool,
				ToolArgs:          map[string]any{"path": tc.relPath},
				AllowedWritePaths: tc.allowed,
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected deny, got %+v", resp)
			}
			if resp.Status != StatusC3WriteScopeViolation {
				t.Fatalf("expected status %q, got %q", StatusC3WriteScopeViolation, resp.Status)
			}
			if !strings.Contains(resp.Reason, "запрещена") {
				t.Fatalf("expected Russian reason, got %q", resp.Reason)
			}
		})
	}
}

func TestC3WriteScope_FreezeContractsBlocksOpenSpecSpecs(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	cases := []struct {
		name    string
		phase   contracts.SDDPhase
		tool    string
		relPath string
		allowed []string
	}{
		{
			name:    "blocks write to openspec/specs even when openspec/ is allowed in spec phase",
			phase:   contracts.PhaseSpec,
			tool:    "write_file",
			relPath: "openspec/specs/auth/spec.md",
			allowed: []string{"openspec/"},
		},
		{
			name:    "blocks delete in openspec/specs even when AllowedWritePaths is empty",
			phase:   contracts.PhaseSpec,
			tool:    "delete_file",
			relPath: "openspec/specs/auth/spec.md",
			allowed: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := eng.Evaluate(ToolCheckInput{
				Phase:             tc.phase,
				WorktreeRoot:      root,
				ToolName:          tc.tool,
				ToolArgs:          map[string]any{"path": tc.relPath},
				AllowedWritePaths: tc.allowed,
				FreezeContracts:   true,
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected deny, got %+v", resp)
			}
			if resp.Status != StatusC3WriteScopeViolation {
				t.Fatalf("expected status %q, got %q", StatusC3WriteScopeViolation, resp.Status)
			}
			if !strings.Contains(resp.Reason, "FreezeContracts") {
				t.Fatalf("expected FreezeContracts in reason, got %q", resp.Reason)
			}
		})
	}
}

func TestC3WriteScope_AllowsReadsOutsideAllowedPaths(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	for _, relPath := range []string{"internal/store/db.go", "openspec/specs/auth/spec.md"} {
		resp := eng.Evaluate(ToolCheckInput{
			Phase:             contracts.PhaseImplement,
			WorktreeRoot:      root,
			ToolName:          "read_file",
			ToolArgs:          map[string]any{"path": relPath},
			AllowedWritePaths: []string{"internal/harness/"},
			FreezeContracts:   true,
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected read_file %q to be allowed, got %+v", relPath, resp)
		}
	}
}
