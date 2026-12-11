package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func setupSDDWorktree(t *testing.T, withConfig bool) string {
	t.Helper()
	root := t.TempDir()
	if withConfig {
		cfgDir := filepath.Join(root, "openspec")
		if err := os.MkdirAll(cfgDir, 0o755); err != nil {
			t.Fatalf("mkdir openspec: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
			t.Fatalf("write openspec/config.yaml: %v", err)
		}
	}
	return root
}

func TestPolicyFailClosedProductionWrites(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}

	sddRoot := setupSDDWorktree(t, true)
	nonSDDRoot := setupSDDWorktree(t, false)
	validSHA := strings.Repeat("a", 64)

	tests := []struct {
		name         string
		in           ToolCheckInput
		wantDecision hookwire.DecisionKind
		wantStatus   string
		wantSubstr   []string
	}{
		{
			name: "deny write to cmd without session when openspec config exists",
			in: ToolCheckInput{
				WorktreeRoot: sddRoot,
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "cmd", "ctx", "main.go")},
			},
			wantDecision: hookwire.DecisionDeny,
			wantStatus:   StatusSDDGateRequired,
			wantSubstr:   []string{"ctx agent start", "CHECKPOINT 1"},
		},
		{
			name: "deny write to internal in implement phase without SpecSHA256",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				WorktreeRoot: sddRoot,
				ToolName:     "edit_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "internal", "harness", "policy.go")},
			},
			wantDecision: hookwire.DecisionDeny,
			wantStatus:   StatusSDDGateRequired,
			wantSubstr:   []string{"ctx agent start", "CHECKPOINT 1"},
		},
		{
			name: "allow write to internal with phase implement and valid SpecSHA256",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				SpecSHA256:   validSHA,
				WorktreeRoot: sddRoot,
				ToolName:     "edit_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "internal", "harness", "policy.go")},
			},
			wantDecision: hookwire.DecisionAllow,
		},
		{
			name: "allow write to cmd in oneshot mode",
			in: ToolCheckInput{
				Mode:         "oneshot",
				WorktreeRoot: sddRoot,
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "cmd", "ctx", "main.go")},
			},
			wantDecision: hookwire.DecisionAllow,
		},
		{
			name: "allow write to openspec without session",
			in: ToolCheckInput{
				WorktreeRoot: sddRoot,
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "openspec", "changes", "demo", "proposal.md")},
			},
			wantDecision: hookwire.DecisionAllow,
		},
		{
			name: "allow write to test file under internal without session",
			in: ToolCheckInput{
				WorktreeRoot: sddRoot,
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": filepath.Join(sddRoot, "internal", "harness", "foo_test.go")},
			},
			wantDecision: hookwire.DecisionAllow,
		},
		{
			name: "allow write to cmd when openspec config absent and EnforceSDDGate false",
			in: ToolCheckInput{
				WorktreeRoot: nonSDDRoot,
				ToolName:     "write_file",
				ToolArgs:     map[string]any{"path": filepath.Join(nonSDDRoot, "cmd", "ctx", "main.go")},
			},
			wantDecision: hookwire.DecisionAllow,
		},
		{
			name: "deny write to cmd when EnforceSDDGate explicitly enabled without config",
			in: ToolCheckInput{
				WorktreeRoot:   nonSDDRoot,
				EnforceSDDGate: true,
				ToolName:       "write_file",
				ToolArgs:       map[string]any{"path": filepath.Join(nonSDDRoot, "cmd", "ctx", "main.go")},
			},
			wantDecision: hookwire.DecisionDeny,
			wantStatus:   StatusSDDGateRequired,
			wantSubstr:   []string{"ctx agent start", "CHECKPOINT 1"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := eng.Evaluate(tc.in)
			if resp.Decision != tc.wantDecision {
				t.Fatalf("Decision = %q, want %q (status=%q, reason=%q)", resp.Decision, tc.wantDecision, resp.Status, resp.Reason)
			}
			if tc.wantStatus != "" && resp.Status != tc.wantStatus {
				t.Fatalf("Status = %q, want %q", resp.Status, tc.wantStatus)
			}
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(resp.Reason, sub) {
					t.Errorf("Reason %q does not contain %q", resp.Reason, sub)
				}
			}
		})
	}
}

func TestPolicyBlocksSensitiveCredentialsAndKeyFiles(t *testing.T) {
	t.Parallel()
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()

	for _, rel := range []string{"credentials.json", "certs/tls.key", ".env", ".env.prod"} {
		resp := eng.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseReview,
			WorktreeRoot: root,
			ToolName:     "read_file",
			ToolArgs:     map[string]any{"path": filepath.Join(root, rel)},
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Errorf("read_file(%q) = %s, want deny", rel, resp.Decision)
		}
	}

	allowResp := eng.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseReview,
		WorktreeRoot: root,
		ToolName:     "read_file",
		ToolArgs:     map[string]any{"path": filepath.Join(root, ".env.example")},
	})
	if allowResp.Decision != hookwire.DecisionAllow {
		t.Errorf("read_file(.env.example) = %s (%s), want allow", allowResp.Decision, allowResp.Reason)
	}
}

func TestWriteToolZeroExtractablePathsFailClosed(t *testing.T) {
	t.Parallel()
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	sddRoot := setupSDDWorktree(t, true)
	plainRoot := setupSDDWorktree(t, false)

	cases := []struct {
		name string
		in   ToolCheckInput
	}{
		{
			name: "spec_phase_empty_apply_patch",
			in: ToolCheckInput{
				Phase:        contracts.PhaseSpec,
				WorktreeRoot: plainRoot,
				ToolName:     "apply_patch",
				ToolArgs:     map[string]any{"input": "not a valid patch"},
			},
		},
		{
			name: "review_phase_empty_edit_file",
			in: ToolCheckInput{
				Phase:        contracts.PhaseReview,
				WorktreeRoot: plainRoot,
				ToolName:     "edit_file",
				ToolArgs:     map[string]any{},
			},
		},
		{
			name: "implement_phase_sdd_gate_active_empty_apply_patch",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				WorktreeRoot: sddRoot,
				ToolName:     "apply_patch",
				ToolArgs:     map[string]any{"input": ""},
			},
		},
		{
			name: "implement_phase_c3_scope_active_empty_edit",
			in: ToolCheckInput{
				Phase:             contracts.PhaseImplement,
				SpecSHA256:        "deadbeef",
				WorktreeRoot:      plainRoot,
				AllowedWritePaths: []string{"internal/harness"},
				ToolName:          "edit_file",
				ToolArgs:          map[string]any{},
			},
		},
		{
			name: "implement_phase_oversight_guard_active_empty_apply_patch",
			in: ToolCheckInput{
				Phase:        contracts.PhaseImplement,
				SpecSHA256:   "deadbeef",
				WorktreeRoot: plainRoot,
				ToolName:     "apply_patch",
				ToolArgs:     map[string]any{"patch": "garbage payload without headers"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := eng.Evaluate(tc.in)
			if resp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected fail-closed DecisionDeny for zero-path write, got %+v", resp)
			}
		})
	}
}
