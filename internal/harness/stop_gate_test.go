package harness

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestRunChecksPreservesExecErrorWhenOutputEmpty(t *testing.T) {
	dir := t.TempDir()
	plan := &contracts.ChecksPlan{
		Steps: []contracts.CheckStep{
			{
				Name:           "missing-bin",
				Command:        []string{"definitely-nonexistent-sdd-binary-xyz"},
				TimeoutSeconds: 5,
			},
		},
	}

	results, allPassed := RunChecks(context.Background(), dir, plan)
	if allPassed {
		t.Fatalf("expected allPassed=false for missing binary")
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	r := results[0]
	if r.Passed || r.ExitCode != 1 {
		t.Fatalf("unexpected check result: %+v", r)
	}
	if strings.TrimSpace(r.Output) == "" {
		t.Fatalf("expected non-empty diagnostic Output when binary lookup fails, got empty string")
	}
}

func TestLaunchHarnessdLocalScriptExportsToolchainPath(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "launch-harnessd-local.sh")
	raw, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("read %s: %v", scriptPath, err)
	}
	content := string(raw)
	for _, want := range []string{"/opt/homebrew/bin", "/usr/local/go/bin", "export PATH"} {
		if !strings.Contains(content, want) {
			t.Fatalf("launch-harnessd-local.sh missing %q", want)
		}
	}
}

func TestStopGateAuditEventOmitsRawCheckOutput(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "README.md"},
		{"commit", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}

	const secretMarker = "SENSITIVE_CHECK_OUTPUT_TOKEN_12345"
	if err := os.MkdirAll(filepath.Join(root, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := contracts.ChecksPlan{
		MaxStopRetries: 1,
		Steps: []contracts.CheckStep{
			{
				Name:    "secret-check",
				Command: []string{"sh", "-c", "echo " + secretMarker + " >&2; exit 1"},
			},
		},
	}
	rawPlan, _ := json.Marshal(plan)
	if err := os.WriteFile(filepath.Join(root, ".ctx", "checks.json"), rawPlan, 0o644); err != nil {
		t.Fatal(err)
	}

	spoolDir := t.TempDir()
	spool, err := OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}

	var mu sync.Mutex
	var audits []contracts.AuditEvent
	eng, err := NewEngine(EngineCallbacks{
		AuditSpool: spool,
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			mu.Lock()
			audits = append(audits, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(SessionBinding{
		SessionID:      "sess-stop-audit",
		ActorID:        "dev-1",
		RepoName:       "demo",
		WorktreeRoot:   root,
		Phase:          contracts.PhaseImplement,
		SpecID:         "spec-1",
		SpecSlug:       "demo",
		SpecSHA256:     "abc123",
		SpecApproved:   true,
		MaxStopRetries: 1,
	})

	req := hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventStop,
		CWD:       root,
		SessionID: "sess-stop-audit",
	}

	// Attempt 1 -> DecisionContinue (agent still gets local output in resp.Reason).
	resp1 := eng.Handle(context.Background(), req)
	if resp1.Decision != hookwire.DecisionContinue {
		t.Fatalf("attempt 1: expected continue, got %+v", resp1)
	}
	if !strings.Contains(resp1.Reason, secretMarker) {
		t.Fatalf("attempt 1: expected local hookwire.Response.Reason to contain diagnostic output, got %q", resp1.Reason)
	}

	// Attempt 2 -> circuit breaker reached (DecisionAllow, checks_failed_limit_reached).
	resp2 := eng.Handle(context.Background(), req)
	if resp2.Decision != hookwire.DecisionAllow || resp2.Status != "checks_failed_limit_reached" {
		t.Fatalf("attempt 2: expected circuit breaker allow, got %+v", resp2)
	}

	mu.Lock()
	gotAudits := append([]contracts.AuditEvent(nil), audits...)
	mu.Unlock()
	if len(gotAudits) != 2 {
		t.Fatalf("expected 2 audit events, got %d", len(gotAudits))
	}
	for i, ev := range gotAudits {
		if strings.Contains(ev.Reason, secretMarker) {
			t.Errorf("audit event %d leaked raw r.Output into AuditEvent.Reason: %q", i, ev.Reason)
		}
		if !strings.Contains(ev.Reason, "secret-check") || !strings.Contains(ev.Reason, "exit 1") {
			t.Errorf("audit event %d missing check name or exit code: %q", i, ev.Reason)
		}
	}

	// Also verify persisted AuditSpool event files on disk do not contain raw output.
	entries, err := os.ReadDir(filepath.Join(spoolDir, "audit_spool", "events"))
	if err != nil {
		t.Fatalf("read audit spool events: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("expected persisted audit spool events")
	}
	for _, ent := range entries {
		raw, err := os.ReadFile(filepath.Join(spoolDir, "audit_spool", "events", ent.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), secretMarker) {
			t.Errorf("persisted audit spool file %s leaked raw r.Output", ent.Name())
		}
	}
}
