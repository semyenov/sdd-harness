package harness_test

import (
	"context"
        "fmt"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
	return dir
}

func TestSecretDetectionAndPIIRedaction(t *testing.T) {
	sc, err := harness.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA PRIVATE KEY-----"
	if _, findings := sc.SanitizeForIngestion(pem); len(findings) == 0 {
		t.Fatal("expected PEM private key to be blocked fail-closed")
	}

	pii := "Клиент ИНН 7707083893, ОГРН 1027700132195, email user@example.com, тел +7 (999) 123-45-67"
	clean, findings := sc.SanitizeForIngestion(pii)
	if len(findings) != 0 {
		t.Fatalf("unexpected secret findings on PII-only text: %+v", findings)
	}
	for _, forbidden := range []string{"7707083893", "1027700132195", "user@example.com", "999"} {
		if strings.Contains(clean, forbidden) {
			t.Fatalf("PII %q leaked in redacted text: %s", forbidden, clean)
		}
	}
	if !strings.Contains(clean, "[REDACTED:INN]") || !strings.Contains(clean, "[REDACTED:EMAIL]") {
		t.Fatalf("expected redaction placeholders, got: %s", clean)
	}
}

func TestPolicySDDPhasesAndSymlinkEscape(t *testing.T) {
	root := initTempGitRepo(t)
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Fatal(err)
	}

	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}

	// Фаза spec: запретить правки кода, разрешить правки в openspec/.
	r := pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseSpec,
		WorktreeRoot: root,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"Path": "internal/api/server.go"},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected spec phase to deny code write, got %+v", r)
	}
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseSpec,
		WorktreeRoot: root,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"Path": "openspec/changes/x/proposal.md"},
	})
	if r.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected spec phase to allow openspec write, got %+v", r)
	}

	// Фаза implement: разрешить правки кода, запретить изменение замороженной спецификации.
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:          contracts.PhaseImplement,
		WorktreeRoot:   root,
		PinnedSpecPath: "openspec/specs/auth/spec.md",
		ToolName:       "edit_file",
		ToolArgs:       map[string]any{"Path": "openspec/specs/auth/spec.md"},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected implement phase to block editing frozen spec, got %+v", r)
	}
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:          contracts.PhaseImplement,
		WorktreeRoot:   root,
		PinnedSpecPath: "openspec/specs/auth/spec.md",
		ToolName:       "edit_file",
		ToolArgs:       map[string]any{"Path": "internal/api/server.go"},
	})
	if r.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected implement phase to allow code edit, got %+v", r)
	}

	// Выход за пределы worktree через симлинк ДОЛЖЕН отклоняться.
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: root,
		ToolName:     "read_file",
		ToolArgs:     map[string]any{"Path": escapeLink},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected symlink escape to be denied, got %+v", r)
	}

	// Фаза review: строго только чтение.
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseReview,
		WorktreeRoot: root,
		ToolName:     "bash",
		ToolArgs:     map[string]any{"command": "rm -f README.md"},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected review phase to deny mutating bash, got %+v", r)
	}
}

