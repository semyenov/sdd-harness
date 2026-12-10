package ctxclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.name", "Test User")
	runGit("config", "user.email", "test@example.com")
	return dir
}

func commitAllTestFiles(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "initial"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func findBrownfieldCheck(t *testing.T, rep *BrownfieldReport, name string) DoctorCheck {
	t.Helper()
	for _, ch := range rep.Checks {
		if ch.Name == name {
			return ch
		}
	}
	t.Fatalf("check %q not found in report: %+v", name, rep.Checks)
	return DoctorCheck{}
}

func TestRunBrownfieldDoctorReadyRepo(t *testing.T) {
	dir := initTestGitRepo(t)
	writeTestFile(t, dir, "openspec/config.yaml", "schema: spec-driven\n")
	writeTestFile(t, dir, "openspec/specs/core/spec.md", "# Core\n\n### Requirement: R1\nSystem SHALL work.\n\n#### Scenario: S1\n- **WHEN** run\n- **THEN** ok\n")
	writeTestFile(t, dir, "openspec/architecture.yaml", strings.Join([]string{
		"schema_version: v1",
		"repo_id: org/demo",
		"kind: service",
		"stack: ts",
		"c1:",
		"  system: Demo",
	}, "\n")+"\n")
	writeTestFile(t, dir, "AGENTS.md", "# Rules\nKeep it concise.\n")
	writeTestFile(t, dir, ".agents/hooks.json", "{}\n")
	writeTestFile(t, dir, "go.mod", "module example.com/demo\n\ngo 1.26\n")
	writeTestFile(t, dir, ".gitignore", ".env\n.worktrees/\n")
	commitAllTestFiles(t, dir)

	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if !rep.OK {
		t.Fatalf("expected OK=true, got false: %+v", rep.Checks)
	}
	if len(rep.Checks) != 7 {
		t.Fatalf("expected 7 checks, got %d", len(rep.Checks))
	}
	if rep.Counts.OK != 7 || rep.Counts.Warn != 0 || rep.Counts.Fail != 0 {
		t.Fatalf("expected 7 ok / 0 warn / 0 fail, got %+v (checks=%+v)", rep.Counts, rep.Checks)
	}
}

func TestRunBrownfieldDoctorNonGitDir(t *testing.T) {
	dir := t.TempDir()
	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if rep.OK {
		t.Fatalf("expected OK=false for non-git dir")
	}
	ch := findBrownfieldCheck(t, rep, "git_repo")
	if ch.Status != DoctorStatusFail {
		t.Fatalf("expected git_repo=fail, got %s (%s)", ch.Status, ch.Summary)
	}
}

func TestRunBrownfieldDoctorOpenSpecFail(t *testing.T) {
	dir := initTestGitRepo(t)
	writeTestFile(t, dir, "README.md", "hello\n")
	commitAllTestFiles(t, dir)

	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if rep.OK {
		t.Fatalf("expected OK=false when openspec/config.yaml is missing")
	}
	ch := findBrownfieldCheck(t, rep, "openspec_init")
	if ch.Status != DoctorStatusFail {
		t.Fatalf("expected openspec_init=fail, got %s (%s)", ch.Status, ch.Summary)
	}

	// Add config.yaml but break an active change
	writeTestFile(t, dir, "openspec/config.yaml", "schema: spec-driven\n")
	writeTestFile(t, dir, "openspec/changes/broken/proposal.md", "")
	rep2 := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if rep2.OK {
		t.Fatalf("expected OK=false for invalid active OpenSpec change")
	}
	ch2 := findBrownfieldCheck(t, rep2, "openspec_init")
	if ch2.Status != DoctorStatusFail {
		t.Fatalf("expected openspec_init=fail, got %s (%s)", ch2.Status, ch2.Summary)
	}
}

func TestRunBrownfieldDoctorInvalidArchitectureC4(t *testing.T) {
	dir := initTestGitRepo(t)
	writeTestFile(t, dir, "openspec/config.yaml", "schema: spec-driven\n")
	writeTestFile(t, dir, "openspec/architecture.yaml", "schema_version: v1\nkind: invalid-kind\n")
	commitAllTestFiles(t, dir)

	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if rep.OK {
		t.Fatalf("expected OK=false for invalid openspec/architecture.yaml")
	}
	ch := findBrownfieldCheck(t, rep, "architecture_c4")
	if ch.Status != DoctorStatusFail {
		t.Fatalf("expected architecture_c4=fail, got %s (%s)", ch.Status, ch.Summary)
	}
}

func TestRunBrownfieldDoctorAgentsMDBudgetWarning(t *testing.T) {
	dir := initTestGitRepo(t)
	writeTestFile(t, dir, "openspec/config.yaml", "schema: spec-driven\n")
	writeTestFile(t, dir, "AGENTS.md", strings.Repeat("rule line\n", 180))
	commitAllTestFiles(t, dir)

	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if !rep.OK {
		t.Fatalf("expected OK=true when only warnings are present, got checks=%+v", rep.Checks)
	}
	ch := findBrownfieldCheck(t, rep, "agents_md")
	if ch.Status != DoctorStatusWarn {
		t.Fatalf("expected agents_md=warn, got %s (%s)", ch.Status, ch.Summary)
	}
	if rep.Counts.Warn < 1 {
		t.Fatalf("expected counts.warn >= 1, got %+v", rep.Counts)
	}
}

func TestRunBrownfieldDoctorMinimalRepoWarnings(t *testing.T) {
	dir := initTestGitRepo(t)
	writeTestFile(t, dir, "openspec/config.yaml", "schema: spec-driven\n")
	commitAllTestFiles(t, dir)

	rep := RunBrownfieldDoctor(context.Background(), BrownfieldDoctorOptions{Dir: dir})
	if !rep.OK {
		t.Fatalf("expected OK=true for minimal repo with valid openspec/config.yaml, got checks=%+v", rep.Checks)
	}
	for _, name := range []string{"architecture_c4", "agents_md", "agent_hooks", "build_test_tooling", "gitignore_hygiene"} {
		ch := findBrownfieldCheck(t, rep, name)
		if ch.Status != DoctorStatusWarn {
			t.Fatalf("expected %s=warn, got %s (%s)", name, ch.Status, ch.Summary)
		}
	}
}
