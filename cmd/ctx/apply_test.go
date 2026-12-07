package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestPlanApplyActionsAndApplyGuards(t *testing.T) {
	// 1. PlanApplyActions точно классифицирует файлы.
	pLocal := PlanApplyActions([]string{"internal/harness/policy.go", "docs/README.md"}, false)
	if !pLocal.NeedInstallLocal || pLocal.NeedReloadCP || len(pLocal.ChangedLocal) != 1 {
		t.Fatalf("expected only install-local, got %+v", pLocal)
	}
	pCP := PlanApplyActions([]string{"internal/api/tasks.go"}, false)
	if pCP.NeedInstallLocal || !pCP.NeedReloadCP || len(pCP.ChangedCP) != 1 {
		t.Fatalf("expected only reload-cp, got %+v", pCP)
	}
	pBoth := PlanApplyActions([]string{"internal/api/tasks.go", "internal/harness/policy.go"}, false)
	if !pBoth.NeedInstallLocal || !pBoth.NeedReloadCP {
		t.Fatalf("expected both install-local and reload-cp, got %+v", pBoth)
	}
	pNone := PlanApplyActions([]string{"openspec/specs/tui-cli/spec.md"}, false)
	if pNone.NeedInstallLocal || pNone.NeedReloadCP {
		t.Fatalf("expected neither target for docs/spec only, got %+v", pNone)
	}

	// 2. CLI ctx apply --dry-run и защитные блокировки (маркер аудита и активный working lease).
	repo := t.TempDir()
	runGitFixture(t, repo, "init", "-b", "main")
	runGitFixture(t, repo, "config", "user.name", "Test")
	runGitFixture(t, repo, "config", "user.email", "test@example.com")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "internal", "harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644)
	runGitFixture(t, repo, "add", "README.md")
	runGitFixture(t, repo, "commit", "-m", "init")

	_ = os.WriteFile(filepath.Join(repo, "internal", "api", "tasks.go"), []byte("package api\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "internal", "harness", "policy.go"), []byte("package harness\n"), 0o644)
	runGitFixture(t, repo, "add", "internal/api/tasks.go", "internal/harness/policy.go")
	runGitFixture(t, repo, "commit", "-m", "feat: api and harness changes")

	stateDir := t.TempDir()
	t.Setenv("SDD_HARNESS_STATE_DIR", stateDir)

	// 2a. --dry-run --json выводит обе цели без мутаций и без записи маркера sdd-last-applied-sha.
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"apply", "--dir", repo, "--state-dir", stateDir, "--dry-run", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --dry-run --json failed: %v (stderr=%s)", err, errOut.String())
	}
	var gotPlan ApplyPlan
	if err := json.Unmarshal(out.Bytes(), &gotPlan); err != nil {
		t.Fatalf("parse dry-run json: %v (out=%s)", err, out.String())
	}
	if !gotPlan.NeedInstallLocal || !gotPlan.NeedReloadCP {
		t.Fatalf("expected both targets in dry-run plan, got %+v", gotPlan)
	}
	if _, statErr := os.Stat(filepath.Join(repo, ".git", "sdd-last-applied-sha")); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run must not write sdd-last-applied-sha")
	}

	// 2b. Активный working lease блокирует ctx apply без --force.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/leases" {
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"demo/feat/a","actor_id":"dev-1","agent_kind":"agy","session_id":"s1","phase":"implement","state":"working"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	out.Reset()
	errOut.Reset()
	err := runCLI([]string{"--url", srv.URL, "--token", "tok", "apply", "--dir", repo, "--state-dir", stateDir}, nil, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "активные работающие агенты") {
		t.Fatalf("expected working lease guard error, got %v", err)
	}

	// 2c. Неразрешенный маркер аудита блокирует ctx apply без --force.
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-apply-guard",
		SessionID:    "sess-guard",
		WorktreeRoot: repo,
		ActorID:      "dev-1",
		AgentKind:    "agy",
		Phase:        contracts.PhaseImplement,
		ToolName:     "run_command",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}
	out.Reset()
	errOut.Reset()
	err = runCLI([]string{"apply", "--dir", repo, "--state-dir", stateDir}, nil, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "ctx unlock") {
		t.Fatalf("expected unresolved audit marker guard error mentioning ctx unlock, got %v", err)
	}
}
