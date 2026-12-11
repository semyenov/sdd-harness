package harness

import (
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func newTestPolicyEngine(t *testing.T) *PolicyEngine {
	t.Helper()
	engine, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine() error = %v", err)
	}
	return engine
}

func TestReadOnlyShellPolicyAllowsSearchWithMutatingLiterals(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`grep -n "git commit" internal/harness/policy.go`,
		`rg "mkdir" internal/`,
		`git log --grep="touch" -n 5`,
		`grep " > " internal/harness/policy.go`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview}

	for _, cmd := range cmds {
		if !isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = false, want true", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionAllow {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s (%s), want allow", phase, cmd, resp.Decision, resp.Reason)
			}
		}
	}
}

func TestReadOnlyShellPolicyAllowsSafePipelineAndRedirects(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmd := `grep -rn "mv " internal/ 2>/dev/null | head -n 20`
	if !isReadOnlyShellCommand(cmd) {
		t.Fatalf("isReadOnlyShellCommand(%q) = false, want true", cmd)
	}
	resp := engine.Evaluate(ToolCheckInput{
		Phase:        contracts.PhaseReview,
		WorktreeRoot: root,
		ToolName:     "run_command",
		ToolArgs:     map[string]any{"command": cmd},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("Evaluate(phase=review, cmd=%q) = %s (%s), want allow", cmd, resp.Decision, resp.Reason)
	}
}

func TestReadOnlyShellPolicyBlocksMutatingAndChainedCommands(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`rm tmp.txt`,
		`git commit -m "wip"`,
		`grep "foo" a.go && rm b.go`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview}

	for _, cmd := range cmds {
		if isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = true, want false", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestReadOnlyShellPolicyRejectsSubstitutionsRedirectsAndUnclosedQuotes(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`grep "mv" a.go > out.txt`,
		`grep "$(touch x)" a.go`,
		`grep "mv a.go`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview}

	for _, cmd := range cmds {
		if isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = true, want false", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestReadOnlyShellPolicyPreservesDestructiveAndCredGuards(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`grep "SECRET" .env`,
		`rm -rf ./tmp`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview}

	for _, cmd := range cmds {
		if isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = true, want false", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestReadOnlyShellPolicyFailClosedAllowlist(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	// Commands that do NOT match reMutatingCmd yet MUST be denied fail-closed in PhaseSpec and PhaseReview.
	cmds := []string{
		`python3 -c "open('x','w').write('1')"`,
		`gofmt -w internal/harness/policy.go`,
		`curl -s https://example.com`,
		`echo pwn>out.txt`,
		`unlink internal/harness/policy.go`,
		`truncate -s 0 internal/harness/policy.go`,
		`grep "foo a.go`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview}

	for _, cmd := range cmds {
		if isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = true, want false", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny (fail-closed allowlist)", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestReadOnlyShellPolicyBlocksSecretReads(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`rg SECRET .env`,
		`cut -d= -f2 .env`,
		`awk '{print}' credentials.json`,
		`base64 server.key`,
		`strings tls.key`,
		`cat "cre""dentials.json"`,
		`jq . credentials.json`,
		`head certs/app.key`,
		`<.env cat`,
		`< credentials.json base64`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseImplement, contracts.PhaseReview}

	for _, cmd := range cmds {
		if isReadOnlyShellCommand(cmd) {
			t.Errorf("isReadOnlyShellCommand(%q) = true, want false", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestSensitiveFileShellReadWrapperFlagsDenied(t *testing.T) {
	t.Parallel()
	engine := newTestPolicyEngine(t)
	root := t.TempDir()

	cmds := []string{
		`env -i cat .env`,
		`env -u HOME rg SECRET credentials.json`,
		`env -S "cat .env"`,
		`env --split-string="cat .env"`,
		`env -iS "rg SECRET credentials.json"`,
		`sudo -n base64 server.key`,
		`sudo -R /tmp cat .env`,
		`sudo --chroot /tmp base64 server.key`,
		`command -- cat id_ed25519`,
		`exec -a foo cat .env`,
		`nohup cat credentials.json`,
		`nice -n 10 cat .env`,
		`time -p cat id_rsa`,
		`2>/dev/null cat .env`,
		`0<.env cat`,
		`cat<.e''nv`,
		`sudo -n env -i -u FOO command -- cat .env`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseImplement, contracts.PhaseReview}

	for _, cmd := range cmds {
		if !hasSensitiveFileShellRead(cmd) {
			t.Errorf("hasSensitiveFileShellRead(%q) = false, want true", cmd)
		}
		for _, phase := range phases {
			resp := engine.Evaluate(ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "run_command",
				ToolArgs:     map[string]any{"command": cmd},
			})
			if resp.Decision != hookwire.DecisionDeny {
				t.Errorf("Evaluate(phase=%s, cmd=%q) = %s, want deny", phase, cmd, resp.Decision)
			}
		}
	}
}

func TestSkipShellWrappersBenignCommands(t *testing.T) {
	t.Parallel()
	cmds := []string{
		`env -i cat README.md`,
		`env -S "cat README.md"`,
		`env -u FOO grep -n main cmd/ctx/main.go`,
		`command -- ls`,
		`exec -a demo cat README.md`,
		`nohup cat README.md`,
		`nice -n 5 cat README.md`,
		`time -p cat README.md`,
	}
	for _, cmd := range cmds {
		if hasSensitiveFileShellRead(cmd) {
			t.Errorf("hasSensitiveFileShellRead(%q) = true, want false", cmd)
		}
	}
}
