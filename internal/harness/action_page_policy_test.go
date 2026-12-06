package harness

import (
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestPolicyAllowsPureCtxAgentPageAcrossAllPhases(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	cmds := []string{
		`ctx agent page create --input-file openspec/changes/demo/page.json`,
		`./bin/ctx agent page create --title "Выбор" --body "Текст" --option a:Вариант`,
		`./bin/ctx agent page get --id 882275ae-7ae8-4b04-bf46-44f85c654596`,
		`ctx agent page list --status open`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseImplement, contracts.PhaseReview}
	for _, phase := range phases {
		for _, cmd := range cmds {
			resp := eng.Evaluate(ToolCheckInput{
				Phase:        phase,
				ToolName:     "Bash",
				ToolArgs:     map[string]any{"command": cmd},
				WorktreeRoot: "/tmp/repo",
			})
			if resp.Decision != hookwire.DecisionAllow {
				t.Fatalf("expected allow for %q in phase %s, got %s (%s)", cmd, phase, resp.Decision, resp.Reason)
			}
		}
	}

	// Инъекции и цепочки команд должны блокироваться в фазе spec/review.
	chained := []string{
		`ctx agent page list && rm -rf /`,
		`ctx agent page create --title "$(cat .env)" --body ok --option a:A`,
		`ctx agent page list | tee /tmp/out`,
	}
	for _, cmd := range chained {
		resp := eng.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseSpec,
			ToolName:     "Bash",
			ToolArgs:     map[string]any{"command": cmd},
			WorktreeRoot: "/tmp/repo",
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected deny for chained command %q, got %s", cmd, resp.Decision)
		}
	}
}
