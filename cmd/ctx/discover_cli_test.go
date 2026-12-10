package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func runCLICmdForTest(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	cli := &CLI{out: &out, errOut: &errBuf}
	parser, err := kong.New(cli, kong.Name("ctx"))
	if err != nil {
		t.Fatalf("kong.New: %v", err)
	}
	kctx, err := parser.Parse(args)
	if err != nil {
		return out.String(), errBuf.String(), err
	}
	err = kctx.Run(cli)
	return out.String(), errBuf.String(), err
}

func initTempGitRepoForDiscover(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func writeDiscoverFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestCLI_DiscoverInitAndBriefBrownfield(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	repo := initTempGitRepoForDiscover(t)
	writeDiscoverFixture(t, repo, "go.mod", "module example.com/brownfield\n\ngo 1.26\n")
	writeDiscoverFixture(t, repo, "cmd/app/main.go", "package main\nfunc main() {}\n")
	writeDiscoverFixture(t, repo, "internal/store/migrations/001.sql", "CREATE TABLE x (id int);\n")
	writeDiscoverFixture(t, repo, "Makefile", "test:\n\tgo test ./...\n")
	writeDiscoverFixture(t, repo, ".github/workflows/ci.yml", "name: ci\n")
	secret := "TOP_SECRET_ENV_VALUE_12345"
	writeDiscoverFixture(t, repo, ".env", "SECRET="+secret+"\n")

	// 1. ctx agent discover (Markdown & JSON)
	mdOut, _, err := runCLICmdForTest(t, "agent", "discover", "--dir", repo)
	if err != nil {
		t.Fatalf("ctx agent discover: %v", err)
	}
	if !strings.Contains(mdOut, "needs_discovery") || !strings.Contains(mdOut, "cmd/app/main.go") {
		t.Fatalf("unexpected discover markdown:\n%s", mdOut)
	}
	if strings.Contains(mdOut, secret) {
		t.Fatalf("secret leaked in discover markdown")
	}

	jsonOut, _, err := runCLICmdForTest(t, "agent", "discover", "--dir", repo, "--json")
	if err != nil {
		t.Fatalf("ctx agent discover --json: %v", err)
	}
	if strings.Contains(jsonOut, secret) {
		t.Fatalf("secret leaked in discover json")
	}
	var rep openspec.DiscoverReport
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("unmarshal discover json: %v\n%s", err, jsonOut)
	}
	if rep.State.Status != openspec.DiscoveryStatusNeedsDiscovery {
		t.Fatalf("got status %q, want %q", rep.State.Status, openspec.DiscoveryStatusNeedsDiscovery)
	}

	// 2. ctx init (text & JSON) с --no-arch для сохранения статуса needs_discovery
	initText, _, err := runCLICmdForTest(t, "init", "--dir", repo, "--no-arch")
	if err != nil {
		t.Fatalf("ctx init: %v", err)
	}
	if !strings.Contains(initText, "ctx agent discover") || !strings.Contains(initText, "step-00-brownfield-discover.md") {
		t.Fatalf("expected discovery hint in ctx init output:\n%s", initText)
	}
	if agentsRaw, readErr := os.ReadFile(filepath.Join(repo, "AGENTS.md")); readErr != nil || !strings.Contains(string(agentsRaw), "## Старт интерактивной сессии") {
		t.Fatalf("ctx init should bootstrap AGENTS.md with interactive session start block, got err=%v", readErr)
	}
	if entries, readErr := os.ReadDir(filepath.Join(repo, "openspec", "specs")); readErr != nil || len(entries) != 0 {
		t.Fatalf("ctx init should create empty openspec/specs directory, got err=%v len=%d", readErr, len(entries))
	}

	initJSON, _, err := runCLICmdForTest(t, "init", "--dir", repo, "--no-arch", "--json")
	if err != nil {
		t.Fatalf("ctx init --json: %v", err)
	}
	var initRes ctxclient.InitRepoResult
	if err := json.Unmarshal([]byte(initJSON), &initRes); err != nil {
		t.Fatalf("unmarshal init json: %v\n%s", err, initJSON)
	}
	if initRes.DiscoveryState == nil || (initRes.DiscoveryState.Status != openspec.DiscoveryStatusNeedsDiscovery && initRes.DiscoveryState.Status != openspec.DiscoveryStatusPartial) {
		t.Fatalf("expected discovery_state.status=needs_discovery|partial, got %+v", initRes.DiscoveryState)
	}

	// 3. ctx agent brief --json routes needs_discovery to step-00-brownfield-discover.md
	_ = os.Remove(filepath.Join(repo, "AGENTS.md"))
	briefJSON, _, err := runCLICmdForTest(t, "agent", "brief", "--dir", repo, "--json")
	if err != nil {
		t.Fatalf("ctx agent brief --json: %v", err)
	}
	var brief ctxclient.BriefSummary
	if err := json.Unmarshal([]byte(briefJSON), &brief); err != nil {
		t.Fatalf("unmarshal brief json: %v\n%s", err, briefJSON)
	}
	if brief.DiscoveryState == nil || (brief.DiscoveryState.Status != openspec.DiscoveryStatusNeedsDiscovery && brief.DiscoveryState.Status != openspec.DiscoveryStatusPartial) {
		t.Fatalf("expected brief discovery_state=needs_discovery|partial, got %+v", brief.DiscoveryState)
	}
	if brief.SkillStep != "step-00-brownfield-discover.md" {
		t.Fatalf("got skill_step %q, want step-00-brownfield-discover.md", brief.SkillStep)
	}

	// 4. With an active change in openspec/changes/<slug>/, brief does NOT override skill_step
	writeDiscoverFixture(t, repo, "openspec/changes/my-change/proposal.md", "# Proposal: my-change\n")
	briefActiveJSON, _, err := runCLICmdForTest(t, "agent", "brief", "--dir", repo, "--json")
	if err != nil {
		t.Fatalf("ctx agent brief (active change): %v", err)
	}
	var briefActive ctxclient.BriefSummary
	if err := json.Unmarshal([]byte(briefActiveJSON), &briefActive); err != nil {
		t.Fatalf("unmarshal brief active json: %v", err)
	}
	if briefActive.SkillStep == "step-00-brownfield-discover.md" {
		t.Fatalf("expected normal skill_step with active change, got %q", briefActive.SkillStep)
	}

	// 5. With complete artifacts, brief does NOT override skill_step
	_ = os.RemoveAll(filepath.Join(repo, "openspec", "changes"))
	writeDiscoverFixture(t, repo, "openspec/architecture.yaml", "schema_version: v1\n")
	writeDiscoverFixture(t, repo, "AGENTS.md", "# Rules\n")
	writeDiscoverFixture(t, repo, "openspec/specs/core/spec.md", "# Capability: core\n")
	briefCompleteJSON, _, err := runCLICmdForTest(t, "agent", "brief", "--dir", repo, "--json")
	if err != nil {
		t.Fatalf("ctx agent brief (complete): %v", err)
	}
	var briefComplete ctxclient.BriefSummary
	if err := json.Unmarshal([]byte(briefCompleteJSON), &briefComplete); err != nil {
		t.Fatalf("unmarshal brief complete json: %v", err)
	}
	if briefComplete.DiscoveryState == nil || briefComplete.DiscoveryState.Status != openspec.DiscoveryStatusComplete {
		t.Fatalf("expected complete discovery_state, got %+v", briefComplete.DiscoveryState)
	}
	if briefComplete.SkillStep == "step-00-brownfield-discover.md" {
		t.Fatalf("expected normal skill_step for complete repo, got %q", briefComplete.SkillStep)
	}
}
