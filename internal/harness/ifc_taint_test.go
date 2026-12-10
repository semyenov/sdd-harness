package harness

import (
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestEvaluateIFCCapabilityGate_UntaintedAndNil(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		taint *SessionTaintState
	}{
		{name: "nil taint", taint: nil},
		{name: "not tainted", taint: &SessionTaintState{Tainted: false, Sources: []string{"owa"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dec, blocked := EvaluateIFCCapabilityGate(ToolCheckInput{
				ToolName: "write_file",
				ToolArgs: map[string]any{"path": "internal/harness/example.go"},
				Taint:    tc.taint,
			})
			if blocked {
				t.Fatalf("expected not blocked, got blocked=%v decision=%+v", blocked, dec)
			}
		})
	}
}

func TestEvaluateIFCCapabilityGate_BlocksSideEffectsWhenTaintedUnendorsed(t *testing.T) {
	t.Parallel()

	taint := &SessionTaintState{
		Tainted:  true,
		Sources:  []string{"owa", "confluence"},
		Endorsed: false,
	}

	sideEffectTools := []struct {
		name string
		tool string
		args map[string]any
	}{
		{name: "write_file", tool: "write_file", args: map[string]any{"path": "internal/harness/example.go"}},
		{name: "edit_file", tool: "edit_file", args: map[string]any{"path": "internal/harness/example.go"}},
		{name: "delete_file", tool: "delete_file", args: map[string]any{"path": "internal/harness/example.go"}},
		{name: "run_command", tool: "run_command", args: map[string]any{"command": "echo hi"}},
		{name: "bash", tool: "bash", args: map[string]any{"command": "ls -la"}},
		{name: "external_publish_pr_comment", tool: "post_pr_comment", args: map[string]any{"body": "lgtm"}},
		{name: "external_publish_achat", tool: "send_achat_message", args: map[string]any{"text": "hi"}},
		{name: "unknown_tool_fail_closed", tool: "custom_unknown_tool", args: map[string]any{}},
	}

	for _, tc := range sideEffectTools {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dec, blocked := EvaluateIFCCapabilityGate(ToolCheckInput{
				ToolName: tc.tool,
				ToolArgs: tc.args,
				Taint:    taint,
			})
			if !blocked {
				t.Fatalf("expected tool %q to be blocked", tc.tool)
			}
			if dec.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected DecisionDeny, got %q", dec.Decision)
			}
			if dec.Status != StatusIFCTaintBlocked {
				t.Fatalf("expected status %q, got %q", StatusIFCTaintBlocked, dec.Status)
			}
			if !strings.Contains(dec.Reason, "подтверждение человека") {
				t.Fatalf("expected Russian reason mentioning human confirmation, got %q", dec.Reason)
			}
			if !strings.Contains(dec.Reason, "owa, confluence") {
				t.Fatalf("expected taint sources in reason, got %q", dec.Reason)
			}
		})
	}
}

func TestEvaluateIFCCapabilityGate_AllowsReadOnlyWhenTainted(t *testing.T) {
	t.Parallel()

	taint := &SessionTaintState{
		Tainted:  true,
		Sources:  []string{"achat"},
		Endorsed: false,
	}

	readOnlyTools := []string{"read_file", "grep_search", "list_dir", "view_file", "sdd_get_spec"}
	for _, tool := range readOnlyTools {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			dec, blocked := EvaluateIFCCapabilityGate(ToolCheckInput{
				ToolName: tool,
				Taint:    taint,
			})
			if blocked {
				t.Fatalf("expected read-only tool %q to be allowed, got %+v", tool, dec)
			}
		})
	}
}

func TestEvaluateIFCCapabilityGate_AllowsAfterEndorsement(t *testing.T) {
	t.Parallel()

	taint := &SessionTaintState{
		Tainted:  true,
		Sources:  []string{"pr_comment"},
		Endorsed: true,
	}

	dec, blocked := EvaluateIFCCapabilityGate(ToolCheckInput{
		ToolName: "write_file",
		ToolArgs: map[string]any{"path": "internal/harness/example.go"},
		Taint:    taint,
	})
	if blocked {
		t.Fatalf("expected endorsed session to be allowed, got %+v", dec)
	}
}

func TestSessionTaintState_ApplyTag(t *testing.T) {
	t.Parallel()

	var st SessionTaintState
	st.ApplyTag(TaintTag{
		Integrity:       IntegrityTrusted,
		Confidentiality: ConfidentialityInternal,
		Source:          "local_repo",
	})
	if st.Tainted || len(st.Sources) != 0 {
		t.Fatalf("trusted tag must not taint session: %+v", st)
	}

	st.ApplyTag(TaintTag{
		Integrity:       IntegrityUntrustedExternal,
		Confidentiality: ConfidentialityRestricted,
		Source:          "owa",
	})
	st.ApplyTag(TaintTag{
		Integrity:       IntegrityUntrustedExternal,
		Confidentiality: ConfidentialityInternal,
		Source:          "owa",
	})
	st.ApplyTag(TaintTag{
		Integrity:       IntegrityUntrustedExternal,
		Confidentiality: ConfidentialityPublic,
		Source:          "pr_comment",
	})

	if !st.Tainted {
		t.Fatalf("expected session to be tainted")
	}
	if len(st.Sources) != 2 || st.Sources[0] != "owa" || st.Sources[1] != "pr_comment" {
		t.Fatalf("unexpected deduplicated sources: %#v", st.Sources)
	}
}

func TestPolicyEngineEvaluate_IFCCapabilityGateIntegration(t *testing.T) {
	t.Parallel()

	engine, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	worktree := t.TempDir()

	// 1. Tainted без endorsement: запись блокируется.
	resp := engine.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: worktree,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"path": "internal/harness/example.go"},
		Taint: &SessionTaintState{
			Tainted:  true,
			Sources:  []string{"owa"},
			Endorsed: false,
		},
	})
	if resp.Decision != hookwire.DecisionDeny || resp.Status != StatusIFCTaintBlocked {
		t.Fatalf("expected deny/%s, got %+v", StatusIFCTaintBlocked, resp)
	}

	// 2. Tainted без endorsement: чтение разрешено.
	resp = engine.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: worktree,
		ToolName:     "read_file",
		ToolArgs:     map[string]any{"path": "internal/harness/policy.go"},
		Taint: &SessionTaintState{
			Tainted:  true,
			Sources:  []string{"owa"},
			Endorsed: false,
		},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow for read_file in tainted session, got %+v", resp)
	}

	// 3. Tainted с endorsement: запись разрешена.
	resp = engine.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: worktree,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"path": "internal/harness/example.go"},
		Taint: &SessionTaintState{
			Tainted:  true,
			Sources:  []string{"owa"},
			Endorsed: true,
		},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow after endorsement, got %+v", resp)
	}
}

func BenchmarkEvaluateIFCCapabilityGate(b *testing.B) {
	in := ToolCheckInput{
		ToolName: "write_file",
		ToolArgs: map[string]any{"path": "internal/harness/example.go"},
		Taint: &SessionTaintState{
			Tainted:  true,
			Sources:  []string{"owa", "confluence", "pr_comment"},
			Endorsed: false,
		},
	}

	start := time.Now()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, blocked := EvaluateIFCCapabilityGate(in)
		if !blocked {
			b.Fatal("expected blocked")
		}
	}
	b.StopTimer()
	if b.N > 0 {
		perOp := time.Since(start) / time.Duration(b.N)
		if perOp >= time.Millisecond {
			b.Fatalf("expected fast-path <1ms per op, got %v", perOp)
		}
	}
}
