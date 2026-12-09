package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestHandleStopUnmanagedWorkspaceAllowsWithoutOpenSpec(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Case 1: plain directory outside git and without openspec/ or .ctx/session.json.
	unmanaged := t.TempDir()
	resp := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentCodex,
		CWD:       unmanaged,
		SessionID: "sess-home-plain",
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected DecisionAllow in plain unmanaged dir, got %+v", resp)
	}

	// Case 2: $HOME with stray .ctx/session.json (phase=spec, spec_slug="") and no openspec/.
	homeWithStraySession := t.TempDir()
	writeSessionJSON(t, homeWithStraySession, harness.SessionBinding{
		SessionID:    "sess-home-stray",
		ActorID:      "dev-1",
		WorktreeRoot: homeWithStraySession,
		Phase:        contracts.PhaseSpec,
	})
	resp2 := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentCodex,
		CWD:       homeWithStraySession,
		SessionID: "sess-home-stray",
	})
	if resp2.Decision != hookwire.DecisionAllow || resp2.Status != "unmanaged_workspace" {
		t.Fatalf("expected DecisionAllow/unmanaged_workspace in $HOME with stray session.json, got %+v", resp2)
	}
}

func TestHandleStopManagedWorkspaceStillEnforcesOpenSpecConfig(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Case 1: has .ctx/session.json with pinned SpecSlug, missing openspec/config.yaml -> must block.
	managedWithSlug := t.TempDir()
	writeSessionJSON(t, managedWithSlug, harness.SessionBinding{
		SessionID:    "sess-managed-1",
		ActorID:      "dev-1",
		WorktreeRoot: managedWithSlug,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "some-change",
	})
	resp := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentCodex,
		CWD:       managedWithSlug,
		SessionID: "sess-managed-1",
	})
	if resp.Decision != hookwire.DecisionContinue || !strings.Contains(resp.Reason, "missing openspec/config.yaml") {
		t.Fatalf("expected DecisionContinue with missing openspec/config.yaml, got %+v", resp)
	}

	// Case 2: has .ctx/session.json AND openspec/changes dir, missing openspec/config.yaml -> must block.
	managedWithChanges := t.TempDir()
	writeSessionJSON(t, managedWithChanges, harness.SessionBinding{
		SessionID:    "sess-managed-2",
		ActorID:      "dev-1",
		WorktreeRoot: managedWithChanges,
		Phase:        contracts.PhaseSpec,
	})
	if err := os.MkdirAll(filepath.Join(managedWithChanges, "openspec", "changes"), 0o755); err != nil {
		t.Fatalf("mkdir openspec/changes: %v", err)
	}
	resp2 := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentAgy,
		CWD:       managedWithChanges,
		SessionID: "sess-managed-2",
	})
	if resp2.Decision != hookwire.DecisionContinue || !strings.Contains(resp2.Reason, "missing openspec/config.yaml") {
		t.Fatalf("expected DecisionContinue with missing openspec/config.yaml, got %+v", resp2)
	}

	// Case 3: valid openspec/config.yaml -> DecisionAllow (spec_valid).
	validRepo := t.TempDir()
	writeSessionJSON(t, validRepo, harness.SessionBinding{
		SessionID:    "sess-valid",
		ActorID:      "dev-1",
		WorktreeRoot: validRepo,
		Phase:        contracts.PhaseSpec,
	})
	if err := os.MkdirAll(filepath.Join(validRepo, "openspec"), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if err := os.WriteFile(filepath.Join(validRepo, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
	resp3 := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentCodex,
		CWD:       validRepo,
		SessionID: "sess-valid",
	})
	if resp3.Decision != hookwire.DecisionAllow || resp3.Status != "spec_valid" {
		t.Fatalf("expected DecisionAllow/spec_valid in valid OpenSpec dir, got %+v", resp3)
	}
}
