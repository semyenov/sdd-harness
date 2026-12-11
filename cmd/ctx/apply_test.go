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

func TestPlanApplyActionsReleaseHardeningAndJSONOutput(t *testing.T) {
	// 1. Verify updated prefixes for control-plane and local targets.
	cpCases := []string{
		"cmd/ctx-serve/main.go",
		"internal/mcp/server.go",
		"internal/security/scanner.go",
		"internal/service/proposals.go",
		"internal/web/render.go",
		"internal/openspec/openspec.go",
	}
	for _, path := range cpCases {
		plan := PlanApplyActions([]string{path}, false)
		if !plan.NeedReloadCP {
			t.Fatalf("expected NeedReloadCP=true for %q, got %+v", path, plan)
		}
	}
	if plan := PlanApplyActions([]string{"cmd/control-plane/main.go"}, false); plan.NeedReloadCP {
		t.Fatalf("obsolete cmd/control-plane/ prefix should not trigger NeedReloadCP, got %+v", plan)
	}

	localCases := []string{
		"embed_skills.go",
		".agents/skills/ctx/references/cli-and-ops.md",
		"internal/security/scanner.go",
		"internal/openspec/openspec.go",
	}
	for _, path := range localCases {
		plan := PlanApplyActions([]string{path}, false)
		if !plan.NeedInstallLocal {
			t.Fatalf("expected NeedInstallLocal=true for %q, got %+v", path, plan)
		}
	}

	// 2. Verify `ctx apply --json` keeps stdout strictly valid JSON and redirects make output to stderr.
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	runGitFixture(t, repo, "init", "-b", "main")
	runGitFixture(t, repo, "config", "user.name", "Test")
	runGitFixture(t, repo, "config", "user.email", "test@example.com")

	makefile := "install-local:\n\t@echo \"MAKE_DIAGNOSTIC_LINE\"\n"
	if err := os.WriteFile(filepath.Join(repo, "Makefile"), []byte(makefile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repo, "add", "Makefile", "README.md")
	runGitFixture(t, repo, "commit", "-m", "init")

	if err := os.WriteFile(filepath.Join(repo, "embed_skills.go"), []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, repo, "add", "embed_skills.go")
	runGitFixture(t, repo, "commit", "-m", "touch embed_skills")

	stateDir := t.TempDir()
	t.Setenv("SDD_HARNESS_STATE_DIR", stateDir)

	var out, errOut bytes.Buffer
	if err := runCLI([]string{"apply", "--dir", repo, "--state-dir", stateDir, "--force", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx apply --force --json failed: %v (stdout=%q stderr=%q)", err, out.String(), errOut.String())
	}
	var payload struct {
		Status   string    `json:"status"`
		Executed []string  `json:"executed"`
		Plan     ApplyPlan `json:"plan"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("stdout must be strictly valid JSON, unmarshal error: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errOut.String())
	}
	if payload.Status != "applied" || len(payload.Executed) != 1 || payload.Executed[0] != "install-local" {
		t.Fatalf("unexpected apply json payload: %+v", payload)
	}
	if strings.Contains(out.String(), "MAKE_DIAGNOSTIC_LINE") || strings.Contains(out.String(), "План ctx apply") {
		t.Fatalf("stdout must not contain human plan or make output:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), "MAKE_DIAGNOSTIC_LINE") {
		t.Fatalf("expected make diagnostic output in stderr, got %q", errOut.String())
	}
}

func TestDockerReleaseManifestsHardening(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dockerDir := filepath.Join(repoRoot, "deploy", "docker")

	// 1. docker-compose.local.yml: postgres:17-alpine, /var/lib/postgresql/data, no conflicting aliases on postgres.
	localRaw, err := os.ReadFile(filepath.Join(dockerDir, "docker-compose.local.yml"))
	if err != nil {
		t.Fatalf("read docker-compose.local.yml: %v", err)
	}
	localText := string(localRaw)
	if !strings.Contains(localText, "image: postgres:17-alpine") {
		t.Fatalf("docker-compose.local.yml must use postgres:17-alpine")
	}
	if strings.Contains(localText, "postgres:18") {
		t.Fatalf("docker-compose.local.yml must not reference postgres:18")
	}
	if !strings.Contains(localText, "postgres_local_data:/var/lib/postgresql/data") {
		t.Fatalf("docker-compose.local.yml must mount /var/lib/postgresql/data for postgres 17")
	}
	ctxServeIdx := strings.Index(localText, "  ctx-serve:")
	if ctxServeIdx < 0 {
		t.Fatalf("missing ctx-serve section in docker-compose.local.yml")
	}
	postgresSection := localText[:ctxServeIdx]
	if strings.Contains(postgresSection, "sdd-control-plane") || strings.Contains(postgresSection, "control-plane") {
		t.Fatalf("postgres service in docker-compose.local.yml must not declare control-plane aliases:\n%s", postgresSection)
	}

	// 2. Dockerfile.control-plane.local: git, ca-certificates, postgresql17-client.
	dfLocalRaw, err := os.ReadFile(filepath.Join(dockerDir, "Dockerfile.control-plane.local"))
	if err != nil {
		t.Fatal(err)
	}
	dfLocal := string(dfLocalRaw)
	for _, pkg := range []string{"git", "ca-certificates", "postgresql17-client"} {
		if !strings.Contains(dfLocal, pkg) {
			t.Fatalf("Dockerfile.control-plane.local must install %s:\n%s", pkg, dfLocal)
		}
	}

	// 3. Dockerfile.control-plane.fast: postgresql17-client and /var/lib/sdd/backups owned by sdd:sdd.
	dfFastRaw, err := os.ReadFile(filepath.Join(dockerDir, "Dockerfile.control-plane.fast"))
	if err != nil {
		t.Fatal(err)
	}
	dfFast := string(dfFastRaw)
	for _, want := range []string{"postgresql17-client", "/var/lib/sdd/backups", "chown sdd:sdd /var/lib/sdd/backups"} {
		if !strings.Contains(dfFast, want) {
			t.Fatalf("Dockerfile.control-plane.fast must contain %q:\n%s", want, dfFast)
		}
	}

	// 4. Dockerfile.control-plane: ARG VERSION=dev and -X main.Version=${VERSION}.
	dfProdRaw, err := os.ReadFile(filepath.Join(dockerDir, "Dockerfile.control-plane"))
	if err != nil {
		t.Fatal(err)
	}
	dfProd := string(dfProdRaw)
	for _, want := range []string{"ARG VERSION=dev", "-X main.Version=${VERSION}"} {
		if !strings.Contains(dfProd, want) {
			t.Fatalf("Dockerfile.control-plane must contain %q:\n%s", want, dfProd)
		}
	}

	// 5. docker-compose.fast.yml: no active personal host mounts and updated ctx-serve comment.
	fastRaw, err := os.ReadFile(filepath.Join(dockerDir, "docker-compose.fast.yml"))
	if err != nil {
		t.Fatal(err)
	}
	fastText := string(fastRaw)
	if !strings.Contains(fastText, ".runtime/linux-bin/ctx-serve") {
		t.Fatalf("docker-compose.fast.yml comment must reference .runtime/linux-bin/ctx-serve")
	}
	if strings.Contains(fastText, ".runtime/linux-bin/control-plane") {
		t.Fatalf("docker-compose.fast.yml must not reference stale .runtime/linux-bin/control-plane")
	}
	for line := range strings.SplitSeq(fastText, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, personal := range []string{"ri-adapter-bki-formats", "rint-docs", "../../../analytics"} {
			if strings.Contains(trimmed, personal) {
				t.Fatalf("docker-compose.fast.yml must not have active personal mount %q (line: %s)", personal, trimmed)
			}
		}
	}
}
