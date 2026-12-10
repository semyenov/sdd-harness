package harness

import (
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestSessionGuardDeniesWriteWithoutLease(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()
	resp := eng.Evaluate(ToolCheckInput{
		Phase:               contracts.PhaseImplement,
		WorktreeRoot:        root,
		ToolName:            "write_file",
		ToolArgs:            map[string]any{"path": filepath.Join(root, "main.go")},
		RequireSessionLease: true,
		HasSessionLease:     false,
	})
	if resp.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected deny, got %q", resp.Decision)
	}
	if resp.Status != StatusSessionLeaseRequired {
		t.Fatalf("expected status %q, got %q", StatusSessionLeaseRequired, resp.Status)
	}
	if resp.Reason != SessionLeaseRequiredReason {
		t.Fatalf("unexpected reason: %q", resp.Reason)
	}
}

func TestSessionGuardAllowsReadWithoutLease(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()
	resp := eng.Evaluate(ToolCheckInput{
		Phase:               contracts.PhaseImplement,
		WorktreeRoot:        root,
		ToolName:            "read_file",
		ToolArgs:            map[string]any{"path": filepath.Join(root, "main.go")},
		RequireSessionLease: true,
		HasSessionLease:     false,
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow for read_file without lease, got %q (reason=%q)", resp.Decision, resp.Reason)
	}
}

func TestSessionGuardAllowsWriteWithLease(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()
	resp := eng.Evaluate(ToolCheckInput{
		Phase:               contracts.PhaseImplement,
		WorktreeRoot:        root,
		ToolName:            "write_file",
		ToolArgs:            map[string]any{"path": filepath.Join(root, "main.go")},
		RequireSessionLease: true,
		HasSessionLease:     true,
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow for write_file with lease, got %q (reason=%q)", resp.Decision, resp.Reason)
	}
}

func TestSessionGuardDisabledByDefault(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	root := t.TempDir()
	resp := eng.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: root,
		ToolName:     "edit_file",
		ToolArgs:     map[string]any{"path": filepath.Join(root, "main.go")},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow when RequireSessionLease is false, got %q (reason=%q)", resp.Decision, resp.Reason)
	}
}