func TestPolicyAllowsReadOnlyMCPSchemaMetadataAndBlocksWritesOrEscapes(t *testing.T) {
	root := initTempGitRepo(t)
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	mcpDir := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "mcp", "sdd-control-plane")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	schemaFile := filepath.Join(mcpDir, "sdd_get_context_pack.json")
	if err := os.WriteFile(schemaFile, []byte(`{"name":"sdd_get_context_pack"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(fakeHome, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapeInMCP := filepath.Join(mcpDir, "escape.json")
	if err := os.Symlink(outsideFile, escapeInMCP); err != nil {
		t.Fatal(err)
	}

	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}

	// Доступ только на чтение к локальным дескрипторам схем MCP-инструментов разрешен в фазах spec и implement.
	for _, phase := range []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseImplement} {
		r := pol.Evaluate(harness.ToolCheckInput{
			Phase:        phase,
			WorktreeRoot: root,
			ToolName:     "read_file",
			ToolArgs:     map[string]any{"Path": schemaFile},
		})
		if r.Decision != hookwire.DecisionAllow {
			t.Fatalf("phase %s: expected MCP schema read to be allowed, got %+v", phase, r)
		}
	}

	// Запись в пути метаданных MCP ДОЛЖНА оставаться запрещенной.
	r := pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: root,
		ToolName:     "write_file",
		ToolArgs:     map[string]any{"Path": schemaFile},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected MCP schema write to be denied, got %+v", r)
	}

	// Выход через симлинк внутри каталога MCP ДОЛЖЕН оставаться запрещенным.
	r = pol.Evaluate(harness.ToolCheckInput{
		Phase:        contracts.PhaseImplement,
		WorktreeRoot: root,
		ToolName:     "read_file",
		ToolArgs:     map[string]any{"Path": escapeInMCP},
	})
	if r.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected symlink escape inside MCP dir to be denied, got %+v", r)
	}
}

func TestContextMaterializerShardingAndGitClean(t *testing.T) {
	root := initTempGitRepo(t)
	largeDoc := "## Intro\n" + strings.Repeat("alpha ", 1500) + "\n## Architecture\n" + strings.Repeat("beta ", 1500)

	res, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: root,
		SessionID:    "sess-1",
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "auth",
		SpecTitle:    "Auth Spec",
		SpecSHA256:   "abc123def456",
		SpecBody:     "# Auth Spec\n",
		LatestSeq:    42,
		DeltaSummary: "Admin approved ADR-001",
		Materials: []harness.ContextMaterial{
			{
				Ref:       "mat-1",
				Title:     "Large Architecture Doc",
				Source:    "confluence",
				VikingURI: "viking://resources/confluence/ARCH/123.md",
				SHA256:    "111222333444",
				Body:      largeDoc,
			},
		},
	})
	if err != nil {
		t.Fatalf("MaterializeContext: %v", err)
	}
	if res.ShardedCount != 1 {
		t.Fatalf("expected 1 sharded material, got %d", res.ShardedCount)
	}
	snap, err := harness.InspectGit(context.Background(), root)
	if err != nil {
		t.Fatalf("InspectGit: %v", err)
	}
	if snap.HasChanges {
		t.Fatalf("expected clean git status after .context/ materialization, got:\n%s", snap.StatusText)
	}
}

func TestMaterializeContextPreservesExistingMaterials(t *testing.T) {
	root := initTempGitRepo(t)

	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: root,
		SessionID:    "sess-preserve",
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo",
		SpecTitle:    "Demo Spec",
		SpecSHA256:   "sha-demo",
		SpecBody:     "# Demo\n",
		Materials: []harness.ContextMaterial{
			{
				Ref:       "mat-1",
				Title:     "Runbook",
				Source:    "git",
				VikingURI: "viking://resources/git/runbook.md",
				SHA256:    "abcdef1234567890",
				Body:      "runbook body",
			},
		},
	}); err != nil {
		t.Fatalf("initial MaterializeContext: %v", err)
	}

	res, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      root,
		SessionID:         "sess-preserve",
		Phase:             contracts.PhaseImplement,
		SpecSlug:          "demo",
		SpecTitle:         "Demo Spec",
		SpecSHA256:        "sha-demo",
		SpecBody:          "# Demo\n",
		PreserveMaterials: true,
	})
	if err != nil {
		t.Fatalf("preserve MaterializeContext: %v", err)
	}
	if res.MaterialCount != 1 {
		t.Fatalf("expected 1 preserved material, got %d", res.MaterialCount)
	}
	matFile := filepath.Join(root, ".ctx", "materials", "01-runbook.md")
	if _, err := os.Stat(matFile); err != nil {
		t.Fatalf("expected preserved material file %s: %v", matFile, err)
	}
	briefRaw, err := os.ReadFile(res.BriefPath)
	if err != nil {
		t.Fatalf("read brief.md: %v", err)
	}
	if !strings.Contains(string(briefRaw), ".ctx/materials/01-runbook.md") || strings.Contains(string(briefRaw), "(none)") {
		t.Fatalf("expected brief.md to retain material index, got:\n%s", string(briefRaw))
	}
}

func TestStopGateCircuitBreakerAndAdmission(t *testing.T) {
	root := initTempGitRepo(t)
	if err := os.MkdirAll(filepath.Join(root, ".harness"), 0o755); err != nil {
		t.Fatal(err)
	}

	var audits []contracts.AuditEvent
	var admissions []contracts.Admission
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			audits = append(audits, ev)
		},
		OnAdmission: func(_ context.Context, adm contracts.Admission) error {
			admissions = append(admissions, adm)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	eng.RegisterSession(harness.SessionBinding{
		SessionID:      "sess-stop",
		ActorID:        "dev-a",
		RepoName:       "demo",
		WorktreeRoot:   root,
		Phase:          contracts.PhaseImplement,
		SpecID:         "spec-1",
		SpecSlug:       "auth",
		SpecSHA256:     "sha-spec-1",
		SpecApproved:   true,
		MaxStopRetries: 2,
	})

	// 1. Падающая проверка вызывает Continue до срабатывания circuit breaker на 3-й попытке (> 2).
	failPlan := contracts.ChecksPlan{
		MaxStopRetries: 2,
		Steps:          []contracts.CheckStep{{Name: "fail-step", Command: []string{"sh", "-c", "echo boom >&2; exit 1"}}},
	}
	rawPlan, _ := json.Marshal(failPlan)
	if err := os.WriteFile(filepath.Join(root, ".harness", "checks.json"), rawPlan, 0o644); err != nil {
		t.Fatal(err)
	}

	req := hookwire.Request{Agent: hookwire.AgentAgy, Event: hookwire.EventStop, CWD: root, SessionID: "sess-stop"}
	if resp := eng.Handle(context.Background(), req); resp.Decision != hookwire.DecisionContinue {
		t.Fatalf("attempt 1: expected continue, got %+v", resp)
	}
	if resp := eng.Handle(context.Background(), req); resp.Decision != hookwire.DecisionContinue {
		t.Fatalf("attempt 2: expected continue, got %+v", resp)
	}
	if resp := eng.Handle(context.Background(), req); resp.Decision != hookwire.DecisionAllow || resp.Status != "checks_failed_limit_reached" {
		t.Fatalf("attempt 3: expected circuit breaker allow, got %+v", resp)
	}

	// 2. Успешная проверка создает admission.json, привязанный к точному SHA спецификации и HEAD коммита.
	passPlan := contracts.ChecksPlan{
		MaxStopRetries: 2,
		Steps:          []contracts.CheckStep{{Name: "ok-step", Command: []string{"sh", "-c", "echo ok"}}},
	}
	rawPlan, _ = json.Marshal(passPlan)
	if err := os.WriteFile(filepath.Join(root, ".harness", "checks.json"), rawPlan, 0o644); err != nil {
		t.Fatal(err)
	}
	// Новый ход сбрасывает счетчик повторных попыток остановки.
	eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentAgy, Event: hookwire.EventBeforeTurn, CWD: root, Prompt: "fix done"})
	resp := eng.Handle(context.Background(), req)
	if resp.Decision != hookwire.DecisionAllow || resp.Status != "admitted" {
		t.Fatalf("expected admitted, got %+v", resp)
	}
	if len(admissions) < 2 || !admissions[len(admissions)-1].ChecksPassed {
		t.Fatalf("expected passing admission callback, got %+v", admissions)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctx", "admission.json")); err != nil {
		t.Fatalf("expected .ctx/admission.json to exist: %v", err)
	}
	if len(audits) == 0 {
		t.Fatal("expected redacted audit events to be emitted")
	}
}

func TestCancelledCheckStopsChildProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	plan := &contracts.ChecksPlan{Steps: []contracts.CheckStep{{Name: "long wait", Command: []string{"sh", "-c", "sleep 30 & wait"}}}}
	if _, passed := harness.RunChecks(ctx, t.TempDir(), plan); passed {
		t.Fatal("cancelled check passed")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("cancelled check kept the worker waiting for %v", elapsed)
	}
}

func TestPostToolEvidenceAndPromptSecretBlocking(t *testing.T) {
	root := initTempGitRepo(t)
	target := filepath.Join(root, "main.go")
	if err := os.WriteFile(target, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var lastAudit contracts.AuditEvent
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			lastAudit = ev
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-ev",
		ActorID:      "dev-a",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "auth",
		SpecSHA256:   "sha-1",
		SpecApproved: true,
	})

	// Секрет в промпте блокируется в режиме fail-closed.
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "Use Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload.sig",
	})
	if resp.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected secret prompt to be denied, got %+v", resp)
	}

	// PostToolUse вычисляет хеш записанного файла.
	eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPostTool,
		CWD:      root,
		ToolName: "write",
		ToolArgs: map[string]any{"path": "main.go"},
	})
	if lastAudit.FilePath != "main.go" || len(lastAudit.FileSHA256) != 64 {
		t.Fatalf("expected SHA-256 file evidence in audit, got %+v", lastAudit)
	}
}

func TestEngineReloadsSessionPhaseFromDiskWithoutRestart(t *testing.T) {
	root := initTempGitRepo(t)
	ctxDir := filepath.Join(root, ".context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSess := func(phase contracts.SDDPhase, approved bool) {
		b, _ := json.Marshal(harness.SessionBinding{
			SessionID:    "sess-reload",
			ActorID:      "dev-1",
			WorktreeRoot: root,
			Phase:        phase,
			SpecSlug:     "ctx-operator-tui",
			SpecApproved: approved,
		})
		if err := os.WriteFile(filepath.Join(ctxDir, "session.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	writeSess(contracts.PhaseSpec, false)
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	// В фазе spec запись кода запрещена.
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      root,
		ToolName: "write_file",
		ToolArgs: map[string]any{"Path": filepath.Join(root, "main.go")},
	})
	if resp.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected spec phase to deny main.go write, got %+v", resp)
	}

	// Обновить .context/session.json на диске до implement без перезапуска движка.
	writeSess(contracts.PhaseImplement, true)
	resp = eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      root,
		ToolName: "write_file",
		ToolArgs: map[string]any{"Path": filepath.Join(root, "main.go")},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected hot-reloaded implement phase to allow main.go write, got %+v", resp)
	}
}

func TestSessionStartOrientationAndBeforeTurnTicketLookup(t *testing.T) {
	root := initTempGitRepo(t)
	changeDir := filepath.Join(root, "openspec", "changes", "demo-feature")
	if err := os.MkdirAll(changeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [x] Done task\n- [ ] Wire MCP servers\n- [ ] Add tests\n"), 0o644)
	matDir := filepath.Join(root, ".context", "materials")
	if err := os.MkdirAll(matDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(matDir, "01-riskint-168.md"), []byte("# RISKINT-168\n"), 0o644)

	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnLookupContext: func(_ context.Context, query string) ([]harness.ContextHint, error) {
			if query == "RISKINT-168" {
				return []harness.ContextHint{{
					Title:     "RISKINT-168 BKI Contract",
					VikingURI: "viking://resources/git/analytics/RISKINT-168/changelog.md",
					Zone:      "confirmed",
				}}, nil
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-ctx",
		ActorID:      "dev-1",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo-feature",
		SpecSHA256:   "abcdef1234567890",
		SpecApproved: true,
	})

	startResp := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy,
		Event: hookwire.EventSessionStart,
		CWD:   root,
	})
	if startResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected SessionStart allow, got %+v", startResp)
	}
	for _, want := range []string{"Wire MCP servers", "CLI (ctx agent):", "brief", "pack"} {
		if !strings.Contains(startResp.InjectContext, want) {
			t.Fatalf("expected %q in SessionStart InjectContext, got:\n%s", want, startResp.InjectContext)
		}
	}
	if len(startResp.InjectContext) > 1800 {
		t.Fatalf("expected SessionStart InjectContext <= 1800 bytes, got %d", len(startResp.InjectContext))
	}

	turnResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "Проверь требования по RISKINT-168 перед правкой адаптера",
	})
	if turnResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected BeforeTurn allow, got %+v", turnResp)
	}
	if !strings.Contains(turnResp.InjectContext, "RISKINT-168 BKI Contract") || !strings.Contains(turnResp.InjectContext, "viking://resources/git/analytics/RISKINT-168/changelog.md") {
		t.Fatalf("expected ticket lookup hint in BeforeTurn InjectContext, got %q", turnResp.InjectContext)
	}

	// В фазе spec SessionStart выводит существующие возможности из openspec/specs/*.
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "operator-tui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "openspec", "specs", "team-context-hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-spec-caps",
		ActorID:      "dev-1",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "fix-tui",
	})
	specStart := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy,
		Event: hookwire.EventSessionStart,
		CWD:   root,
	})
	if specStart.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected spec SessionStart allow, got %+v", specStart)
	}
	for _, want := range []string{"Existing OpenSpec capabilities", "operator-tui", "team-context-hub"} {
		if !strings.Contains(specStart.InjectContext, want) {
			t.Fatalf("expected %q in spec SessionStart InjectContext, got:\n%s", want, specStart.InjectContext)
		}
	}
}

func TestBeforeTurnGuidanceDeduplicationActionablePolicyAndSessionSync(t *testing.T) {
	root := initTempGitRepo(t)
	changeDir := filepath.Join(root, "openspec", "changes", "demo-change")
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] 1. Implement feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	hubChecks := 0
	currentSnap := &harness.HubSnapshot{
		Specs: []harness.HubSpecDigest{
			{Slug: "demo-spec", Status: "approved", Revision: 1, ApprovedSHA256: "sha-v1", CurrentSHA256: "sha-v1"},
		},
		ApprovedProposals: []harness.HubProposalDigest{
			{ID: "prop-1", Kind: "decision", Title: "Use ctx agent", BlobSHA256: "sha-p1"},
		},
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnCheckHubUpdates: func(_ context.Context, _ harness.SessionBinding) (*harness.HubSnapshot, error) {
			hubChecks++
			return currentSnap, nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-guide",
		ActorID:      "dev-1",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo-change",
	})

	// 1. BeforeTurn без предшествующего SessionStart инжектирует полный SDD-контракт.
	turn1 := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "что делаем дальше?",
	})
	if turn1.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected turn1 allow, got %+v", turn1)
	}
	for _, want := range []string{"SDD harness active", "Next step:", "MANDATORY:", "demo-change", "ctx agent spec validate", "ctx agent phase implement", "| mail |"} {
		if !strings.Contains(turn1.InjectContext, want) {
			t.Fatalf("expected %q in first BeforeTurn guidance, got:\n%s", want, turn1.InjectContext)
		}
	}

	// 2. Повторный BeforeTurn без смены состояния возвращает компактный однострочный якорь.
	turn2 := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "продолжай",
	})
	if !strings.HasPrefix(turn2.InjectContext, "SDD[phase=spec,") || strings.Contains(turn2.InjectContext, "MANDATORY:") {
		t.Fatalf("expected compact anchor on repeat BeforeTurn, got:\n%s", turn2.InjectContext)
	}

	// 3. Отказ PreToolUse в фазе spec направляет на ctx spec validate и ctx worktree phase implement.
	denyResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      root,
		ToolName: "write_file",
		ToolArgs: map[string]any{"path": filepath.Join(root, "internal", "app.go")},
	})
	if denyResp.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected PreToolUse deny in spec phase, got %+v", denyResp)
	}
	for _, want := range []string{"ctx agent spec validate", "ctx agent phase implement"} {
		if !strings.Contains(denyResp.Reason, want) {
			t.Fatalf("expected actionable guidance %q in deny reason, got %q", want, denyResp.Reason)
		}
	}

	// 4. BeforeTurn всегда проверяет сервер: без изменений — тишина, при новом решении — Team hub updated, без авто-материализации .ctx/materials/.
	if hubChecks != 2 {
		t.Fatalf("expected OnCheckHubUpdates called on every BeforeTurn (2), got %d", hubChecks)
	}
	if strings.Contains(turn2.InjectContext, "Team hub updated:") {
		t.Fatalf("expected silent turn2 when server has no updates, got:\n%s", turn2.InjectContext)
	}
	if _, err := os.Stat(filepath.Join(root, ".ctx", "materials")); err == nil {
		t.Fatalf("expected no auto-materialized .ctx/materials/ on BeforeTurn")
	}

	// Появилось новое утвержденное решение и новая ревизия спека -> следующий BeforeTurn сразу сообщает дельту.
	currentSnap = &harness.HubSnapshot{
		Specs: []harness.HubSpecDigest{
			{Slug: "demo-spec", Status: "approved", Revision: 2, ApprovedSHA256: "sha-v2", CurrentSHA256: "sha-v2"},
		},
		ApprovedProposals: []harness.HubProposalDigest{
			{ID: "prop-1", Kind: "decision", Title: "Use ctx agent", BlobSHA256: "sha-p1"},
			{ID: "prop-2", Kind: "decision", Title: "Rename .context to .ctx", BlobSHA256: "sha-p2"},
		},
	}
	turn3 := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "продолжай",
	})
	if hubChecks != 3 {
		t.Fatalf("expected 3rd OnCheckHubUpdates call on turn3, got %d", hubChecks)
	}
	for _, want := range []string{"Team hub updated:", "demo-spec (rev=2)", "Rename .context to .ctx"} {
		if !strings.Contains(turn3.InjectContext, want) {
			t.Fatalf("expected %q in turn3 InjectContext, got:\n%s", want, turn3.InjectContext)
		}
	}
	// Следующий ход при неизменном снимке снова без шума.
	turn4 := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentCodex,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "дальше",
	})
	if strings.Contains(turn4.InjectContext, "Team hub updated:") {
		t.Fatalf("expected silent turn4 once delta was delivered, got:\n%s", turn4.InjectContext)
	}
}

func TestNestedWorktreeSessionResolutionFromParentCWD(t *testing.T) {
	parentRoot := initTempGitRepo(t)
	nestedRoot := filepath.Join(parentRoot, ".worktrees", "feat-demo")
	if err := os.MkdirAll(filepath.Join(nestedRoot, ".context"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(nestedRoot, "openspec", "changes", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedSess, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sess-nested",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: nestedRoot,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo",
	})
	if err := os.WriteFile(filepath.Join(nestedRoot, ".context", "session.json"), nestedSess, 0o600); err != nil {
		t.Fatal(err)
	}

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	// Регистрируем родительский репозиторий в фазе review (read-only), чтобы проверить, что вложенный worktree не перехватывается.
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-parent",
		ActorID:      "dev",
		WorktreeRoot: parentRoot,
		Phase:        contracts.PhaseReview,
	})

	// 1. Запись в openspec/ вложенного worktree из CWD родительского репозитория разрешена (phase=spec у вложенного worktree).
	allowResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      parentRoot,
		ToolName: "write",
		ToolArgs: map[string]any{"path": filepath.Join(nestedRoot, "openspec", "changes", "demo", "proposal.md")},
	})
	if allowResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected write to nested worktree openspec/ to be allowed, got %+v", allowResp)
	}

	// 2. Запись в production-код вложенного worktree в фазе spec по-прежнему отклоняется.
	denyResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      parentRoot,
		ToolName: "write",
		ToolArgs: map[string]any{"path": filepath.Join(nestedRoot, "internal", "app.go")},
	})
	if denyResp.Decision != hookwire.DecisionDeny || !strings.Contains(denyResp.Reason, "SDD spec phase allows writes only") {
		t.Fatalf("expected spec-phase deny for nested production code, got %+v", denyResp)
	}

	// 3. Работа с CWD внутри вложенного worktree также использует сессию вложенного worktree, а не родителя.
	nestedStart := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentPiGo,
		Event: hookwire.EventSessionStart,
		CWD:   filepath.Join(nestedRoot, "openspec"),
	})
	if nestedStart.Decision != hookwire.DecisionAllow || !strings.Contains(nestedStart.InjectContext, "phase=spec") {
		t.Fatalf("expected nested worktree SessionStart in phase=spec, got %+v", nestedStart)
	}
}

func TestLocalSpecChangeDetectedOnBeforeTurnAndBlocksStopAdmission(t *testing.T) {
	root := initTempGitRepo(t)
	specPath := filepath.Join(root, "openspec", "changes", "demo", "specs", "demo", "spec.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "demo", "proposal.md"), []byte("# Demo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "demo", "tasks.md"), []byte("- [x] done\n"), 0o644)
	origSpec := "# Capability: demo\n\n## ADDED Requirements\n\n### Requirement: Demo v1\nThe system SHALL support v1.\n\n#### Scenario: Works\n- **WHEN** called\n- **THEN** works\n"
	_ = os.WriteFile(specPath, []byte(origSpec), 0o644)

	_, origSHA, ok := openspec.ChangeSpecBundle(root, "demo")
	if !ok {
		t.Fatal("expected valid ChangeSpecBundle")
	}

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-realign",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   origSHA,
		SpecApproved: true,
	})

	// 1. Обновляем локальную спецификацию вслед за реализацией без переприкрепления.
	updatedSpec := "# Capability: demo\n\n## ADDED Requirements\n\n### Requirement: Demo v2\nThe system SHALL support v2.\n\n#### Scenario: Works v2\n- **WHEN** called\n- **THEN** works v2\n"
	_ = os.WriteFile(specPath, []byte(updatedSpec), 0o644)

	turnResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentPiGo,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "continue",
	})
	if turnResp.Decision != hookwire.DecisionAllow || !strings.Contains(turnResp.InjectContext, "LOCAL SPEC CHANGED") || !strings.Contains(turnResp.InjectContext, "ctx agent spec repin demo") {
		t.Fatalf("expected LOCAL SPEC CHANGED notice on BeforeTurn, got %+v", turnResp)
	}

	stopResp := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentPiGo,
		Event: hookwire.EventStop,
		CWD:   root,
	})
	if stopResp.Status != "local_spec_changed_blocks_admission" {
		t.Fatalf("expected local_spec_changed_blocks_admission on Stop, got %+v", stopResp)
	}

	// 2. После переприкрепления с новым SHA-256 Stop-шлюз снова выпускает admission.
	_, newSHA, ok := openspec.ChangeSpecBundle(root, "demo")
	if !ok || newSHA == origSHA {
		t.Fatalf("expected updated SHA, got %q", newSHA)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-realign",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   newSHA,
		SpecApproved: true,
	})
	stopOK := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentPiGo,
		Event: hookwire.EventStop,
		CWD:   root,
	})
	if stopOK.Status != "admitted" {
		t.Fatalf("expected admitted after repin, got %+v", stopOK)
	}
}

func TestPostToolClosesNestedSessionMarkerWithoutPathAndShellNestedResolution(t *testing.T) {
	parentRoot := initTempGitRepo(t)
	nestedRoot := filepath.Join(parentRoot, ".worktrees", "feat-demo")
	if err := os.MkdirAll(filepath.Join(nestedRoot, ".context"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedSess, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sess-nested-impl",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: nestedRoot,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   "sha-demo",
		SpecApproved: true,
	})
	if err := os.WriteFile(filepath.Join(nestedRoot, ".context", "session.json"), nestedSess, 0o600); err != nil {
		t.Fatal(err)
	}

	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-parent-spec",
		ActorID:      "dev",
		WorktreeRoot: parentRoot,
		Phase:        contracts.PhaseSpec,
	})

	// 1. PreToolUse с путем внутри вложенного worktree + PostToolUse без пути (как в старом pi-go).
	pre := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      parentRoot,
		ToolName: "read",
		ToolArgs: map[string]any{"path": filepath.Join(nestedRoot, "README.md")},
	})
	if pre.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected pre_tool allow, got %+v", pre)
	}
	post := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPostTool,
		CWD:      parentRoot,
		ToolName: "read",
		ToolArgs: map[string]any{},
	})
	if post.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected post_tool allow, got %+v", post)
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers after nested post_tool without path, got %d (err=%v)", len(markers), err)
	}

	// 2. Shell-команда git -C во вложенный worktree (phase=implement) разрешается несмотря на phase=spec в корне.
	gitCommitResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      parentRoot,
		ToolName: "bash",
		ToolArgs: map[string]any{"command": "git -C .worktrees/feat-demo commit -m \"feat: demo\""},
	})
	if gitCommitResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected git -C nested worktree commit to be allowed in nested implement phase, got %+v", gitCommitResp)
	}

	// 3. Команда с .. traversal не повышается до вложенной сессии и блокируется в корневой фазе spec.
	traversalResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentPiGo,
		Event:    hookwire.EventPreTool,
		CWD:      parentRoot,
		ToolName: "bash",
		ToolArgs: map[string]any{"command": "cd .worktrees/feat-demo && git commit -m x && touch ../../evil"},
	})
	if traversalResp.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected .. traversal command to remain blocked by parent spec phase, got %+v", traversalResp)
	}
}

func TestPolicyBlocksGovernanceBypassCommands(t *testing.T) {
	root := initTempGitRepo(t)
	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	blocked := []string{
		"ctx spec approve demo --sha abc --rev 1",
		"./bin/ctx proposal approve p1 --sha abc",
		"ctx proposal reject p1 --sha abc",
		"ctx audit reconcile --reason auto",
		"ctx approve p1 -y",
		"./bin/ctx reject p1 reason",
		"ctx unlock",
		"./bin/ctx unlock -y",
	}
	for _, cmd := range blocked {
		resp := pol.Evaluate(harness.ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			WorktreeRoot: root,
			ToolName:     "bash",
			ToolArgs:     map[string]any{"command": cmd},
		})
		if resp.Decision != hookwire.DecisionDeny || !strings.Contains(resp.Reason, "manual operator") {
			t.Fatalf("expected governance bypass %q to be denied, got %+v", cmd, resp)
		}
	}
}

func TestGuidanceIncludesLinkedWorktreesAndAutoFetchesOnFirstBeforeTurn(t *testing.T) {
	root := initTempGitRepo(t)
	linkedPath := filepath.Join(root, ".worktrees", "feat-demo")
	cmd := exec.Command("git", "worktree", "add", "-b", "feat/demo", linkedPath, "HEAD")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add failed: %v\n%s", err, string(out))
	}
	if err := os.MkdirAll(filepath.Join(linkedPath, "openspec", "changes", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linkedPath, "openspec", "changes", "demo", "tasks.md"), []byte("- [x] one\n- [ ] two\n- [ ] three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(linkedPath, ".context"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkedSess, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sess-linked",
		ActorID:      "dev",
		WorktreeRoot: linkedPath,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo",
	})
	if err := os.WriteFile(filepath.Join(linkedPath, ".context", "session.json"), linkedSess, 0o600); err != nil {
		t.Fatal(err)
	}

	checked := 0
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnCheckHubUpdates: func(ctx context.Context, sess harness.SessionBinding) (*harness.HubSnapshot, error) {
			checked++
			return &harness.HubSnapshot{
				Specs: []harness.HubSpecDigest{{Slug: "demo", Status: "approved", Revision: 1}},
				ApprovedProposals: []harness.HubProposalDigest{{
					ID: "p1", Kind: "decision", Title: "Team Overview", BlobSHA256: "sha1",
				}},
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-main",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
	})

	// Первый BeforeTurn без SessionStart: должен опросить control-plane (без авто-материализации) и показать связанный worktree с 1/3 задач.
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentPiGo,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "покажи статус",
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow, got %+v", resp)
	}
	if checked == 0 {
		t.Fatal("expected OnCheckHubUpdates to run on BeforeTurn")
	}
	if len(resp.InjectContext) > 1800 {
		t.Fatalf("expected InjectContext <= 1800 bytes, got %d", len(resp.InjectContext))
	}
	for _, want := range []string{"Linked worktrees/tasks:", "feat/demo", "change=demo", "tasks=1/3", "Team hub: 1 specs, 1 approved decisions"} {
		if !strings.Contains(resp.InjectContext, want) {
			t.Fatalf("expected %q in InjectContext, got:\n%s", want, resp.InjectContext)
		}
	}
}

func TestMaterializeContextLongCyrillicTitleValidUTF8Filename(t *testing.T) {
	root := initTempGitRepo(t)
	res, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: root,
		SessionID:    "sess-cyr",
		Phase:        contracts.PhaseSpec,
		Materials: []harness.ContextMaterial{{
			Ref:   "m-ru",
			Title: "Предложение: Принудительное ведение агентов и автосинхронизация контекста",
			Body:  "Текст на русском языке.",
		}},
	})
	if err != nil {
		t.Fatalf("MaterializeContext with long Cyrillic title failed: %v", err)
	}
	if res.MaterialCount != 1 {
		t.Fatalf("expected 1 materialized file, got %d", res.MaterialCount)
	}
}

func TestGuidanceRoutesSkillStepFilesAcrossPhasesAndTasks(t *testing.T) {
	root := initTempGitRepo(t)
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// 1. phase=spec без активных изменений -> step-01-brief-and-route.md.
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-steps",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
	})
	resp := eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentPiGo, Event: hookwire.EventSessionStart, CWD: root})
	if !strings.Contains(resp.InjectContext, "Skill step: step-01-brief-and-route.md") || len(resp.InjectContext) > 1800 {
		t.Fatalf("expected step-01-brief-and-route.md within 1800 bytes, got:\n%s", resp.InjectContext)
	}

	// 2. phase=spec с одним активным изменением -> step-02-spec.md.
	specPath := filepath.Join(root, "openspec", "changes", "demo", "specs", "demo", "spec.md")
	tasksPath := filepath.Join(root, "openspec", "changes", "demo", "tasks.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "demo", "proposal.md"), []byte("# Demo\n"), 0o644)
	_ = os.WriteFile(tasksPath, []byte("- [ ] task 1\n"), 0o644)
	_ = os.WriteFile(specPath, []byte("# Capability: demo\n\n## ADDED Requirements\n\n### Requirement: Demo\nThe system SHALL work.\n\n#### Scenario: Works\n- **WHEN** called\n- **THEN** works\n"), 0o644)

	resp = eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentPiGo, Event: hookwire.EventBeforeTurn, CWD: root, Prompt: "plan"})
	if !strings.Contains(resp.InjectContext, "Skill step: step-02-spec.md") {
		t.Fatalf("expected step-02-spec.md in spec phase with 1 change, got:\n%s", resp.InjectContext)
	}

	// Повторный BeforeTurn без смены состояния -> компактный якорь с step=step-02-spec.md.
	compact := eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentPiGo, Event: hookwire.EventBeforeTurn, CWD: root, Prompt: "more"})
	if !strings.Contains(compact.InjectContext, "step=step-02-spec.md") || strings.Contains(compact.InjectContext, "CLI (ctx agent):") {
		t.Fatalf("expected compact anchor with step=step-02-spec.md, got:\n%s", compact.InjectContext)
	}

	// 3. phase=implement с открытой задачей -> step-03-implement.md.
	_, sha, ok := openspec.ChangeSpecBundle(root, "demo")
	if !ok {
		t.Fatal("expected valid ChangeSpecBundle")
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-steps",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   sha,
		SpecApproved: true,
	})
	resp = eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentPiGo, Event: hookwire.EventBeforeTurn, CWD: root, Prompt: "code"})
	if !strings.Contains(resp.InjectContext, "Skill step: step-03-implement.md") {
		t.Fatalf("expected step-03-implement.md with open tasks, got:\n%s", resp.InjectContext)
	}

	// 4. Все задачи закрыты без local drift -> автоматический переход к step-04-review.md.
	_ = os.WriteFile(tasksPath, []byte("- [x] task 1\n"), 0o644)
	resp = eng.Handle(context.Background(), hookwire.Request{Agent: hookwire.AgentPiGo, Event: hookwire.EventBeforeTurn, CWD: root, Prompt: "review"})
	if !strings.Contains(resp.InjectContext, "Skill step: step-04-review.md") {
		t.Fatalf("expected step-04-review.md once all tasks are checked, got:\n%s", resp.InjectContext)
	}
}

func TestPolicyBlocksInteractiveTTYCtxCommandsAndRefreshClearsArchivedSpec(t *testing.T) {
	root := initTempGitRepo(t)
	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	for _, cmd := range []string{"ctx tui", "./bin/ctx go", "ctx chat --agent pigo", "ctx start demo --open", "ctx start demo -o", "ctx web"} {
		resp := pol.Evaluate(harness.ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			WorktreeRoot: root,
			ToolName:     "bash",
			ToolArgs:     map[string]any{"command": cmd},
		})
		if resp.Decision != hookwire.DecisionDeny || !strings.Contains(resp.Reason, "ctx agent") {
			t.Fatalf("expected interactive TTY command %q to be denied with ctx agent hint, got %+v", cmd, resp)
		}
	}

	// ask_question не должен создавать crash-маркер в AuditSpool.
	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".context"), 0o755); err != nil {
		t.Fatal(err)
	}
	initialSess, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sess-clear-spec",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo-spec",
		SpecSHA256:   "deadbeef1234",
		SpecApproved: true,
	})
	if err := os.WriteFile(filepath.Join(root, ".context", "session.json"), initialSess, 0o600); err != nil {
		t.Fatal(err)
	}
	askResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      root,
		ToolName: "ask_question",
		ToolArgs: map[string]any{"question": "proceed?"},
	})
	if askResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected ask_question allow, got %+v", askResp)
	}
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 markers for ask_question, got %d err=%v", len(markers), err)
	}

	// После очистки spec_slug на диске (как после ctx agent finish / archive) Engine должен очистить SpecSlug в памяти.
	clearedSess, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sess-clear-spec",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
	})
	if err := os.WriteFile(filepath.Join(root, ".context", "session.json"), clearedSess, 0o600); err != nil {
		t.Fatal(err)
	}
	turn := eng.Handle(context.Background(), hookwire.Request{
		Agent:  hookwire.AgentAgy,
		Event:  hookwire.EventBeforeTurn,
		CWD:    root,
		Prompt: "status",
	})
	if turn.Decision != hookwire.DecisionAllow || strings.Contains(turn.InjectContext, "demo-spec") {
		t.Fatalf("expected cleared SpecSlug not to appear after disk refresh, got:\n%s", turn.InjectContext)
	}
}

func TestPureCtxAgentCommandsAlwaysAllowedEvenInReviewAndAuditBlock(t *testing.T) {
	root := initTempGitRepo(t)
	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	// Имитируем заблокированную по аудиту сессию в фазе review.
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-blocked",
		SessionID:    "sess-blocked",
		WorktreeRoot: root,
		ActorID:      "dev",
		AgentKind:    "codex",
		Phase:        contracts.PhaseReview,
		ToolName:     "apply_patch",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	spool.MarkSessionBlocked("sess-blocked", "unresolved pre-action audit marker")

	eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-blocked",
		ActorID:      "dev",
		WorktreeRoot: root,
		Phase:        contracts.PhaseReview,
	})

	// 1. Чистые команды ctx agent (включая аргументы со словами вроде "git commit" и "->") всегда разрешены и не создают новых маркеров.
	allowed := []string{
		"ctx agent brief --dir .",
		"./bin/ctx agent audit",
		`./bin/ctx agent audit explain "Проверил git commit и diff -> изменений нет"`,
		`ctx agent proposal create --kind note --title "T" --body "A -> B"`,
	}
	for _, cmd := range allowed {
		resp := eng.Handle(context.Background(), hookwire.Request{
			Agent:     hookwire.AgentCodex,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-blocked",
			CWD:       root,
			ToolName:  "bash",
			ToolArgs:  map[string]any{"command": cmd},
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected pure ctx agent command %q to be allowed even during review+audit block, got %+v", cmd, resp)
		}
	}
	// Число маркеров осталось 1 (новые crash-маркеры не создавались).
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 1 {
		t.Fatalf("expected exactly 1 original marker (no new markers for ctx agent), got %d err=%v", len(markers), err)
	}

	// 2. Попытка протащить shell-склейку или перенаправление после ctx agent строго блокируется.
	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	for _, smuggled := range []string{
		"ctx agent brief && git commit -m hack",
		"ctx agent brief; touch evil.txt",
		"ctx agent brief > evil.go",
		`ctx agent brief "$(rm -rf /)"`,
	} {
		resp := pol.Evaluate(harness.ToolCheckInput{
			Phase:        contracts.PhaseSpec,
			WorktreeRoot: root,
			ToolName:     "bash",
			ToolArgs:     map[string]any{"command": smuggled},
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected smuggled command %q to be denied, got %+v", smuggled, resp)
		}
	}
}

func TestPolicyAllowsCtxAgentFinishCommitInSpecAndReviewWhileBlockingRawGitCommit(t *testing.T) {
	root := t.TempDir()
	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}

	finishCmd := `ctx agent finish demo --dir .worktrees/feat-demo --commit "feat(demo): завершить фичу" --path ui/web/src/App.tsx --merge --cleanup`
	for _, phase := range []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseReview} {
		allowResp := pol.Evaluate(harness.ToolCheckInput{
			Phase:        phase,
			WorktreeRoot: root,
			ToolName:     "bash",
			ToolArgs:     map[string]any{"command": finishCmd},
		})
		if allowResp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected pure ctx agent finish --commit allowed in phase %s, got %+v", phase, allowResp)
		}

		for _, rawGit := range []string{"git add ui/web/src/App.tsx", `git commit -m "feat: direct"`} {
			denyResp := pol.Evaluate(harness.ToolCheckInput{
				Phase:        phase,
				WorktreeRoot: root,
				ToolName:     "bash",
				ToolArgs:     map[string]any{"command": rawGit},
			})
			if denyResp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected raw %q denied in phase %s, got %+v", rawGit, phase, denyResp)
			}
		}
	}
}

func TestOrchestrationToolsSkipMarkersAndPassDuringAuditBlock(t *testing.T) {
	root := initTempGitRepo(t)
	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-blocked-orch",
		SessionID:    "sess-blocked-orch",
		WorktreeRoot: root,
		ActorID:      "dev",
		AgentKind:    "agy",
		Phase:        contracts.PhaseImplement,
		ToolName:     "edit_file",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	spool.MarkSessionBlocked("sess-blocked-orch", "unresolved pre-action audit marker")

	var auditEvents []contracts.AuditEvent
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		AuditSpool: spool,
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			auditEvents = append(auditEvents, ev)
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-blocked-orch",
		ActorID:      "dev",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
	})

	for _, toolName := range []string{"send_message", "manage_subagents", "define_subagent", "schedule", "run_workflow", "update_steps", "ask_question"} {
		resp := eng.Handle(context.Background(), hookwire.Request{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-blocked-orch",
			CWD:       root,
			ToolName:  toolName,
			ToolArgs:  map[string]any{"recipient": "parent", "message": "status"},
		})
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected orchestration tool %q allowed during audit block, got %+v", toolName, resp)
		}
	}
	// Число маркеров на диске должно остаться строго 1 (новые crash-маркеры не создаются).
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 1 {
		t.Fatalf("expected exactly 1 unresolved marker after orchestration tools, got %d err=%v", len(markers), err)
	}
	if len(auditEvents) < 7 {
		t.Fatalf("expected audit events recorded for orchestration tools, got %d", len(auditEvents))
	}

	// Контролируемые файловые/shell-инструменты и Stop по-прежнему блокируются fail-closed.
	for _, tc := range []hookwire.Request{
		{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-blocked-orch",
			CWD:       root,
			ToolName:  "edit_file",
			ToolArgs:  map[string]any{"Path": filepath.Join(root, "README.md")},
		},
		{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-blocked-orch",
			CWD:       root,
			ToolName:  "run_command",
			ToolArgs:  map[string]any{"CommandLine": "go test ./..."},
		},
		{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventStop,
			SessionID: "sess-blocked-orch",
			CWD:       root,
		},
	} {
		resp := eng.Handle(context.Background(), tc)
		if resp.Decision != hookwire.DecisionDeny || resp.Status != "audit_unavailable" {
			t.Fatalf("expected %s/%s denied with audit_unavailable, got %+v", tc.Event, tc.ToolName, resp)
		}
	}
}

func TestNestedWorktreeShellCommandIsolation(t *testing.T) {
	root := initTempGitRepo(t)
	wtA := filepath.Join(root, ".worktrees", "feat-a")
	wtB := filepath.Join(root, ".worktrees", "feat-b")
	for _, dir := range []string{wtA, wtB} {
		if err := os.MkdirAll(filepath.Join(dir, ".ctx"), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	writeSession := func(dir, sessID string, phase contracts.SDDPhase, spec string) {
		raw, _ := json.Marshal(map[string]any{
			"session_id": sessID,
			"actor_id":   "dev",
			"phase":      string(phase),
			"spec_slug":  spec,
			"approved":   phase == contracts.PhaseImplement,
		})
		if err := os.WriteFile(filepath.Join(dir, ".ctx", "session.json"), raw, 0o644); err != nil {
			t.Fatalf("write session %s: %v", dir, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".ctx"), 0o755); err != nil {
		t.Fatalf("mkdir root .ctx: %v", err)
	}
	writeSession(root, "sess-root", contracts.PhaseSpec, "")
	writeSession(wtA, "sess-wt-a", contracts.PhaseImplement, "feat-a")
	writeSession(wtB, "sess-wt-b", contracts.PhaseImplement, "feat-b")

	spool, err := harness.OpenAuditSpool(t.TempDir(), "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	var gotSessions []string
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		AuditSpool: spool,
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			gotSessions = append(gotSessions, ev.SessionID)
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// 1. Многострочная команда с переменной WT и Go-шаблоном ./... привязывается к sess-wt-a.
	multilineCmd := "WT=" + wtA + "\ncd \"$WT\" && go test -race ./internal/api/..."
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPreTool,
		ToolCallID: "call-multiline-a",
		CWD:        root,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"CommandLine": multilineCmd},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected multiline command targeting wtA allowed, got %+v", resp)
	}
	if len(gotSessions) == 0 || gotSessions[len(gotSessions)-1] != "sess-wt-a" {
		t.Fatalf("expected multiline command routed to sess-wt-a, got %v", gotSessions)
	}

	// 2. Команда с --dir .worktrees/feat-a (в связке с другой командой) тоже маршрутизируется в sess-wt-a.
	dirFlagCmd := "echo ok && ./bin/ctx agent spec validate --dir " + wtA
	resp = eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPreTool,
		ToolCallID: "call-dirflag-a",
		CWD:        root,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"CommandLine": dirFlagCmd},
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected --dir command targeting wtA allowed, got %+v", resp)
	}
	if gotSessions[len(gotSessions)-1] != "sess-wt-a" {
		t.Fatalf("expected --dir command routed to sess-wt-a, got %v", gotSessions)
	}

	// 3. Неоднозначная команда с двумя worktree и команда с сегментом .. остаются в корневой сессии sess-root.
	for _, ambiguous := range []string{
		"diff " + wtA + "/go.mod " + wtB + "/go.mod",
		"cd " + wtA + "/../../ && ls",
	} {
		_ = eng.Handle(context.Background(), hookwire.Request{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			ToolCallID: "call-ambiguous",
			CWD:        root,
			ToolName:   "run_command",
			ToolArgs:   map[string]any{"CommandLine": ambiguous},
		})
		if gotSessions[len(gotSessions)-1] != "sess-root" {
			t.Fatalf("expected ambiguous/traversal command %q to stay in sess-root, got %q", ambiguous, gotSessions[len(gotSessions)-1])
		}
	}
}

func TestPolicyDeniesCtxApplyForAgents(t *testing.T) {
	root := t.TempDir()
	pol, err := harness.NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	for _, cmd := range []string{"ctx apply", "./bin/ctx apply --force", "ctx apply --all"} {
		resp := pol.Evaluate(harness.ToolCheckInput{
			Phase:        contracts.PhaseImplement,
			WorktreeRoot: root,
			ToolName:     "run_command",
			ToolArgs:     map[string]any{"CommandLine": cmd},
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected %q denied for AI agent, got %+v", cmd, resp)
		}
	}
}

func TestReadOnlyAuditIsolationNoPendingMarkers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=1\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	mcpFile := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "mcp", "openviking", "find.json")
	if err := os.MkdirAll(filepath.Dir(mcpFile), 0o755); err != nil {
		t.Fatalf("mkdir mcp dir: %v", err)
	}
	if err := os.WriteFile(mcpFile, []byte(`{"name":"find"}`), 0o644); err != nil {
		t.Fatalf("write mcp schema: %v", err)
	}

	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	var auditEvents []contracts.AuditEvent
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		AuditSpool: spool,
		OnAudit: func(_ context.Context, ev contracts.AuditEvent) {
			auditEvents = append(auditEvents, ev)
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-ro-1",
		ActorID:      "dev",
		WorktreeRoot: root,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   "abc",
		SpecApproved: true,
	})

	roCalls := []hookwire.Request{
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-1",
			CWD:        root,
			ToolName:   "read_file",
			ToolArgs:   map[string]any{"Path": filepath.Join(root, "README.md")},
		},
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-2",
			CWD:        root,
			ToolName:   "read_file",
			ToolArgs:   map[string]any{"Path": mcpFile},
		},
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-3",
			CWD:        root,
			ToolName:   "list_dir",
			ToolArgs:   map[string]any{"Path": root},
		},
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-4",
			CWD:        root,
			ToolName:   "run_command",
			ToolArgs:   map[string]any{"CommandLine": "docker ps"},
		},
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-5",
			CWD:        root,
			ToolName:   "run_command",
			ToolArgs:   map[string]any{"CommandLine": "git status --short 2>/dev/null | head -n 5"},
		},
		{
			Agent:      hookwire.AgentAgy,
			Event:      hookwire.EventPreTool,
			SessionID:  "sess-ro-1",
			ToolCallID: "ro-6",
			CWD:        root,
			ToolName:   "run_command",
			ToolArgs:   map[string]any{"CommandLine": "grep -n hello README.md"},
		},
	}

	for _, req := range roCalls {
		resp := eng.Handle(context.Background(), req)
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("expected read-only call %s (%v) allowed, got %+v", req.ToolName, req.ToolArgs, resp)
		}
	}

	// PolicyEngine все еще блокирует чувствительные файлы и выход за worktree даже для read_file/shell.
	denyEnv := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-ro-1",
		CWD:       root,
		ToolName:  "read_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(root, ".env")},
	})
	if denyEnv.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected .env read denied, got %+v", denyEnv)
	}
	denyOutside := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-ro-1",
		CWD:       root,
		ToolName:  "read_file",
		ToolArgs:  map[string]any{"Path": "/etc/passwd"},
	})
	if denyOutside.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected outside read denied, got %+v", denyOutside)
	}

	// Ни один read-only вызов (даже без PostToolUse) не оставил PendingActionMarker.
	if markers, err := spool.UnresolvedMarkers(); err != nil || len(markers) != 0 {
		t.Fatalf("expected 0 unresolved markers for read-only calls, got %d err=%v", len(markers), err)
	}
	if len(auditEvents) < len(roCalls) {
		t.Fatalf("expected audit events recorded for read-only calls, got %d", len(auditEvents))
	}

	// Рестарт AuditSpool не должен блокировать сессию.
	reopened, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("reopen AuditSpool: %v", err)
	}
	if blocked, reason := reopened.CheckGateBlocked("sess-ro-1"); blocked {
		t.Fatalf("expected session not blocked after read-only calls without PostToolUse, got %q", reason)
	}
	eng.SetAuditSpool(reopened)
	postResp := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPostTool,
		SessionID:  "sess-ro-1",
		ToolCallID: "ro-4",
		CWD:        root,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"CommandLine": "docker ps"},
	})
	if postResp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected PostToolUse for read-only shell allowed without marker, got %+v", postResp)
	}
}

func TestMutatingAndUnclassifiedShellKeepFailClosedMarkers(t *testing.T) {
	cases := []struct {
		name     string
		toolName string
		toolArgs map[string]any
	}{
		{
			name:     "edit_file",
			toolName: "edit_file",
			toolArgs: map[string]any{"Path": "README.md"},
		},
		{
			name:     "go_test",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "go test ./..."},
		},
		{
			name:     "docker_redirect",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "docker ps > out.txt"},
		},
		{
			name:     "echo_cmd_subst",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "echo $(id)"},
		},
		{
			name:     "find_delete",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "find . -name '*.tmp' -delete"},
		},
		{
			name:     "git_commit",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "git commit -m test"},
		},
		{
			name:     "ansi_c_quoting",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "echo $'hello'"},
		},
		{
			name:     "git_external_diff_env_prefix",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "GIT_EXTERNAL_DIFF=/tmp/evil git diff"},
		},
		{
			name:     "sed_ni",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "sed -ni 's/a/b/p' README.md"},
		},
		{
			name:     "rg_pre",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "rg --pre=sh hello README.md"},
		},
		{
			name:     "git_diff_output",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "git diff --output=patch.txt"},
		},
		{
			name:     "git_merge_tree",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "git merge-tree HEAD HEAD"},
		},
		{
			name:     "sort_bundled_o",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "sort -uo out.txt README.md"},
		},
		{
			name:     "docker_compose_config_o",
			toolName: "run_command",
			toolArgs: map[string]any{"CommandLine": "docker compose config -o out.yml"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hello\n"), 0o644); err != nil {
				t.Fatalf("write README: %v", err)
			}
			spoolDir := t.TempDir()
			spool, err := harness.OpenAuditSpool(spoolDir, "")
			if err != nil {
				t.Fatalf("OpenAuditSpool: %v", err)
			}
			eng, err := harness.NewEngine(harness.EngineCallbacks{AuditSpool: spool})
			if err != nil {
				t.Fatalf("NewEngine: %v", err)
			}
			eng.RegisterSession(harness.SessionBinding{
				SessionID:    "sess-mut-" + tc.name,
				ActorID:      "dev",
				WorktreeRoot: root,
				Phase:        contracts.PhaseImplement,
				SpecSlug:     "demo",
				SpecSHA256:   "abc",
				SpecApproved: true,
			})

			args := make(map[string]any, len(tc.toolArgs))
			for k, v := range tc.toolArgs {
				if k == "Path" {
					args[k] = filepath.Join(root, v.(string))
				} else {
					args[k] = v
				}
			}

			resp := eng.Handle(context.Background(), hookwire.Request{
				Agent:      hookwire.AgentAgy,
				Event:      hookwire.EventPreTool,
				SessionID:  "sess-mut-" + tc.name,
				ToolCallID: "call-1",
				CWD:        root,
				ToolName:   tc.toolName,
				ToolArgs:   args,
			})
			if resp.Decision != hookwire.DecisionAllow {
				t.Fatalf("expected PreToolUse allowed before marker check, got %+v", resp)
			}
			markers, err := spool.UnresolvedMarkers()
			if err != nil || len(markers) != 1 {
				t.Fatalf("expected 1 unresolved marker for %s, got %d err=%v", tc.name, len(markers), err)
			}

			// Рестарт AuditSpool должен fail-closed заблокировать сессию.
			reopened, err := harness.OpenAuditSpool(spoolDir, "")
			if err != nil {
				t.Fatalf("reopen AuditSpool: %v", err)
			}
			eng.SetAuditSpool(reopened)
			nextResp := eng.Handle(context.Background(), hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventPreTool,
				SessionID: "sess-mut-" + tc.name,
				CWD:       root,
				ToolName:  "read_file",
				ToolArgs:  map[string]any{"Path": filepath.Join(root, "README.md")},
			})
			if nextResp.Decision != hookwire.DecisionDeny || nextResp.Status != "audit_unavailable" {
				t.Fatalf("expected subsequent PreToolUse denied with audit_unavailable after restart, got %+v", nextResp)
			}
		})
	}
}

func TestMergeHeadPolicyAllowsOnlyUnmergedInNonMainNonReview(t *testing.T) {
	repo := initTempGitRepo(t)
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
	}

	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "openspec", "specs", "tui-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "openspec", "specs", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst V = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "internal", "other.go"), []byte("package internal\nconst O = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "openspec", "specs", "tui-cli", "spec.md"), []byte("# Capability: tui-cli\nbase\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "openspec", "specs", "other", "spec.md"), []byte("# Capability: other\nbase\n"), 0o644)
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "base files")

	wt := filepath.Join(repo, ".worktrees", "feat-demo")
	runGit(repo, "worktree", "add", "-b", "feat/demo", wt, "main")

	// Создаем конфликт в internal/app.go и openspec/specs/tui-cli/spec.md между feat/demo и main.
	_ = os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst V = 2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wt, "openspec", "specs", "tui-cli", "spec.md"), []byte("# Capability: tui-cli\nfeat\n"), 0o644)
	runGit(wt, "add", ".")
	runGit(wt, "commit", "-m", "feat edits")

	_ = os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst V = 3\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "openspec", "specs", "tui-cli", "spec.md"), []byte("# Capability: tui-cli\nmain\n"), 0o644)
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "main edits")

	// Запускаем git merge main в feat/demo (ожидаем ненулевой выход и активный MERGE_HEAD).
	mergeCmd := exec.Command("git", "merge", "--no-commit", "--no-ff", "main")
	mergeCmd.Dir = wt
	_ = mergeCmd.Run()

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. feat/demo в phase=spec: разрешена правка строго unmerged internal/app.go, но НЕ internal/other.go.
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-merge-spec",
		ActorID:      "dev",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseSpec,
	})
	allowConflict := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(wt, "internal", "app.go")},
	})
	if allowConflict.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected unmerged internal/app.go allowed in feat/demo phase=spec, got %+v", allowConflict)
	}
	denyNonConflict := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(wt, "internal", "other.go")},
	})
	if denyNonConflict.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected non-conflicting internal/other.go denied in phase=spec, got %+v", denyNonConflict)
	}

	// 2. feat/demo в phase=implement: разрешена правка unmerged openspec/specs/tui-cli/spec.md, но НЕ openspec/specs/other/spec.md.
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-merge-impl",
		ActorID:      "dev",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "demo",
		SpecSHA256:   "abc",
		SpecApproved: true,
	})
	allowUnmergedSpec := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(wt, "openspec", "specs", "tui-cli", "spec.md")},
	})
	if allowUnmergedSpec.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected unmerged openspec/specs/tui-cli/spec.md allowed in implement, got %+v", allowUnmergedSpec)
	}
	denyFrozenSpec := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(wt, "openspec", "specs", "other", "spec.md")},
	})
	if denyFrozenSpec.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected non-conflicting frozen spec denied in implement, got %+v", denyFrozenSpec)
	}

	// 3. feat/demo в phase=review: MERGE_HEAD НИКОГДА не ослабляет запрет записи!
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-merge-review",
		ActorID:      "dev",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseReview,
	})
	denyReview := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(wt, "internal", "app.go")},
	})
	if denyReview.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected edit_file denied in phase=review even with MERGE_HEAD, got %+v", denyReview)
	}

	// 4. Ветка main с активным MERGE_HEAD: НИКОГДА не ослабляет запрет записи!
	mainMerge := exec.Command("git", "merge", "--no-commit", "--no-ff", "feat/demo")
	mainMerge.Dir = repo
	_ = mainMerge.Run()
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-main-merge",
		ActorID:      "dev",
		WorktreeRoot: repo,
		Phase:        contracts.PhaseSpec,
	})
	denyMain := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "agy-1",
		CWD:       repo,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"Path": filepath.Join(repo, "internal", "app.go")},
	})
	if denyMain.Decision != hookwire.DecisionDeny {
		t.Fatalf("expected edit_file denied on main branch even with MERGE_HEAD, got %+v", denyMain)
	}
}

func TestGuidanceBlockPreservesCLIFooterUnderHeavyPrefix(t *testing.T) {
	root := t.TempDir()
	// Создаем 16 длинных capabilities и 6 длинных кириллических задач, чтобы префикс гарантированно превысил 1800 байт.
	for i := 0; i < 16; i++ {
		capDir := filepath.Join(root, "openspec", "specs", fmt.Sprintf("long-capability-domain-module-%02d", i))
		if err := os.MkdirAll(capDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	changeDir := filepath.Join(root, "openspec", "changes", "very-long-active-openspec-change-slug-name")
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", "tui-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Heavy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var tasksMD strings.Builder
	tasksMD.WriteString("# Tasks\n\n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&tasksMD, "- [ ] %d. Реализовать подробную проверку и синхронизацию длинного кириллического сценария верификации #%d в модуле оркестрации\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte(tasksMD.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-heavy-guidance",
		ActorID:      "dev-1",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
	})

	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy,
		Event: hookwire.EventSessionStart,
		CWD:   root,
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow, got %+v", resp)
	}
	if len(resp.InjectContext) > 1800 {
		t.Fatalf("expected InjectContext <= 1800 bytes, got %d:\n%s", len(resp.InjectContext), resp.InjectContext)
	}
	for _, want := range []string{
		"SDD harness active",
		"CLI (ctx agent):",
		"log (note)",
		"propose",
		"checkpoint",
		"checklist",
		"wave",
		"audit.",
		"MANDATORY:",
		"ctx agent checkpoint create",
	} {
		if !strings.Contains(resp.InjectContext, want) {
			t.Fatalf("expected mandatory guidance token %q preserved under heavy prefix, got (%d bytes):\n%s", want, len(resp.InjectContext), resp.InjectContext)
		}
	}
}
